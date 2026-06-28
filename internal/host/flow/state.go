package flow

import (
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
)

// LoadState đọc từ Store tất cả sự kiện cần thiết cho Route.
// Đây là "ranh giới IO" của tuyến đường: toàn bộ đọc tập trung ở đây, Route giữ nguyên.
// Lỗi đọc điền mặc định bảo thủ (has*=false, boundary=nil), khiến Router thiên hướng gán lại thay vì bỏ qua.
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

	// Chỉ tính biên cungArc khi chế độ phân tầng VÀ có chuong đã hoàn thành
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
