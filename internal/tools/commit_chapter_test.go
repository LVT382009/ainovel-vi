package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

func TestCommitChapterRejectsNonPendingRewrite(t *testing.T) {
	dir := t.TempDir()
	store := store.NewStore(dir)
	if err := store.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := store.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := store.Progress.MarkChapterComplete(2, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}
	if err := store.Progress.SetPendingRewrites([]int{2}, "thử cần viết lại"); err != nil {
		t.Fatalf("SetPendingRewrites: %v", err)
	}
	if err := store.Progress.SetFlow(domain.FlowRewriting); err != nil {
		t.Fatalf("SetFlow: %v", err)
	}
	if err := store.Drafts.SaveDraft(3, "Đây là nội dung chương sai."); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}

	tool := NewCommitChapterTool(store)
	args, err := json.Marshal(map[string]any{
		"chapter":         3,
		"summary":         "nộp sai",
		"characters":      []string{"nhân vật chính"},
		"key_events":      []string{"nộp nhầm"},
		"timeline_events": []any{},
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil {
		t.Fatal("expected commit to be rejected during rewrite flow")
	}

	if _, err := os.Stat(dir + "/chapters/03.md"); !os.IsNotExist(err) {
		t.Fatalf("chapter should not be persisted, stat err=%v", err)
	}

	progress, err := store.Progress.Load()
	if err != nil {
		t.Fatalf("LoadProgress: %v", err)
	}
	if len(progress.CompletedChapters) != 1 || progress.CompletedChapters[0] != 2 {
		t.Fatalf("completed chapters should only contain original chapter 2, got %v", progress.CompletedChapters)
	}
	if progress.CurrentChapter != 3 {
		t.Fatalf("current chapter should not advance beyond original progress, got %d", progress.CurrentChapter)
	}
}

func TestCommitChapterAllowsPendingRewrite(t *testing.T) {
	dir := t.TempDir()
	store := store.NewStore(dir)
	if err := store.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := store.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := store.Progress.MarkChapterComplete(2, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}
	if err := store.Progress.SetPendingRewrites([]int{2}, "thử cần viết lại"); err != nil {
		t.Fatalf("SetPendingRewrites: %v", err)
	}
	if err := store.Progress.SetFlow(domain.FlowRewriting); err != nil {
		t.Fatalf("SetFlow: %v", err)
	}
	if err := store.Drafts.SaveDraft(2, "Đây là nội dung chương đúng chờ viết lại."); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}

	tool := NewCommitChapterTool(store)
	args, err := json.Marshal(map[string]any{
		"chapter":         2,
		"summary":         "nộp đúng",
		"characters":      []string{"nhân vật chính"},
		"key_events":      []string{"hoàn thành viết lại"},
		"timeline_events": []any{},
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if _, err := os.Stat(dir + "/chapters/02.md"); err != nil {
		t.Fatalf("chapter should be persisted: %v", err)
	}

	progress, err := store.Progress.Load()
	if err != nil {
		t.Fatalf("LoadProgress: %v", err)
	}
	if len(progress.CompletedChapters) != 1 || progress.CompletedChapters[0] != 2 {
		t.Fatalf("unexpected completed chapters: %v", progress.CompletedChapters)
	}
	pending, err := store.Signals.LoadPendingCommit()
	if err != nil {
		t.Fatalf("LoadPendingCommit: %v", err)
	}
	if pending != nil {
		t.Fatalf("expected pending commit cleared, got %+v", pending)
	}
}

// TestCommitChapterUpdatesCastLedger xác nhận: commit_chapter cộng dồn characters của chương vào cast_ledger,
// brief_role do cast_intros cung cấp được sử dụng, và nhân vật cốt lõi trong characters.json không vào ledger.
func TestCommitChapterUpdatesCastLedger(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	// Thiết lập hồ sơ nhân vật cốt lõi (những nhân vật này không nên vào cast_ledger)
	if err := s.Characters.Save([]domain.Character{
		{Name: "Lâm Mặc", Role: "nhân vật chính", Tier: "core"},
		{Name: "Lý Thanh Nghiên", Role: "đạo sư", Tier: "important"},
	}); err != nil {
		t.Fatalf("Save core characters: %v", err)
	}
	if err := s.Drafts.SaveDraft(1, "Nội dung chương một, Lâm Mặc gặp chủ quán trọ Lão Chu và tiểu hầu A Vân."); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}

	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter":    1,
		"summary":    "Lâm Mặc nhập quán trọ",
		"characters": []string{"Lâm Mặc", "Lý Thanh Nghiên", "Lão Chu", "A Vân"},
		"key_events": []string{"nhập trọ"},
		"cast_intros": []any{
			map[string]any{"name": "Lão Chu", "brief_role": "chủ quán trọ"},
			map[string]any{"name": "A Vân", "brief_role": "tiểu hầu quán trọ"},
		},
	})
	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	entries, err := s.Cast.Load()
	if err != nil {
		t.Fatalf("Cast.Load: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 ledger entries (Lão Chu/A Vân), got %d: %+v", len(entries), entries)
	}
	byName := map[string]domain.CastEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e, ok := byName["Lão Chu"]; !ok || e.BriefRole != "chủ quán trọ" || e.FirstSeenChapter != 1 {
		t.Errorf("Lão Chu entry wrong: %+v", e)
	}
	if e, ok := byName["A Vân"]; !ok || e.BriefRole != "tiểu hầu quán trọ" || e.AppearanceCount != 1 {
		t.Errorf("A Vân entry wrong: %+v", e)
	}
	if _, ok := byName["Lâm Mặc"]; ok {
		t.Errorf("nhân vật cốt lõi Lâm Mặc không nên vào ledger")
	}
	if _, ok := byName["Lý Thanh Nghiên"]; ok {
		t.Errorf("nhân vật cốt lõi Lý Thanh Nghiên không nên vào ledger")
	}
}

// TestCommitChapterRejectsPolishWithoutDraftChange xác nhận: chương hoàn thành vào hàng đợi đánh bóng/viết lại,
// nếu writer bỏ qua draft_chapter mà commit trực tiếp (drafts và chapters nội dung hoàn toàn giống nhau),
// commit_chapter phải từ chối, bắt buộc writer phải gọi draft_chapter viết phiên bản mới trước.
// TestCommitChapterNonLayeredRecompletesAfterRework xác nhận sách phi phân tầng sau khi hoàn thành, qua reopen làm lại,
// sau khi commit chương sửa xong, hàng đợi trống thì tự động quay lại complete (bổ sung nhánh phi phân tầng xét kết thúc sau drain).
func TestCommitChapterNonLayeredRecompletesAfterRework(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 2); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	// Hai chương viết xong và hoàn thành. Chương 2 chuẩn bị drafts/chapters, cung cấp cho việc nộp làm lại.
	ch2 := "Nội dung gốc chương hai, dùng để mô phỏng bản bản cuối đã nộp."
	if err := s.Drafts.SaveDraft(2, ch2); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := s.Drafts.SaveFinalChapter(2, ch2); err != nil {
		t.Fatalf("SaveFinalChapter: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(1, 100, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete(1): %v", err)
	}
	if err := s.Progress.MarkChapterComplete(2, len([]rune(ch2)), "", ""); err != nil {
		t.Fatalf("MarkChapterComplete(2): %v", err)
	}
	if err := s.Progress.MarkComplete(); err != nil {
		t.Fatalf("MarkComplete: %v", err)
	}

	// reopen chương 2 → phase về writing, PendingRewrites=[2], flow=rewriting
	if err := s.Progress.Reopen([]int{2}, "làm lại"); err != nil {
		t.Fatalf("Reopen: %v", err)
	}

	// Nộp làm lại (bản nháp cần khác bản bản cuối mới được thông qua)
	if err := s.Drafts.SaveDraft(2, ch2+"\n\nĐoạn mới thêm sau làm lại."); err != nil {
		t.Fatalf("SaveDraft (reworked): %v", err)
	}
	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter":    2,
		"summary":    "tóm tắt sau làm lại",
		"characters": []string{"nhân vật chính"},
		"key_events": []string{"dọn dẹp"},
	})
	raw, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute rework commit: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if payload["book_complete"] != true {
		t.Errorf("book_complete = %v, want true", payload["book_complete"])
	}

	p, _ := s.Progress.Load()
	if p.Phase != domain.PhaseComplete {
		t.Errorf("phase = %s, want complete (phải tự động kết thúc lại)", p.Phase)
	}
	if len(p.PendingRewrites) != 0 {
		t.Errorf("PendingRewrites = %v, want empty", p.PendingRewrites)
	}
}

// TestCommitChapterLayeredReopenRecompletesDespiteOpenThread xác nhận chốt lại: sách phân tầng qua reopen
// làm lại, dù compass vẫn có chuỗi dài chưa khép (làm lại có thể gây xáo trộn), sau khi trống cũng theo
// "kết cấu hoàn chỉnh" mà kết thúc lại — không kẹt ở writing, triệt tiêu vòng lặp chết vượt giới hạn viết tiếp ở cuối quyển
// (§6.5 / known_outline_exhaustion gia tộc).
// Phản chứng: nếu đường dẫn reopen vẫn dùng lớp chất lượng layeredBookComplete, chuỗi dài mở trong ví dụ này
// sẽ trả về false, book_complete là giả, bài kiểm tra sẽ thất bại.
func TestCommitChapterLayeredReopenRecompletesDespiteOpenThread(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 0); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	// Một quyển một chuỗi hai chương, tất cả đã triển khai
	foundation := NewSaveFoundationTool(s)
	layeredArgs, _ := json.Marshal(map[string]any{
		"type": "layered_outline",
		"content": []map[string]any{{
			"index": 1, "title": "Quyển một", "theme": "chủ đề",
			"arcs": []map[string]any{{
				"index": 1, "title": "Chuỗi một", "goal": "mục tiêu",
				"chapters": []map[string]any{
					{"title": "Chương đầu", "core_event": "khởi", "hook": "tiếp"},
					{"title": "Chương sau", "core_event": "kế", "hook": "kết"},
				},
			}},
		}},
		"scale": "long",
	})
	if _, err := foundation.Execute(context.Background(), layeredArgs); err != nil {
		t.Fatalf("Execute layered: %v", err)
	}

	// Hai chương viết xong lưu xuống và hoàn thành
	ch2 := "Nội dung gốc chương hai, mô phỏng bản bản cuối đã nộp."
	for ch, body := range map[int]string{1: "Nội dung chương một.", 2: ch2} {
		if err := s.Drafts.SaveDraft(ch, body); err != nil {
			t.Fatalf("SaveDraft %d: %v", ch, err)
		}
		if err := s.Drafts.SaveFinalChapter(ch, body); err != nil {
			t.Fatalf("SaveFinalChapter %d: %v", ch, err)
		}
		if err := s.Progress.MarkChapterComplete(ch, len([]rune(body)), "", ""); err != nil {
			t.Fatalf("MarkChapterComplete %d: %v", ch, err)
		}
	}
	if err := s.Progress.MarkComplete(); err != nil {
		t.Fatalf("MarkComplete: %v", err)
	}

	// Mô phỏng "làm lại gây xáo trộn chuỗi dài": compass vẫn có chuỗi dài chưa khép
	if err := s.Outline.SaveCompass(domain.StoryCompass{EndingDirection: "nhân vật chính về quê", OpenThreads: []string{"kẻ thù chưa trừ"}}); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}

	// reopen chương 2 → nộp làm lại (bản nháp cần khác bản bản cuối mới được thông qua)
	if err := s.Progress.Reopen([]int{2}, "làm lại"); err != nil {
		t.Fatalf("Reopen: %v", err)
	}
	if err := s.Drafts.SaveDraft(2, ch2+"\n\nĐoạn mới thêm sau làm lại."); err != nil {
		t.Fatalf("SaveDraft reworked: %v", err)
	}
	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter": 2, "summary": "tóm tắt làm lại", "characters": []string{"nhân vật chính"}, "key_events": []string{"dọn dẹp"},
	})
	raw, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute rework commit: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if bc, _ := out["book_complete"].(bool); !bc {
		t.Error("sau khi reopen làm lại trống hàng đợi phải theo kết cấu hoàn chỉnh mà kết thúc lại (dù chuỗi dài chưa khép)")
	}
	p, _ := s.Progress.Load()
	if p.Phase != domain.PhaseComplete {
		t.Errorf("phase = %s, want complete", p.Phase)
	}
	if p.ReopenedFromComplete {
		t.Error("sau khi kết thúc lại ReopenedFromComplete phải được xóa")
	}
}

func TestCommitChapterRejectsPolishWithoutDraftChange(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	// Mô phỏng chương 2 đã hoàn thành bình thường: nội dung drafts và chapters giống nhau.
	original := "Nội dung gốc chương hai, dùng để mô phỏng bản bản cuối đã nộp."
	if err := s.Drafts.SaveDraft(2, original); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if err := s.Drafts.SaveFinalChapter(2, original); err != nil {
		t.Fatalf("SaveFinalChapter: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(2, len([]rune(original)), "mystery", "quest"); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	// Vào hàng đợi đánh bóng: Flow=Polishing, PendingRewrites=[2]
	if err := s.Progress.SetPendingRewrites([]int{2}, "thử đánh bóng"); err != nil {
		t.Fatalf("SetPendingRewrites: %v", err)
	}
	if err := s.Progress.SetFlow(domain.FlowPolishing); err != nil {
		t.Fatalf("SetFlow: %v", err)
	}

	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter":    2,
		"summary":    "giả vờ đánh bóng",
		"characters": []string{"nhân vật chính"},
		"key_events": []string{"không thay đổi"},
	})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected to rejected drafts final content")
	}

	// Viết thêm một bản nháp khác → phải thông qua
	polished := original + "\n\nĐoạn mới thêm sau đánh bóng."
	if err := s.Drafts.SaveDraft(2, polished); err != nil {
		t.Fatalf("SaveDraft polished: %v", err)
	}
	args2, _ := json.Marshal(map[string]any{
		"chapter":    2,
		"summary":    "đánh bóng thật",
		"characters": []string{"nhân vật chính"},
		"key_events": []string{"cải thiện"},
	})
	if _, err := tool.Execute(context.Background(), args2); err != nil {
		t.Fatalf("polished commit should succeed: %v", err)
	}
}

func TestCommitChapterLayeredRejectsOutOfRangeChapter(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 0); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	// Tạo một layered_outline, chỉ có 1 quyển 1 chuỗi 1 chương
	foundation := NewSaveFoundationTool(s)
	layeredArgs, _ := json.Marshal(map[string]any{
		"type": "layered_outline",
		"content": []map[string]any{{
			"index": 1, "title": "Quyển một", "theme": "chủ đề",
			"arcs": []map[string]any{{
				"index": 1, "title": "Chuỗi một", "goal": "mục tiêu",
				"chapters": []map[string]any{
					{"title": "Chương đầu", "core_event": "khởi", "hook": "tiếp"},
				},
			}},
		}},
		"scale": "long",
	})
	if _, err := foundation.Execute(context.Background(), layeredArgs); err != nil {
		t.Fatalf("Execute layered: %v", err)
	}
	_ = s.Progress.UpdatePhase(domain.PhaseWriting)

	// Commit chương vượt giới hạn 2 phải thất bại chắc
	if err := s.Drafts.SaveDraft(2, "Nội dung chương vượt giới hạn, phải bị chặn."); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter":    2,
		"summary":    "chương vượt giới hạn",
		"characters": []string{"nhân vật chính"},
		"key_events": []string{"không nên được cho phép"},
	})
	_, err := tool.Execute(context.Background(), args)
	if err == nil {
		t.Fatal("expected commit to fail when chapter out of layered outline range")
	}

	// Tệp chương không nên lưu xuống, Progress không nên tiến triển
	if _, statErr := os.Stat(dir + "/chapters/02.md"); !os.IsNotExist(statErr) {
		t.Fatalf("chapter 2 should not be persisted, stat err=%v", statErr)
	}

	progress, _ := s.Progress.Load()
	if len(progress.CompletedChapters) != 0 {
		t.Fatalf("CompletedChapters should stay empty, got %v", progress.CompletedChapters)
	}
}

// TestCommitChapterLayeredAutoCompletesWhenDone xác nhận chốt kết thúc xác định chế độ phân tầng:
// đại cương triển khai hết và viết xong + không có chuỗi khung + không làm lại + mồi tiềm ẩn bằng không +
// chuỗi dài la bàn đã khép thì, chương cuối commit tự động đẩy Phase=Complete,
// không phụ thuộc kiến trúc sư chủ động gọi complete_book.
// Đây là sửa chữa livelock được đưa vào sau khi 9bf26a5 xóa kết thúc tự động phân tầng
// (cuối quyển mô hình không append cũng không complete → viết tay vượt giới hạn chết lặp).
func TestCommitChapterLayeredAutoCompletesWhenDone(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 0); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	// Một quyển một chuỗi hai chương, tất cả đã triển khai (không có chuỗi khung)
	foundation := NewSaveFoundationTool(s)
	layeredArgs, _ := json.Marshal(map[string]any{
		"type": "layered_outline",
		"content": []map[string]any{{
			"index": 1, "title": "Quyển một", "theme": "chủ đề",
			"arcs": []map[string]any{{
				"index": 1, "title": "Chuỗi một", "goal": "mục tiêu",
				"chapters": []map[string]any{
					{"title": "Chương đầu", "core_event": "khởi", "hook": "tiếp"},
					{"title": "Chương sau", "core_event": "kế", "hook": "kết"},
				},
			}},
		}},
		"scale": "long",
	})
	if _, err := foundation.Execute(context.Background(), layeredArgs); err != nil {
		t.Fatalf("Execute layered: %v", err)
	}
	// La bàn chuỗi dài đã khép (OpenThreads rỗng)
	if err := s.Outline.SaveCompass(domain.StoryCompass{EndingDirection: "nhân vật chính về quê"}); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}
	_ = s.Progress.UpdatePhase(domain.PhaseWriting)

	tool := NewCommitChapterTool(s)
	commit := func(ch int) map[string]any {
		if err := s.Drafts.SaveDraft(ch, fmt.Sprintf("Nội dung chương %d, dùng để kiểm tra kết thúc xác định.", ch)); err != nil {
			t.Fatalf("SaveDraft %d: %v", ch, err)
		}
		args, _ := json.Marshal(map[string]any{
			"chapter": ch, "summary": "tóm tắt", "characters": []string{"nhân vật chính"}, "key_events": []string{"sự kiện"},
		})
		raw, err := tool.Execute(context.Background(), args)
		if err != nil {
			t.Fatalf("Execute ch%d: %v", ch, err)
		}
		var out map[string]any
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("Unmarshal ch%d: %v", ch, err)
		}
		return out
	}

	// Chương 1: chưa viết xong, không nên kết thúc
	if bc, _ := commit(1)["book_complete"].(bool); bc {
		t.Fatal("viết xong chương 1 không nên kích hoạt kết thúc")
	}
	if p, _ := s.Progress.Load(); p.Phase == domain.PhaseComplete {
		t.Fatal("viết xong chương 1 phase không nên là complete")
	}

	// Chương 2 (chương cuối): phải tự động kết thúc
	if bc, _ := commit(2)["book_complete"].(bool); !bc {
		t.Fatal("viết xong chương cuối phải tự động kết thúc")
	}
	if p, _ := s.Progress.Load(); p.Phase != domain.PhaseComplete {
		t.Fatalf("expected phase=complete, got %s", p.Phase)
	}
}

// TestCommitChapterLayeredNoAutoCompleteWithOpenThreads xác nhận tính bảo thủ: vẫn có chuỗi dài hoạt động
// thì dù chương viết đầy cũng không tự động kết thúc, giao quyền phán xét "có tiếp tục không" cho kiến trúc sư.
func TestCommitChapterLayeredNoAutoCompleteWithOpenThreads(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 0); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	foundation := NewSaveFoundationTool(s)
	layeredArgs, _ := json.Marshal(map[string]any{
		"type": "layered_outline",
		"content": []map[string]any{{
			"index": 1, "title": "Quyển một", "theme": "chủ đề",
			"arcs": []map[string]any{{
				"index": 1, "title": "Chuỗi một", "goal": "mục tiêu",
				"chapters": []map[string]any{{"title": "Chương đầu", "core_event": "khởi", "hook": "tiếp"}},
			}},
		}},
		"scale": "long",
	})
	if _, err := foundation.Execute(context.Background(), layeredArgs); err != nil {
		t.Fatalf("Execute layered: %v", err)
	}
	// Vẫn có chuỗi dài hoạt động chưa khép
	if err := s.Outline.SaveCompass(domain.StoryCompass{EndingDirection: "nhân vật chính về quê", OpenThreads: []string{"kẻ thù chưa trừ"}}); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}
	_ = s.Progress.UpdatePhase(domain.PhaseWriting)

	if err := s.Drafts.SaveDraft(1, "Nội dung chương duy nhất, nhưng chuỗi dài chưa khép."); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	tool := NewCommitChapterTool(s)
	args, _ := json.Marshal(map[string]any{
		"chapter": 1, "summary": "tóm tắt", "characters": []string{"nhân vật chính"}, "key_events": []string{"sự kiện"},
	})
	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if p, _ := s.Progress.Load(); p.Phase == domain.PhaseComplete {
		t.Fatal("khi chuỗi dài hoạt động chưa khép không nên tự động kết thúc")
	}
}
