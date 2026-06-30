package diag

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/store"
)

// sentinel 是一đoạn绝không该出现在xuất里"tiểu thuyếtnội dung chính".
const sentinel = "雪夜里主角揭穿了反派惊天阴谋这是机密nội dung chính"

// writeSession 把若干消息按 sessions/*.jsonl định dạng写到tạm thời output thư mục.
func writeSession(t *testing.T, rel string, msgs []agentcore.Message) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "meta", "sessions", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var b strings.Builder
	for _, m := range msgs {
		data, err := json.Marshal(m)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	return dir
}

func commitCall(chapterRaw string) agentcore.Message {
	args := json.RawMessage(`{"chapter":` + chapterRaw + `,"content":"` + sentinel + sentinel + `"}`)
	return agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.ToolCallBlock(agentcore.ToolCall{Name: "commit_chapter", Args: args})},
	}
}

func errResult(msg string) agentcore.Message {
	return agentcore.Message{
		Role: agentcore.RoleTool,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(msg)},
		Metadata: map[string]any{"is_error": true},
	}
}

// TestExport_DeathLoopShape đầu-cuối复现 #34:model把 commit_chapter chapter
// chuỗi ký tự化导致kiểm chứngvòng lặp.断言xuất能定位,且tiểu thuyếtnội dung chính零出包.
func TestExport_DeathLoopShape(t *testing.T) {
	var msgs []agentcore.Message
	// 一đoạn裸 coordinator 规划nội dung chính(<4KB，绕过 session_compact)，phảiđược打码.
	msgs = append(msgs, agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	// 14 轮 commit_chapter(chapter:"7") + InputValidationError.
	for range 14 {
		msgs = append(msgs, commitCall(`"7"`))
		msgs = append(msgs, errResult("InputValidationError: chapter must be int"))
	}

	dir := writeSession(t, "coordinator.jsonl", msgs)
	s := store.NewStore(dir)
	rep, rc := Diagnose(s)
	out := string(RenderExport(rep, rc))

	if strings.Contains(out, sentinel) {
		t.Fatalf("tiểu thuyếtnội dung chính出包了!xuấtchứa sentinel:\n%s", out)
	}
	if !strings.Contains(out, `chapter: "7"`) {
		t.Errorf("缺kiểubất thườngtín hiệu chapter: \"7\"(#34 根因)\n%s", out)
	}
	if !strings.Contains(out, "InputValidationError") {
		t.Errorf("lỗi串chưa保留\n%s", out)
	}
	if !strings.Contains(out, "×14") {
		t.Errorf("lặp lạitổng hợpchưa列出 ×14\n%s", out)
	}
	// Phase 2:đang chạy时phát hiện应把这个vòng lặp判成 critical RepeatedToolError.
	if !strings.Contains(out, "công cụ反复报同一lỗi") {
		t.Errorf("đang chạy时phát hiệnchưasản phẩm RepeatedToolError\n%s", out)
	}
	if !strings.Contains(out, "[critical]") {
		t.Errorf("14 次lặp lại应升为 critical\n%s", out)
	}
}

// TestExport_NumberVsStringArg chứng minh标量vớichuỗi ký tự投影能区分kiểu:
// chapter:7(数字)保留为 7，chapter:"7"(chuỗi ký tự)保留为 "7".
func TestExport_NumberVsStringArg(t *testing.T) {
	intDir := writeSession(t, "coordinator.jsonl", []agentcore.Message{commitCall(`7`)})
	si := store.NewStore(intDir)
	repInt, rcInt := Diagnose(si)
	outInt := string(RenderExport(repInt, rcInt))
	if !strings.Contains(outInt, "chapter: 7") || strings.Contains(outInt, `chapter: "7"`) {
		t.Errorf("数字tham số应渲染为 chapter: 7(không带引号)\n%s", outInt)
	}
}

// TestProjectValue_ProseArgRedacted 守护giảm nhạybiên giới:nhận dạng符型短值保留,
// trong文/带空格短值(如 dispatch task,chapter title)一律打码.
func TestProjectValue_ProseArgRedacted(t *testing.T) {
	keep := map[string]string{
		`"7"`: `"7"`, // chuỗi ký tự化数字(#34 tín hiệu)
		`"premise"`: `"premise"`, // 枚举
		`"writer"`: `"writer"`, // nhân vật名
		`7`: `7`, // 数字标量
		`true`: `true`, // bool 标量
	}
	for in, want := range keep {
		if got := projectValue([]byte(in)); got != want {
			t.Errorf("应保留 %s:got %q want %q", in, got, want)
		}
	}
	// 含trong文 / 空格 → phải打码，且không含原文.
	prose := []string{`"第7章 雪夜真相"`, `"雪夜杀机"`, `"主角揭穿阴谋"`}
	for _, in := range prose {
		got := projectValue([]byte(in))
		if !strings.HasPrefix(got, "<redacted") {
			t.Errorf("trong文/带空格短值应打码:%s → %q", in, got)
		}
		if strings.Contains(got, "雪夜") || strings.Contains(got, "主角") {
			t.Errorf("打码sau仍含nội dung chính:%s → %q", in, got)
		}
	}
}

// TestWriteExport_WritesFile chứng minh纯hàmđường dẫn:khôngphụ thuộc TUI，写出固定相对đường dẫn.
func TestWriteExport_WritesFile(t *testing.T) {
	dir := writeSession(t, "coordinator.jsonl", []agentcore.Message{commitCall(`"7"`), errResult("boom")})
	s := store.NewStore(dir)

	rep, rc := Diagnose(s)
	path, err := WriteExport(s, rep, rc)
	if err != nil {
		t.Fatalf("WriteExport: %v", err)
	}
	if want := filepath.Join(dir, filepath.FromSlash(ExportRelPath)); path != want {
		t.Errorf("đường dẫnkhông对:got %s want %s", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if !strings.Contains(string(data), "diag-export") {
		t.Errorf("tệp内容bất thường\n%s", data)
	}
	if strings.Contains(string(data), sentinel) {
		t.Errorf("写出tệp夹带nội dung chính")
	}
}

// TestRedactMessage_DupSha chứng minh同一đoạnvăn bản反复出现产生同 sha(vòng lặptín hiệu).
func TestRedactMessage_DupSha(t *testing.T) {
	a := redactMessage("coordinator", agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	b := redactMessage("coordinator", agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	if a.TextSha == "" || a.TextSha != b.TextSha {
		t.Errorf("giốngnội dung chính应得giống sha:%q vs %q", a.TextSha, b.TextSha)
	}
	if a.Redacted != 1 {
		t.Errorf("应打码 1 个văn bản块，got %d", a.Redacted)
	}
}
