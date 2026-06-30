package imp

import (
	"context"
	"strings"
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/tools"
)

const validAnalyzerEnvelope = `=== SUMMARY ===
Linh Vãn nhận được tin tố nặc danh, tại văn khố phát hiện người mất tích đều họ Trần, và bên cạnh lễ phẩm tìm thấy địa chỉ phủ đệ gia tộc họ Trần.

=== CHARACTERS ===
["Linh Vãn","quản lý văn khố"]

=== KEY_EVENTS ===
["Linh Vãn nhận được tin tố nặc danh","Tại văn khố phát hiện điểm chung họ Trần","Tìm thấy địa chỉ phủ đệ"]

=== TIMELINE ===
[
  {"time":"Chiều tà","event":"Linh Vãn nhận được tin tố nặc danh","characters":["Linh Vãn"]},
  {"time":"Ngày hôm sau","event":"Đến văn khố điều tra","characters":["Linh Vãn","quản lý văn khố"]}
]

=== FORESHADOW ===
[
  {"id":"hk-chen-family","action":"plant","description":"Gia tộc họ Trần liên quan đến chuỗi vụ mất tích"}
]

=== RELATIONSHIPS ===
[]

=== STATE_CHANGES ===
[
  {"entity":"Linh Vãn","field":"location","old_value":"Tòa soạn","new_value":"Văn khố","reason":"Truy theo dấu vết"}
]

=== HOOK_TYPE ===
mystery

=== DOMINANT_STRAND ===
quest
`

func TestParseAnalyzer_Valid(t *testing.T) {
	got, err := parseAnalyzerOutput(validAnalyzerEnvelope)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got.HookType != "mystery" || got.DominantStrand != "quest" {
		t.Errorf("hook/strand: %+v", got)
	}
	if len(got.Characters) != 2 || len(got.KeyEvents) != 3 {
		t.Errorf("counts: %+v", got)
	}
	if len(got.ForeshadowUpdates) != 1 || got.ForeshadowUpdates[0].ID != "hk-chen-family" {
		t.Errorf("foreshadow: %+v", got.ForeshadowUpdates)
	}
	if len(got.TimelineEvents) != 2 {
		t.Errorf("timeline: %+v", got.TimelineEvents)
	}
	if len(got.RelationshipChanges) != 0 {
		t.Errorf("relationships should be empty: %+v", got.RelationshipChanges)
	}
	if len(got.StateChanges) != 1 || got.StateChanges[0].Field != "location" {
		t.Errorf("state changes: %+v", got.StateChanges)
	}
}

func TestParseAnalyzer_RejectsInvalidHookType(t *testing.T) {
	bad := strings.Replace(validAnalyzerEnvelope, "mystery", "weird", 1)
	if _, err := parseAnalyzerOutput(bad); err == nil ||
		!strings.Contains(err.Error(), "invalid hook_type") {
		t.Fatalf("want hook_type error, got %v", err)
	}
}

func TestParseAnalyzer_RejectsPlantWithoutDescription(t *testing.T) {
	bad := strings.Replace(
		validAnalyzerEnvelope,
		`{"id":"hk-chen-family","action":"plant","description":"Gia tộc họ Trần liên quan đến chuỗi vụ mất tích"}`,
		`{"id":"hk-chen-family","action":"plant"}`,
		1,
	)
	if _, err := parseAnalyzerOutput(bad); err == nil ||
		!strings.Contains(err.Error(), "requires description") {
		t.Fatalf("want plant-without-desc error, got %v", err)
	}
}

func TestParseAnalyzer_MissingRequiredTag(t *testing.T) {
	bad := strings.Replace(validAnalyzerEnvelope, "=== HOOK_TYPE ===\nmystery\n", "", 1)
	if _, err := parseAnalyzerOutput(bad); err == nil ||
		!strings.Contains(err.Error(), "missing required tags") {
		t.Fatalf("want missing-tag error, got %v", err)
	}
}

func TestPersistChapter_FullPipeline(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Progress.Init("ch-test", 2); err != nil {
		t.Fatal(err)
	}

	// Chuẩn bị foundation: dùng ReverseFoundation+PersistFoundation giả lập Phase 2 đã hoàn thành
	fr := mustParse(t, validEnvelope, 2)
	if err := PersistFoundation(context.Background(), st, domain.PlanningTierShort, fr); err != nil {
		t.Fatal(err)
	}

	a, err := parseAnalyzerOutput(validAnalyzerEnvelope)
	if err != nil {
		t.Fatal(err)
	}
	commitTool := tools.NewCommitChapterTool(st)
	body := "Linh Vãn mở thư tố nặc danh, phát hiện một hàng chữ viết ngoệch ngoạc...\n\n(Nội dung tóm tắt, >500 chữ để LoadChapterContent vượt kiểm tra)"
	body = strings.Repeat(body, 10) // Đủ số chữ

	if err := PersistChapter(context.Background(), st, commitTool, 1, "Lần đầu gặp gỡ", body, a); err != nil {
		t.Fatalf("PersistChapter: %v", err)
	}

	prog, _ := st.Progress.Load()
	if len(prog.CompletedChapters) != 1 || prog.CompletedChapters[0] != 1 {
		t.Errorf("completed chapters wrong: %+v", prog.CompletedChapters)
	}

	hooks, err := st.World.LoadForeshadowLedger()
	if err != nil {
		t.Fatalf("load hooks: %v", err)
	}
	if len(hooks) != 1 || hooks[0].ID != "hk-chen-family" {
		t.Errorf("foreshadow not persisted: %+v", hooks)
	}

	// Nộp lại cùng một chương phải lũy đẳng (commit_chapter.IsChapterCompleted ngắn mạch)
	if err := PersistChapter(context.Background(), st, commitTool, 1, "Lần đầu gặp gỡ", body, a); err != nil {
		t.Errorf("re-import should be idempotent, got: %v", err)
	}
	prog2, _ := st.Progress.Load()
	if len(prog2.CompletedChapters) != 1 {
		t.Errorf("re-import duplicated completion: %+v", prog2.CompletedChapters)
	}
}
