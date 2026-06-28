package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

func execDirective(t *testing.T, tool *SaveDirectiveTool, args map[string]any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(args)
	result, err := tool.Execute(context.Background(), raw)
	if err != nil {
		t.Fatalf("Execute %v: %v", args, err)
	}
	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal result: %v", err)
	}
	return payload
}

func TestSaveDirectiveAddAndRemove(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	tool := NewSaveDirectiveTool(s)

	// add: ket qua chua danh sach day du co chi so
	payload := execDirective(t, tool, map[string]any{"action": "add", "text": "tang ty le doi thoai"})
	execDirective(t, tool, map[string]any{"action": "add", "text": "tieu de chi dung tieng Viet"})

	directives, ok := payload["directives"].([]any)
	if !ok || len(directives) != 1 {
		t.Fatalf("unexpected directives after first add: %v", payload["directives"])
	}
	first, _ := directives[0].(map[string]any)
	if first["text"] != "Tăng tỷ lệ đối thoại" || first["index"] != float64(1) {
		t.Errorf("unexpected first entry: %v", first)
	}
	// Anh xa tien do duoc doc tu Progress, khong phu thuoc tham so LLM:
	// Sau Progress.Init("test", 10): NextChapter=1, TotalChapters=10
	if first["at_chapter"] != float64(1) || first["at_total_chapters"] != float64(10) {
		t.Errorf("entry should carry progress snapshot, got %v", first)
	}

	// remove: xoa theo chi so
	payload = execDirective(t, tool, map[string]any{"action": "remove", "index": 1})
	directives, _ = payload["directives"].([]any)
	if len(directives) != 1 {
		t.Fatalf("expected 1 entry after remove, got %d", len(directives))
	}
	remaining, _ := directives[0].(map[string]any)
	if remaining["text"] != "Tiêu đề chỉ dùng tiếng Việt" || remaining["index"] != float64(1) {
		t.Errorf("remaining entry should be renumbered: %v", remaining)
	}
}

func TestSaveDirectiveRejectsBadArgs(t *testing.T) {
	s := store.NewStore(t.TempDir())
	tool := NewSaveDirectiveTool(s)

	cases := []map[string]any{
		{"action": "add"},                // thieu text
		{"action": "add", "text": "  "},  // text trong
		{"action": "remove"},             // thieu index
		{"action": "remove", "index": 9}, // vuot gioi han
		{"action": "merge", "text": "x"}, // action khong xac dinh
	}
	for _, args := range cases {
		raw, _ := json.Marshal(args)
		if _, err := tool.Execute(context.Background(), raw); err == nil {
			t.Errorf("expected error for args %v", args)
		}
	}
}
