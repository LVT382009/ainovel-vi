package diag

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

const (
	logTailCap   = 200 << 10 // Nhật ký chỉ lấy phần cuối 200KB (vòng lặp là hiện tượng gần cuối)
	sessionTail  = 80        // Số mục đuôi khung (xem thứ tự phân phối)
	repeatWindow = 150       // Tổng hợp trùng lặp chỉ xem nhiều sự kiện gần cuối như vậy——chạy dài
	// công cụ bình thường tích lũy hàng trăm lần, vòng lặp thật là tập trung cao
	// gần cuối; dùng cửa sổ thay vì tích lũy, tránh nhầm "tiến bình thường" thành "vòng lặp chết".
	recentAgents = 2  // Quét thêm số phiên tiểu tác tử hoạt động gần đây nhất
	repeatMin    = 3  // Trùng lặp bao nhiêu lần mới tính "tín hiệu tần suất cao"
	repeatTopN   = 12 // Nhiều nhất liệt kê bao nhiêu chữ ký trùng lặp
)

// RuntimeCapture là kết quả chụp Runtime đã ẩn danh. Chỉ chứa tín hiệu Runtime;
// phase/flow/chương v.v. trạng thái sáng tác do Report.Stats mang, không lặp lại ở đây.
type RuntimeCapture struct {
	GoOS, GoArch  string
	Models        []RoleModel  // Provider/model thực tế có hiệu lực của từng phiên (thu thập từ _meta)
	CurrentStep   string       // Checkpoint mới nhất: scope.step
	StuckStep     string       // Cùng step liên tiếp ở phần đuôi; "" = không kẹt
	StuckCount    int          // Số lần liên tiếp
	Repeats       []RepeatStat // Chữ ký trùng lặp top-N (tín hiệu vòng lặp)
	DupContent    []DupStat    // Cùng sha văn bản xuất hiện lặp lại (tạo lặp lại cùng đoạn)
	LogKinds      map[string]int
	LogErrors     int
	LogWarns      int
	StopGuard     int
	Tail          []SkelEvent // Mục khung cuối N (xem thứ tự)
	RedactedTexts int         // Tổng số khối văn bản đã ẩn danh (tự kiểm tra ẩn danh)
	Sources       []string    // Nguồn thực tế đọc được (tự kiểm tra)
}

// RoleModel ghi lại provider/model thực tế do phiên nào dùng.
type RoleModel struct {
	Agent, Provider, Model string
}

// RepeatStat là một chữ ký trùng lặp và số lần của nó.
type RepeatStat struct {
	Sig   string
	Count int
}

// DupStat là số lần một đoạn văn bản đã ẩn danh xuất hiện lặp lại.
type DupStat struct {
	Sha   string
	Count int
}

// sessionLine phân tích một dòng sessions/*.jsonl: nhúng agentcore.Message + _meta tùy chọn.
type sessionLine struct {
	agentcore.Message
	Meta *struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
	} `json:"_meta"`
}

var kindRe = regexp.MustCompile(`kind=(\S+)`)

// CaptureRuntime từ thư mục output chỉ đọc chụp tín hiệu Runtime và tổng hợp ẩn danh.
// Bất kỳ nguồn thiếu cũng hạ cấp an toàn (không báo lỗi), cố gắng tốt nhất có thể.
func CaptureRuntime(s *store.Store) RuntimeCapture {
	rc := RuntimeCapture{GoOS: runtime.GOOS, GoArch: runtime.GOARCH, LogKinds: map[string]int{}}

	rc.CurrentStep, rc.StuckStep, rc.StuckCount = analyzeCheckpoints(s.Checkpoints.All())
	captureSessions(s.Dir(), &rc)
	captureLog(s.Dir(), &rc)
	return rc
}

// analyzeCheckpoints lấy step mới nhất, và tính step trùng liên tiếp ở phần đuôi (tín hiệu kẹt).
func analyzeCheckpoints(cps []domain.Checkpoint) (current, stuck string, count int) {
	if len(cps) == 0 {
		return "", "", 0
	}
	key := func(c domain.Checkpoint) string { return fmt.Sprintf("%s.%s", c.Scope, c.Step) }
	current = key(cps[len(cps)-1])
	n := 1
	for i := len(cps) - 2; i >= 0; i-- {
		if key(cps[i]) == current {
			n++
		} else {
			break
		}
	}
	if n >= repeatMin {
		stuck, count = current, n
	}
	return current, stuck, count
}

// captureSessions quét coordinator + phiên tiểu tác tử gần đây nhất, tổng hợp ẩn danh.
func captureSessions(dir string, rc *RuntimeCapture) {
	sessDir := filepath.Join(dir, "meta", "sessions")
	files := sessionFiles(sessDir)

	repeats := map[string]int{}
	dups := map[string]int{}
	models := map[string]RoleModel{}

	for _, f := range files {
		evs := scanSession(filepath.Join(sessDir, f.path), f.agent, rc, models)
		// Tổng hợp chỉ xem cửa sổ gần cuối: chạy dài subagent/novel_context tích lũy hàng trăm lần là
		// tiến bình thường, không phải vòng lặp; vòng lặp chết thật là tập trung cao gần cuối.
		aggregateRepeats(f.agent, tailEvents(evs, repeatWindow), repeats, dups)
		// Đuôi khung ưu tiên lấy coordinator——vòng lặp phân phối thấy rõ nhất ở đây.
		if f.agent == "coordinator" && len(evs) > 0 {
			rc.Tail = tailEvents(evs, sessionTail)
		}
		rc.Sources = append(rc.Sources, "sessions/"+f.path)
	}
	if len(rc.Tail) == 0 {
		// Không có phiên coordinator thì thoái về tiểu tác tử gần nhất.
		for _, f := range files {
			if evs := scanSessionTailOnly(filepath.Join(sessDir, f.path), f.agent); len(evs) > 0 {
				rc.Tail = tailEvents(evs, sessionTail)
				break
			}
		}
	}

	rc.Repeats = topRepeats(repeats)
	rc.DupContent = topDups(dups)
	rc.Models = sortedModels(models)
}

type sessionFile struct {
	path  string // Tương đối so với sessDir
	agent string
}

// sessionFiles trả về coordinator.jsonl + phiên tiểu tác tử hoạt động gần đây nhất.
func sessionFiles(sessDir string) []sessionFile {
	var out []sessionFile
	if _, err := os.Stat(filepath.Join(sessDir, "coordinator.jsonl")); err == nil {
		out = append(out, sessionFile{path: "coordinator.jsonl", agent: "coordinator"})
	}

	agentsDir := filepath.Join(sessDir, "agents")
	entries, err := os.ReadDir(agentsDir)
	if err != nil {
		return out
	}
	type withTime struct {
		name string
		mod  int64
	}
	var agents []withTime
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if info, err := e.Info(); err == nil {
			agents = append(agents, withTime{e.Name(), info.ModTime().UnixNano()})
		}
	}
	sort.Slice(agents, func(i, j int) bool { return agents[i].mod > agents[j].mod })
	for i, a := range agents {
		if i >= recentAgents {
			break
		}
		stem := strings.TrimSuffix(a.name, ".jsonl")
		out = append(out, sessionFile{path: filepath.Join("agents", a.name), agent: stem})
	}
	return out
}

// scanSession đọc một tệp phiên, ẩn danh từng dòng, thu thập chuỗi sự kiện và mô hình từng agent.
// Tổng hợp trùng lặp/cùng đoạn không làm ở đây——giao cho aggregateRepeats tính trên cửa sổ gần cuối.
func scanSession(path, agent string, rc *RuntimeCapture, models map[string]RoleModel) []SkelEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()

	var evs []SkelEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		var sl sessionLine
		if json.Unmarshal(sc.Bytes(), &sl) != nil {
			continue
		}
		ev := redactMessage(agent, sl.Message)
		evs = append(evs, ev)
		rc.RedactedTexts += ev.Redacted
		if sl.Meta != nil && (sl.Meta.Provider != "" || sl.Meta.Model != "") {
			models[agent] = RoleModel{Agent: agent, Provider: sl.Meta.Provider, Model: sl.Meta.Model}
		}
	}
	return evs
}

// aggregateRepeats tích lũy chữ ký trùng lặp và văn bản cùng đoạn trên cửa sổ sự kiện cho trước.
func aggregateRepeats(agent string, evs []SkelEvent, repeats, dups map[string]int) {
	for _, ev := range evs {
		for _, t := range ev.Tools {
			sig := agent + " · " + t.Name
			if t.Invalid {
				sig += " (args invalid)"
			}
			repeats[sig]++
		}
		if ev.ErrClass != "" {
			repeats[agent+" · err: "+ev.ErrClass]++
		}
		if ev.TextSha != "" {
			dups[ev.TextSha]++
		}
	}
}

// scanSessionTailOnly chỉ lấy khung (không tính tổng hợp), dùng làm đuôi dự phòng khi thiếu coordinator.
func scanSessionTailOnly(path, agent string) []SkelEvent {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var evs []SkelEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		var sl sessionLine
		if json.Unmarshal(sc.Bytes(), &sl) != nil {
			continue
		}
		evs = append(evs, redactMessage(agent, sl.Message))
	}
	return evs
}

func tailEvents(evs []SkelEvent, n int) []SkelEvent {
	if len(evs) <= n {
		return evs
	}
	return evs[len(evs)-n:]
}

// captureLog đọc phần cuối nhật ký, chỉ tổng hợp tín hiệu cấu trúc (kind/error/warn/stop_guard),
// không đưa dòng nhật ký gốc vào gói——Detail có thể kẹp chính văn.
func captureLog(dir string, rc *RuntimeCapture) {
	path := filepath.Join(dir, "logs", "tui.log")
	tail, ok := readTail(path)
	if !ok {
		path = filepath.Join(dir, "logs", "headless.log")
		tail, ok = readTail(path)
	}
	if !ok {
		return
	}
	rc.Sources = append(rc.Sources, "logs/"+filepath.Base(path)+" (phần cuối)")

	sc := bufio.NewScanner(bytes.NewReader(tail))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.Contains(line, "level=ERROR"):
			rc.LogErrors++
		case strings.Contains(line, "level=WARN"):
			rc.LogWarns++
		}
		if m := kindRe.FindStringSubmatch(line); m != nil {
			rc.LogKinds[m[1]]++
		}
		if strings.Contains(line, "stop_guard") {
			rc.StopGuard++
		}
	}
}

// readTail đọc phần cuối tệp logTailCap byte, và loại bỏ nửa dòng đầu tiên có thể bị cắt cụt.
func readTail(path string) ([]byte, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false
	}
	size := info.Size()
	var off int64
	if size > logTailCap {
		off = size - logTailCap
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return nil, false
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, false
	}
	if off > 0 {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	return data, true
}

func topRepeats(m map[string]int) []RepeatStat {
	var out []RepeatStat
	for sig, c := range m {
		if c >= repeatMin {
			out = append(out, RepeatStat{Sig: sig, Count: c})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Sig < out[j].Sig
	})
	if len(out) > repeatTopN {
		out = out[:repeatTopN]
	}
	return out
}

func topDups(m map[string]int) []DupStat {
	var out []DupStat
	for sha, c := range m {
		if c >= repeatMin {
			out = append(out, DupStat{Sha: sha, Count: c})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Sha < out[j].Sha
	})
	return out
}

func sortedModels(m map[string]RoleModel) []RoleModel {
	out := make([]RoleModel, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Agent < out[j].Agent })
	return out
}
