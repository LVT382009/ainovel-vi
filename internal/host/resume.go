package host

import (
	"fmt"
	"os"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
)

// buildResumePrompt sinh prompt ngắn gọn và nhãn UI dùng Resume dựa trên sự thật.
//
// Ghi chú tái cấu trúc (2026-04-20): mọi quyết định "bước tiếp theo cụ thể nên làm gì" đã hạ xuống Host Flow Router.
// Hàm này không thay Coordinator lên kế hoạch hành động, chỉ làm ba việc:
// 1. Xét có cần khôi phục không (Phase=Complete hoặc không có Progress → trả về label rỗng nghĩa là tạo mới)
// 2. Sinh label phù hợp hiển thị UI (kiểu "Khôi phục: xem xét cuối chuỗi cần xử lý (V2 A3)")
// 3. Truyền PendingSteer do người dùng để lại khi dừng máy tường minh cho Coordinator
//
// Trả về (prompt, label, error). Label rỗng nghĩa là không có trạng thái khôi phục (nên tạo mới).
func buildResumePrompt(store *storepkg.Store) (string, string, error) {
	progress, err := store.Progress.Load()
	if err != nil && !os.IsNotExist(err) {
		return "", "", err
	}
	if progress == nil || progress.Phase == domain.PhaseComplete {
		return "", "", nil
	}

	label := describeResume(store, progress)

	var b strings.Builder
	title := progress.NovelName
	if title == "" {
		title = "Tiểu thuyết hiện tại"
	}
	b.WriteString(fmt.Sprintf("[Khôi phục] Truyện「%s」", title))
	if n := len(progress.CompletedChapters); n > 0 {
		b.WriteString(fmt.Sprintf("Đã hoàn thành %d chương", n))
		if progress.TotalChapters > 0 {
			b.WriteString(fmt.Sprintf("（tổng %d chương）", progress.TotalChapters))
		}
		b.WriteString(fmt.Sprintf("，tổng %d tự", progress.TotalWordCount))
	}
	b.WriteString("。\n")
	b.WriteString("Host sẽ đưa ra lệnh tiếp theo `[Host Lệnh]` dựa theo sự thật hiện tại. Nhận được thì thực hiện ngay, đừng gọi novel_context suy luận trước.\n")

	if meta, _ := store.RunMeta.Load(); meta != nil && meta.PendingSteer != "" {
		b.WriteString("\nNgười dùng đã để lại một ý kiến can thiệp trong lúc dừng máy:\n「")
		b.WriteString(meta.PendingSteer)
		b.WriteString("」\nHãy xử lý theo quy tắc can thiệp người dùng trong coordinator.md trước.")
	}

	return b.String(), label, nil
}

// describeResume sinh nhãn khôi phục dễ đọc; không ảnh hưởng hành vi Coordinator.
// Mọi tuyến thực thi do Flow Router suy diễn theo sự thật; đây chỉ hướng UI "Khôi phục: xxx".
func describeResume(store *storepkg.Store, progress *domain.Progress) string {
	switch progress.Phase {
	case domain.PhasePremise, domain.PhaseOutline:
		return fmt.Sprintf("Khôi phục: giai đoạn lập kế hoạch（%s）", progress.Phase)
	case domain.PhaseWriting:
		// Mức ưu tiên căn chỉnh với quyết định của Router, đảm bảo label khớp lệnh sắp gửi.
		if pending, _ := store.Signals.LoadPendingCommit(); pending != nil {
			return fmt.Sprintf("Khôi phục: chương %d gửi bị gián đoạn", pending.Chapter)
		}
		if len(progress.PendingRewrites) > 0 {
			verb := "Viết lại"
			if progress.Flow == domain.FlowPolishing {
				verb = "Trau chuốt"
			}
			return fmt.Sprintf("%s khôi phục: %d chương cần xử lý", verb, len(progress.PendingRewrites))
		}
		if progress.Flow == domain.FlowReviewing {
			return "Khôi phục: xem xét bị gián đoạn"
		}
		if progress.InProgressChapter > 0 {
			return fmt.Sprintf("Khôi phục: chương %d đang thực hiện", progress.InProgressChapter)
		}
		if label := describeArcEndLabel(store, progress); label != "" {
			return label
		}
		return fmt.Sprintf("Khôi phục: tiếp tục từ chương %d", progress.NextChapter())
	}
	return "Khôi phục"
}

// describeArcEndLabel sinh nhãn phù hợp UI cho nhiều trạng thái trung gian cuối chuỗi/tập.
// Giữ cùng thứ tự nhánh cuối chuỗi với flow.Route, đảm bảo label khớp lệnh đầu tiên của Router.
func describeArcEndLabel(store *storepkg.Store, progress *domain.Progress) string {
	if !progress.Layered || len(progress.CompletedChapters) == 0 {
		return ""
	}
	lastCh := progress.CompletedChapters[len(progress.CompletedChapters)-1]
	boundary, err := store.Outline.CheckArcBoundary(lastCh)
	if err != nil || boundary == nil || !boundary.IsArcEnd {
		return ""
	}
	vol, arc := boundary.Volume, boundary.Arc
	switch {
	case !store.World.HasArcReview(lastCh):
		return fmt.Sprintf("Khôi phục: xem xét cuối chuỗi cần xử lý（V%d A%d）", vol, arc)
	case !store.Summaries.HasArcSummary(vol, arc):
		return fmt.Sprintf("Khôi phục: tóm tắt chuỗi cần tạo（V%d A%d）", vol, arc)
	case boundary.IsVolumeEnd && !store.Summaries.HasVolumeSummary(vol):
		return fmt.Sprintf("Khôi phục: tóm tắt tập cần tạo（V%d）", vol)
	case boundary.NeedsExpansion && boundary.NextArc > 0:
		return fmt.Sprintf("Khôi phục: cần triển khai chuỗi tiếp theo（V%d A%d）", boundary.NextVolume, boundary.NextArc)
	case boundary.NeedsNewVolume:
		return fmt.Sprintf("Khôi phục: cần quyết định tập tiếp theo（V%d cuối）", vol)
	}
	return ""
}
