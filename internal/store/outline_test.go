package store

import (
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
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
	// Chỉ có 1 quyển 1 chuỗi 1 chương, và không phải Final → nên kích hoạt NeedsNewVolume
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "Quyển 1", Theme: "Khởi đầu",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "Chuỗi đầu", Goal: "Mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "Chương 1", CoreEvent: "Mở đầu", Hook: "Tiếp tục"}},
		}},
	}})

	b, err := s.Outline.CheckArcBoundary(1) // Chương 1 = chương cuối chuỗi/quyển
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
	// Chương cuối quyển duy nhất → kích hoạt NeedsNewVolume, Router cho kiến trúc sư chọn 1 trong 2:
	// append_volume tiếp viết / complete_book kết thúc.
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "Quyển duy nhất", Theme: "Chủ đề",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "Chuỗi duy nhất", Goal: "Thu gọn",
			Chapters: []domain.OutlineEntry{{Title: "Chương cuối", CoreEvent: "Kết thúc", Hook: "Không"}},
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
	// 2 chuỗi: chuỗi 1 kết thúc nên trỏ sang chuỗi 2, không kích hoạt NeedsNewVolume
	s := setupLayered(t, []domain.VolumeOutline{{
		Index: 1, Title: "Quyển 1", Theme: "Khởi đầu",
		Arcs: []domain.ArcOutline{
			{Index: 1, Title: "Chuỗi đầu", Goal: "Mục tiêu", Chapters: []domain.OutlineEntry{{Title: "Chương 1", CoreEvent: "Sự kiện", Hook: "Điểm nhấn"}}},
			{Index: 2, Title: "Chuỗi thứ hai", Goal: "Mục tiêu 2", EstimatedChapters: 10},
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
		Index: 1, Title: "Quyển 1", Theme: "Khởi đầu",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "Chuỗi đầu", Goal: "Mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "Chương", CoreEvent: "Sự kiện", Hook: "Điểm nhấn"}},
		}},
	}})

	validVol := domain.VolumeOutline{
		Index: 2, Title: "Quyển 2", Theme: "Nâng cấp",
		Arcs: []domain.ArcOutline{{
			Index: 1, Title: "Chuỗi 1", Goal: "Mục tiêu",
			Chapters: []domain.OutlineEntry{{Title: "Chương mới", CoreEvent: "Tiến triển", Hook: "Điểm nhấn"}},
		}},
	}

	// Thêm bình thường phải thành công
	if err := s.AppendVolume(validVol); err != nil {
		t.Fatalf("AppendVolume valid: %v", err)
	}

	// Index không tăng → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{
		Index: 1, Title: "Trùng lặp", Theme: "x",
		Arcs: []domain.ArcOutline{{Index: 1, Title: "Chuỗi", Goal: "g", Chapters: []domain.OutlineEntry{{Title: "ch", CoreEvent: "e", Hook: "h"}}}},
	}); err == nil {
		t.Fatal("expected error for non-increasing index")
	}

	// Không có chuỗi → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{Index: 3, Title: "Trống", Theme: "x"}); err == nil {
		t.Fatal("expected error for volume with no arcs")
	}

	// Chuỗi đầu không có chương → thất bại
	if err := s.AppendVolume(domain.VolumeOutline{
		Index: 3, Title: "Khung", Theme: "x",
		Arcs: []domain.ArcOutline{{Index: 1, Title: "Chuỗi", Goal: "g", EstimatedChapters: 10}},
	}); err == nil {
		t.Fatal("expected error for first arc without chapters")
	}
}

// Ghi chú: ngữ nghĩa từ chối append quyển Final trước đây đã được hạ xuống tầng save_foundation (Phase=Complete từ chối),
// xem save_foundation_test.go::TestSaveFoundationAppendVolumeRejectsAfterComplete.
// Tầng store chỉ giữ kiểm tra cấu trúc (Index tăng / chuỗi đầu có chương v.v.).

func TestSaveAndLoadCompass(t *testing.T) {
	s := NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	// Direction trống phải thất bại
	if err := s.Outline.SaveCompass(domain.StoryCompass{EstimatedScale: "3 quyển"}); err == nil {
		t.Fatal("expected error for empty ending_direction")
	}

	// Lưu bình thường
	compass := domain.StoryCompass{
		EndingDirection: "Nhân vật chính đối mặt với sự lựa chọn cuối cùng",
		OpenThreads:     []string{"Manh mối A", "Mối quan hệ B"},
		EstimatedScale:  "Dự kiến 4-6 quyển",
		LastUpdated:     12,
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
	if loaded.EndingDirection != "Nhân vật chính đối mặt với sự lựa chọn cuối cùng" {
		t.Fatalf("expected direction %q, got %q", "Nhân vật chính đối mặt với sự lựa chọn cuối cùng", loaded.EndingDirection)
	}
	if len(loaded.OpenThreads) != 2 {
		t.Fatalf("expected 2 threads, got %d", len(loaded.OpenThreads))
	}
}
