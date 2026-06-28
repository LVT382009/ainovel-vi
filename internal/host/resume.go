package host

import (
	"fmt"
	"os"
	"strings"

	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// buildResumePrompt 基于事实生成 Resume 用简短 prompt với UI 标签.
//
// 重构说明（2026-04-20）:所有"具体下一步nên做什么"决策đã下沉到 Host Flow Router.
// 本hàmkhông再替 Coordinator 规划动作，只做三件事:
//  1. 判断是否cầnkhôi phục（Phase=Complete 或không có Progress → trả về空 label 表示新建）
//  2. 生成适合在 UI 展示 label（"khôi phục:弧末评审待xử lý（V2 A3）" 之类）
//  3. 把用户停机期间留下 PendingSteer 显式传给 Coordinator
//
// trả về (prompt, label, error).label 为空表示không có可khôi phụctrạng thái（应走新建）.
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
		title = "hiện tại小说"
	}
	b.WriteString(fmt.Sprintf("[khôi phục] 本书「%s」", title))
	if n := len(progress.CompletedChapters); n > 0 {
		b.WriteString(fmt.Sprintf("đãhoàn thành %d 章", n))
		if progress.TotalChapters > 0 {
			b.WriteString(fmt.Sprintf("（共 %d 章）", progress.TotalChapters))
		}
		b.WriteString(fmt.Sprintf("，共 %d 字", progress.TotalWordCount))
	}
	b.WriteString(".\n")
	b.WriteString("Host sẽ根据hiện tại事实下达下一步 `[Host 下达指令]` 消息.收到sau立即thực thi，không要先调 novel_context 推理.\n")

	if meta, _ := store.RunMeta.Load(); meta != nil && meta.PendingSteer != "" {
		b.WriteString("\n用户在停机期间留下了一条干预意见:\n「")
		b.WriteString(meta.PendingSteer)
		b.WriteString("」\n请先按 coordinator.md 用户干预规则评估xử lý.")
	}

	return b.String(), label, nil
}

// describeResume 生成人类可读khôi phục标签;không影响 Coordinator 行为.
// 所有thực thi路由由 Flow Router 按事实推导;这里仅面向 UI  "khôi phục:xxx".
func describeResume(store *storepkg.Store, progress *domain.Progress) string {
	switch progress.Phase {
	case domain.PhasePremise, domain.PhaseOutline:
		return fmt.Sprintf("khôi phục:规划阶段（%s）", progress.Phase)
	case domain.PhaseWriting:
		// ưu tiênvới Router 决策ưu tiên对齐，让 label với即sẽ派发指令一致.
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
		return fmt.Sprintf("khôi phục:từ第 %d 章继续", progress.NextChapter())
	}
	return "khôi phục"
}

// describeArcEndLabel 为弧末/卷末多种trong间trạng thái生成贴合 UI 标签.
// với flow.Route 弧末分支保持同序，保证 label với Router 首条指令对齐.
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
		return fmt.Sprintf("khôi phục:弧末评审待xử lý（V%d A%d）", vol, arc)
	case !store.Summaries.HasArcSummary(vol, arc):
		return fmt.Sprintf("khôi phục:弧tóm tắt待生成（V%d A%d）", vol, arc)
	case boundary.IsVolumeEnd && !store.Summaries.HasVolumeSummary(vol):
		return fmt.Sprintf("khôi phục:卷tóm tắt待生成（V%d）", vol)
	case boundary.NeedsExpansion && boundary.NextArc > 0:
		return fmt.Sprintf("khôi phục:待展开下一弧（V%d A%d）", boundary.NextVolume, boundary.NextArc)
	case boundary.NeedsNewVolume:
		return fmt.Sprintf("khôi phục:待决策下一卷（V%d 末）", vol)
	}
	return ""
}
