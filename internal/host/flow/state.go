package flow

import (
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// LoadState từ Store đọc tất cả sự kiện mà Route cần.
// Đây là ranh giới IO của route: tất cả đọc tập trung ở đây, Route giữ thuần.
// đọc thất bại điền theo mặc định bảo thủ (has*=false, boundary=nil), để Router thiên về phân lại thay vì bỏ qua.
func LoadState(store *storepkg.Store) State {
	s := State{
		FoundationMissing: store.FoundationMissing(),
	}
	progress, err := store.Progress.Load()
	if err != nil || progress == nil {
		return s
	}
	s.Progress = progress

	if n := len(progress.CompletedChapters); n > 0 {
		s.LastCompleted = progress.CompletedChapters[n-1]
	}

	// Ranh giới chuỗi chỉ tính trong chế độ phân lớp và khi đã hoàn thành chương
	if progress.Layered && s.LastCompleted > 0 {
		if boundary, berr := store.Outline.CheckArcBoundary(s.LastCompleted); berr == nil && boundary != nil {
			s.ArcBoundary = boundary
			if boundary.IsArcEnd {
				s.HasArcReview = store.World.HasArcReview(s.LastCompleted)
				s.HasArcSummary = store.Summaries.HasArcSummary(boundary.Volume, boundary.Arc)
				if boundary.IsVolumeEnd {
					s.HasVolumeSummary = store.Summaries.HasVolumeSummary(boundary.Volume)
				}
			}
		}
	}

	return s
}
