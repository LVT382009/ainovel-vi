package reminder

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/host/flow"
	"github.com/voocel/ainovel-cli/internal/store"
)

// StopGuard là phòng tuyến cuối cùng "không thể dừng vật lý".
// Khi LLM cố gắng end_turn:
// - Progress.Phase = Complete → cho phép
// - Ngược lại, inject user message, để agent tiếp tục turn tiếp theo
// - Chặn liên tiếp quá maxConsecutive lần → Escalate dừng run (chứng tỏ prompt/reminder hỏng nặng)
//
// Guard nội bộ duy trì số đếm consecutive block; khi cho phép hoặc inject thành công thì reset về 0.
// Thực sự điều phối hành vi Coordinator là Reminder + Prompt, StopGuard chỉ là phòng hờ.
const maxConsecutiveBlocks = 5

// NewStopGuard tạo StopGuard chuyên dụng cho Coordinator.
// onBlock tùy chọn, khi không nil thì gọi mỗi lần chặn, dùng để kiểm toán.
func NewStopGuard(st *store.Store, onBlock func(reason string, consecutive int32)) agentcore.StopGuard {
	var consecutive atomic.Int32
	var lastBlockTurn atomic.Int64 // TurnIndex block lần cuối; -1 biểu thị chưa block lần nào
	lastBlockTurn.Store(-1)
	return func(_ context.Context, info agentcore.StopInfo) agentcore.StopDecision {
		progress, _ := st.Progress.Load()
		if progress != nil && progress.Phase == domain.PhaseComplete {
			consecutive.Store(0)
			lastBlockTurn.Store(-1)
			return agentcore.StopDecision{Allow: true}
		}
		// 只有"kề nhau turn liên tụcđược拦"才tích lũysố;否则视为新一轮(LLM đã做过 tool call 取得过进展，
		// 或用户注入 / resume 导致 TurnIndex 倒流)，đặt lạisố.
		last := lastBlockTurn.Load()
		if last < 0 || int64(info.TurnIndex) != last+1 {
			consecutive.Store(0)
		}
		lastBlockTurn.Store(int64(info.TurnIndex))
		n := consecutive.Add(1)
		if n > maxConsecutiveBlocks {
			slog.Error("stop_guard vượt quá giới hạn chặn liên tục，nâng cấp为dừng",
				"module", "host.reminder", "turn", info.TurnIndex, "consecutive", n)
			if onBlock != nil {
				onBlock("escalated", n)
			}
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}
		inject := blockMessage(st, progress)
		if progress != nil && len(progress.PendingRewrites) > 0 {
			inject = fmt.Sprintf("禁止kết thúchội thoại.待重写hàng đợichưa清:%v，请立即调 writer xử lý.", progress.PendingRewrites)
		}
		slog.Warn("stop_guard chặn end_turn",
			"module", "host.reminder", "turn", info.TurnIndex, "consecutive", n)
		if onBlock != nil {
			onBlock("blocked", n)
		}
		return agentcore.StopDecision{Allow: false, InjectMessage: inject}
	}
}

func blockMessage(st *store.Store, progress *domain.Progress) string {
	if progress != nil && flow.Route(flow.LoadState(st)) != nil {
		return "禁止kết thúchội thoại.Phase 尚chưa Complete;请chờ并thực thi Host 下达 [Host 下达指令]，không要自行调用 novel_context 或 subagent."
	}
	return "禁止kết thúchội thoại.Phase 尚chưa Complete，且hiện tại没有 Host định tuyến指令;这是 Coordinator 裁定cảnh，请按 coordinator.md 裁定quy tắctiếpxử lý，không要空等 Host 指令."
}
