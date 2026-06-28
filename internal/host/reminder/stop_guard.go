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

// StopGuard 是"物理không可停机"最sau防线.
// 当 LLM 试图 end_turn 时:
//   - Progress.Phase = Complete → 放行
//   - 否则注入 user message，让 agent 继续下一 turn
//   - 连续chặn超过 maxConsecutive 次 → Escalate dừng run（说明 prompt/reminder 严重失灵）
//
// Guard nội bộ维护 consecutive block 计数;一旦成功放行或成功注入sau重置为 0.
// 真正驱动 Coordinator 行为是 Reminder + Prompt，StopGuard 只是phòng hờ.
const maxConsecutiveBlocks = 5

// NewStopGuard 构造 Coordinator 专用 StopGuard.
// onBlock 可选，非 nil 时每次chặn调一次，用于审计.
func NewStopGuard(st *store.Store, onBlock func(reason string, consecutive int32)) agentcore.StopGuard {
	var consecutive atomic.Int32
	var lastBlockTurn atomic.Int64 // 上次 block  TurnIndex;-1 表示尚chưa block 过
	lastBlockTurn.Store(-1)
	return func(_ context.Context, info agentcore.StopInfo) agentcore.StopDecision {
		progress, _ := st.Progress.Load()
		if progress != nil && progress.Phase == domain.PhaseComplete {
			consecutive.Store(0)
			lastBlockTurn.Store(-1)
			return agentcore.StopDecision{Allow: true}
		}
		// 只有"相邻 turn 连续được拦"才累计计数;否则视为新一轮（LLM đã做过 tool call 取得过进展，
		// 或用户注入 / resume 导致 TurnIndex 倒流），重置计数.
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
	return "禁止kết thúchội thoại.Phase 尚chưa Complete，且hiện tại没有 Host 路由指令;这是 Coordinator 裁定cảnh，请按 coordinator.md 裁定规则继续xử lý，không要空等 Host 指令."
}
