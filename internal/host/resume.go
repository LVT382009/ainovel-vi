package host

import (
	"fmt"
	"os"
	"strings"

	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// buildResumePrompt dựa trên sự thật tạo Resume dùng prompt ngắn với UI label.
//
// Ghi chú tái cấu trúc (2026-04-20): tất cả quyết định "bước tiếp theo nên làm gì cụ thể" đã chuyển xuống Host Flow Router.
// Hàm này không thay Coordinator lập kế hoạch hành động, chỉ làm ba việc:
// 1. Xác định có cần khôi phục hay không (Phase=Complete hoặc không có Progress → trả về label rỗng nghĩa là tạo mới)
// 2. Tạo label phù hợp hiển thị trên UI ("khôi phục: đánh giá cuối chuỗi đang chờ xử lý (V2 A3)" v.v.)
// 3. Truyền PendingSteer do người dùng để lại trong thời gian dừng cho Coordinator
//
// trả về (prompt, label, error). label rỗng nghĩa là không có trạng thái khôi phục (nên tạo mới).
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
		title = "tiểu thuyết hiện tại"
	}
	b.WriteString(fmt.Sprintf("[khôi phục] tiểu thuyết「%s」", title))
	if n := len(progress.CompletedChapters); n > 0 {
		b.WriteString(fmt.Sprintf(" đã hoàn thành %d chương", n))
		if progress.TotalChapters > 0 {
			b.WriteString(fmt.Sprintf("(共 %d 章)", progress.TotalChapters))
		}
		b.WriteString(fmt.Sprintf("，共 %d 字", progress.TotalWordCount))
	}
	b.WriteString(".\n")
	b.WriteString("Host sẽ根据hiện tại事实下达下一步 `[Host 下达指令]` 消息.收到sau立即thực thi，không要先调 novel_context suy luận.\n")

	if meta, _ := store.RunMeta.Load(); meta != nil && meta.PendingSteer != "" {
		b.WriteString("\n用户在停机期间留下了一条干预ý kiến:\n「")
		b.WriteString(meta.PendingSteer)
		b.WriteString("」\n请先按 coordinator.md 用户干预quy tắcđánh giáxử lý.")
	}

	return b.String(), label, nil
}

// describeResume tạo人类可读khôi phụcnhãn;khôngtác động Coordinator 行为.
// 所有thực thiđịnh tuyến由 Flow Router 按事实推导;这里仅面向 UI "khôi phục:xxx".
func describeResume(store *storepkg.Store, progress *domain.Progress) string {
	switch progress.Phase {
	case domain.PhasePremise, domain.PhaseOutline:
		return fmt.Sprintf("khôi phục:规划phễu(%s)", progress.Phase)
	case domain.PhaseWriting:
		// ưu tiênvới Router quyết địnhưu tiêncăn，让 label với即sẽ派发指令nhất quán.
		if pending, _ := store.Signals.LoadPendingCommit(); pending != nil {
			return fmt.Sprintf("khôi phục:第 %d 章nộptrong断", pending.Chapter)
		}
		if len(progress.PendingRewrites) > 0 {
			verb := "重写"
			if progress.Flow == domain.FlowPolishing {
				verb = "打磨"
			}
			return fmt.Sprintf("%skhôi phục:%d 章待xử lý", verb, len(progress.PendingRewrites))
		}
		if progress.Flow == domain.FlowReviewing {
			return "khôi phục:xem xéttrong断"
		}
		if progress.InProgressChapter > 0 {
			return fmt.Sprintf("khôi phục:第 %d 章进行trong", progress.InProgressChapter)
		}
		if label := describeArcEndLabel(store, progress); label != "" {
			return label
		}
		return fmt.Sprintf("khôi phục:từ第 %d 章tiếp", progress.NextChapter())
	}
	return "khôi phục"
}

// describeArcEndLabel 为chuỗi末/tập末多种trong间trạng tháitạo贴合 UI nhãn.
// với flow.Route chuỗi末分支保持同序，bảo đảm label với Router 首条指令căn.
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
		return fmt.Sprintf("khôi phục:chuỗi末评审待xử lý(V%d A%d)", vol, arc)
	case !store.Summaries.HasArcSummary(vol, arc):
		return fmt.Sprintf("khôi phục:chuỗitóm tắt待tạo(V%d A%d)", vol, arc)
	case boundary.IsVolumeEnd && !store.Summaries.HasVolumeSummary(vol):
		return fmt.Sprintf("khôi phục:tậptóm tắt待tạo(V%d)", vol)
	case boundary.NeedsExpansion && boundary.NextArc > 0:
		return fmt.Sprintf("khôi phục:待mở下一chuỗi(V%d A%d)", boundary.NextVolume, boundary.NextArc)
	case boundary.NeedsNewVolume:
		return fmt.Sprintf("khôi phục:待quyết định下一tập(V%d 末)", vol)
	}
	return ""
}
