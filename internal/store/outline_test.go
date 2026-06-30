package store

import (
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
)

func setupLayered(t *testing.T, volumes []domain.VolumeOutline) *Store {
	t.Helper()
	s := NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 0); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.Outline.SaveLayeredOutline(volumes); err != nil {
		t.Fatalf("SaveLayeredOutline: %v", err)
	}
	if err := s.Progress.SetLayered(true); err != nil {
		t.Fatalf("SetLayered: %v", err)
	}
	return s
}

func TestCheckArcBoundaryNeedsNewVolume(t *testing.T) {
	// 只有 1 tập 1 chuỗi 1 章，且非 Final → 应kích hoạt NeedsNewVolume
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "第一tập", Theme: "起步",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "首chuỗi", Goal: "mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "第一章", CoreEvent: "开局", Hook: "tiếp"}},
		}},
	}})

	b, err := s.Outline.CheckArcBoundary(1) // 第 1 章 = chuỗi/tập最sau一章
	if err != nil {
		t.Fatalf("CheckArcBoundary: %v", err)
	}
	if b == nil {
		t.Fatal("expected boundary, got nil")
	}
	if !b.IsArcEnd || !b.IsVolumeEnd {
		t.Fatalf("expected arc+volume end, got arc=%v vol=%v", b.IsArcEnd, b.IsVolumeEnd)
	}
	if !b.NeedsNewVolume {
		t.Fatal("expected NeedsNewVolume=true")
	}
	if b.NextVolume != 0 || b.NextArc != 0 {
		t.Fatalf("expected no next, got vol=%d arc=%d", b.NextVolume, b.NextArc)
	}
}

func TestCheckArcBoundaryLastVolumeRequiresDecision(t *testing.T) {
	// 单tập最sau一章 → kích hoạt NeedsNewVolume，让 Router 让kiến trúc师二选一:
	// append_volume tiếp viết / complete_book 收尾.
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "唯一tập", Theme: "chủ đề",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "唯一chuỗi", Goal: "收束",
			Chapters: []domain.OutlineEntry{{Title: "chương cuối", CoreEvent: "kết", Hook: "không có"}},
		}},
	}})

	b, err := s.Outline.CheckArcBoundary(1)
	if err != nil {
		t.Fatalf("CheckArcBoundary: %v", err)
	}
	if !b.NeedsNewVolume {
		t.Fatal("expected NeedsNewVolume=true at last expanded chapter")
	}
	if b.HasNextArc() {
		t.Fatal("expected no next arc")
	}
}

func TestCheckArcBoundaryNextArcInSameVolume(t *testing.T) {
	// 2 chuỗi:第 1 chuỗikết thúc应指向第 2 chuỗi，khôngkích hoạt NeedsNewVolume
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "第一tập", Theme: "起步",
		Arcs: []domain.ArcOutline{
			{Index: 1, Title: "首chuỗi", Goal: "mục tiêu", Chapters: []domain.OutlineEntry{{Title: "章一", CoreEvent: "sự kiện", Hook: "móc nối"}}},
			{Index: 2, Title: "次chuỗi", Goal: "mục tiêu2", EstimatedChapters: 10},
		},
	}})

	b, err := s.Outline.CheckArcBoundary(1)
	if err != nil {
		t.Fatalf("CheckArcBoundary: %v", err)
	}
	if !b.IsArcEnd {
		t.Fatal("expected arc end")
	}
	if b.IsVolumeEnd {
		t.Fatal("expected not volume end (second arc exists)")
	}
	if b.NeedsNewVolume {
		t.Fatal("expected NeedsNewVolume=false")
	}
	if b.NextVolume != 1 || b.NextArc != 2 {
		t.Fatalf("expected next vol=1 arc=2, got vol=%d arc=%d", b.NextVolume, b.NextArc)
	}
	if !b.NeedsExpansion {
		t.Fatal("expected NeedsExpansion=true for skeleton arc")
	}
}

func TestAppendVolumeValidation(t *testing.T) {
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "第一tập", Theme: "起步",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "首chuỗi", Goal: "mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "章", CoreEvent: "sự kiện", Hook: "móc nối"}},
		}},
	}})

	validVol := domain.VolumeOutline{
		Index: 2, Title: "第二tập", Theme: "nâng cấp",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "chuỗi一", Goal: "mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "新章", CoreEvent: "推进", Hook: "móc nối"}},
		}},
	}

	// 正常thêm vào应thành công
	if err := s.AppendVolume(validVol); err != nil {
		t.Fatalf("AppendVolume valid: %v", err)
	}

	// Index khôngtăng dần → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{
		Index: 1, Title: "lặp lại", Theme: "x",
		Arcs: []domain.ArcOutline{{Index: 1, Title: "chuỗi", Goal: "g", Chapters: []domain.OutlineEntry{{Title: "ch", CoreEvent: "e", Hook: "h"}}}},
	}); err == nil {
		t.Fatal("expected error for non-increasing index")
	}

	// không cóchuỗi → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{Index: 3, Title: "空", Theme: "x"}); err == nil {
		t.Fatal("expected error for volume with no arcs")
	}

	// 首chuỗikhông cóchương → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{
		Index: 3, Title: "骨架", Theme: "x",
		Arcs: []domain.ArcOutline{{Index: 1, Title: "chuỗi", Goal: "g", EstimatedChapters: 10}},
	}); err == nil {
		t.Fatal("expected error for first arc without chapters")
	}
}

// 注:原先用 Final tậptừ chối append 语义đã下沉到 save_foundation 层(Phase=Complete từ chối)，
// 见 save_foundation_test.go::TestSaveFoundationAppendVolumeRejectsAfterComplete.
// store 层只保留cấu trúc性kiểm chứng(Index tăng dần / 首chuỗi含chương等).

func TestSaveAndLoadCompass(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// 空 direction 应thất bại
	if err := s.Outline.SaveCompass(domain.StoryCompass{EstimatedScale: "3 tập"}); err == nil {
		t.Fatal("expected error for empty ending_direction")
	}

	// 正常lưu
	compass := domain.StoryCompass{
		EndingDirection: "主角面对cuối cùng抉择",
		OpenThreads: []string{"线索A", "quan hệB"},
		EstimatedScale: "预计 4-6 tập",
		LastUpdated: 12,
	}
	if err := s.Outline.SaveCompass(compass); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}

	loaded, err := s.Outline.LoadCompass()
	if err != nil {
		t.Fatalf("LoadCompass: %v", err)
	}
	if loaded == nil {
		t.Fatal("expected compass, got nil")
	}
	if loaded.EndingDirection != "主角面对cuối cùng抉择" {
		t.Fatalf("expected direction %q, got %q", "主角面对cuối cùng抉择", loaded.EndingDirection)
	}
	if len(loaded.OpenThreads) != 2 {
		t.Fatalf("expected 2 threads, got %d", len(loaded.OpenThreads))
	}
}
