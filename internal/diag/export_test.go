package diag

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// sentinel là một đoạn "chính văn tiểu thuyết" tuyệt đối không nên xuất hiện trong xuất khẩu.
const sentinel = "Đêm tuyết nhân vật chính vạch trần âm mưu kinh thiên của phản diện đây là chính văn mật"

// writeSession ghi một số tin nhắn theo định dạng sessions/*.jsonl vào thư mục tạm output.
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
		t.Fatalf("ghi: %v", err)
	}
	return dir
}

func commitCall(chapterRaw string) agentcore.Message {
	args := json.RawMessage(`{"chapter":` + chapterRaw + `,"content":"` + sentinel + sentinel + `"}`)
	return agentcore.Message{
		Role:    agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.ToolCallBlock(agentcore.ToolCall{Name: "commit_chapter", Args: args})},
	}
}

func errResult(msg string) agentcore.Message {
	return agentcore.Message{
		Role:     agentcore.RoleTool,
		Content:  []agentcore.ContentBlock{agentcore.TextBlock(msg)},
		Metadata: map[string]any{"is_error": true},
	}
}

// TestExport_DeathLoopShape tái hiện đầu cuối #34: mô hình chuyển chapter của commit_chapter thành
// chuỗi dẫn đến vòng lặp xác thực. Khẳng định xuất có thể định vị, và chính văn tiểu thuyết không lọt ra.
func TestExport_DeathLoopShape(t *testing.T) {
	var msgs []agentcore.Message
	// Một đoạn chính văn quy hoạch coordinator trần (<4KB, bỏ qua session_compact), phải bị ẩn danh.
	msgs = append(msgs, agentcore.Message{
		Role:    agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	// 14 vòng commit_chapter(chapter:"7") + InputValidationError.
	for range 14 {
		msgs = append(msgs, commitCall(`"7"`))
		msgs = append(msgs, errResult("InputValidationError: chapter must be int"))
	}

	dir := writeSession(t, "coordinator.jsonl", msgs)
	s := store.NewStore(dir)
	rep, rc := Diagnose(s)
	out := string(RenderExport(rep, rc))

	if strings.Contains(out, sentinel) {
		t.Fatalf("Chính văn tiểu thuyết lọt ra! Xuất chứa sentinel:\n%s", out)
	}
	if !strings.Contains(out, `chapter: "7"`) {
		t.Errorf("Thiếu tín hiệu bất thường loại chapter: \"7\" (nguyên nhân gốc #34)\n%s", out)
	}
	if !strings.Contains(out, "InputValidationError") {
		t.Errorf("Chuỗi lỗi chưa giữ lại\n%s", out)
	}
	if !strings.Contains(out, "×14") {
		t.Errorf("Tổng hợp trùng lặp chưa liệt kê ×14\n%s", out)
	}
	// Giai đoạn 2: phát hiện runtime nên phán vòng lặp này thành RepeatedToolError cấp critical.
	if !strings.Contains(out, "Công cụ lặp lại cùng lỗi") {
		t.Errorf("Phát hiện runtime chưa sản xuất RepeatedToolError\n%s", out)
	}
	if !strings.Contains(out, "[critical]") {
		t.Errorf("14 lần trùng lặp nên nâng lên critical\n%s", out)
	}
}

// TestExport_NumberVsStringArg chứng minh vô hướng và chuỗi có thể phân biệt loại:
// chapter:7 (số) giữ thành 7, chapter:"7" (chuỗi) giữ thành "7".
func TestExport_NumberVsStringArg(t *testing.T) {
	intDir := writeSession(t, "coordinator.jsonl", []agentcore.Message{commitCall(`7`)})
	si := store.NewStore(intDir)
	repInt, rcInt := Diagnose(si)
	outInt := string(RenderExport(repInt, rcInt))
	if !strings.Contains(outInt, "chapter: 7") || strings.Contains(outInt, `chapter: "7"`) {
		t.Errorf("Tham số số nên hiển thị thành chapter: 7 (không có ngoặc kép)\n%s", outInt)
	}
}

// TestProjectValue_ProseArgRedacted bảo vệ ranh giới ẩn danh: giá trị ngắn kiểu nhận dạng được giữ,
// giá trị ngắn có chữ Hán / khoảng trắng (như dispatch task, tiêu đề chương) đều bị ẩn danh hết.
func TestProjectValue_ProseArgRedacted(t *testing.T) {
	keep := map[string]string{
		`"7"`:       `"7"`,       // Số chuyển chuỗi (tín hiệu #34)
		`"premise"`: `"premise"`, // Liệt kê
		`"writer"`:  `"writer"`,  // Tên vai
		`7`:         `7`,         // Vô hướng số
		`true`:      `true`,      // Vô hướng bool
	}
	for in, want := range keep {
		if got := projectValue([]byte(in)); got != want {
			t.Errorf("Nên giữ %s: được %q muốn %q", in, got, want)
		}
	}
	// Có chữ Hán / khoảng trắng → phải ẩn danh, và không chứa văn gốc.
	prose := []string{`"Chương 7 Sự thật đêm tuyết"`, `"Ám sát đêm tuyết"`, `"Nhân vật chính vạch trần âm mưu"`}
	for _, in := range prose {
		got := projectValue([]byte(in))
		if !strings.HasPrefix(got, "<redacted") {
			t.Errorf("Giá trị ngắn có chữ không ASCII/khoảng trắng nên bị ẩn danh: %s → %q", in, got)
		}
		if strings.Contains(got, "tuyết") || strings.Contains(got, "nhân vật") {
			t.Errorf("Sau ẩn danh vẫn chứa chính văn: %s → %q", in, got)
		}
	}
}

// TestWriteExport_WritesFile chứng minh đường dẫn hàm thuần: không phụ thuộc TUI, ghi ra đường dẫn tương đối cố định.
func TestWriteExport_WritesFile(t *testing.T) {
	dir := writeSession(t, "coordinator.jsonl", []agentcore.Message{commitCall(`"7"`), errResult("boom")})
	s := store.NewStore(dir)

	rep, rc := Diagnose(s)
	path, err := WriteExport(s, rep, rc)
	if err != nil {
		t.Fatalf("WriteExport: %v", err)
	}
	if want := filepath.Join(dir, filepath.FromSlash(ExportRelPath)); path != want {
		t.Errorf("Đường dẫn sai: được %s muốn %s", path, want)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("đọc lại: %v", err)
	}
	if !strings.Contains(string(data), "diag-export") {
		t.Errorf("Nội dung tệp bất thường\n%s", data)
	}
	if strings.Contains(string(data), sentinel) {
		t.Errorf("Tệp ghi ra kèm chính văn")
	}
}

// TestRedactMessage_DupSha chứng minh cùng đoạn văn bản xuất hiện lặp lại sinh cùng sha (tín hiệu vòng lặp).
func TestRedactMessage_DupSha(t *testing.T) {
	a := redactMessage("coordinator", agentcore.Message{
		Role:    agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	b := redactMessage("coordinator", agentcore.Message{
		Role:    agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(sentinel)},
	})
	if a.TextSha == "" || a.TextSha != b.TextSha {
		t.Errorf("Cùng chính văn nên được cùng sha: %q vs %q", a.TextSha, b.TextSha)
	}
	if a.Redacted != 1 {
		t.Errorf("Nên ẩn danh 1 khối văn bản, được %d", a.Redacted)
	}
}
