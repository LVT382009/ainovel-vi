package reminder

import (
	"context"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// StopGuard là hàng rào cuối cùng chống "dừng máy vật lý".
// Khi LLM cố gắng end_turn:
//   - Progress.Phase = Complete → cho phép đi qua
//   - Ngược lại chèn user message, để agent tiếp tục turn tiếp theo
//   - Chặn liên tiếp quá maxConsecutive lần → Escalate chấm dứt run (chứng tỏ prompt/reminder hỏng nặng)
//
// Guard bên trong duy trì bộ đếm consecutive block; một khi cho phép đi qua hoặc chèn thành công thì đặt lại về 0.
// Thực sự điều khiển hành vi Coordinator là Reminder + Prompt, StopGuard chỉ là phương án dự phòng.
const maxConsecutiveBlocks = 5

// NewStopGuard khởi tạo StopGuard dành riêng cho Coordinator.
// onBlock tùy chọn, khác nil thì gọi mỗi lần chặn, dùng để kiểm toán.
func NewStopGuard(st *store.Store, onBlock func(reason string, consecutive int32)) agentcore.StopGuard {
	var consecutive atomic.Int32
	var lastBlockTurn atomic.Int64 // TurnIndex của lần block trước; -1 nghĩa là chưa block lần nào
	lastBlockTurn.Store(-1)
	return func(_ context.Context, info agentcore.StopInfo) agentcore.StopDecision {
		progress, _ := st.Progress.Load()
		if progress != nil && progress.Phase == domain.PhaseComplete {
			consecutive.Store(0)
			lastBlockTurn.Store(-1)
			return agentcore.StopDecision{Allow: true}
		}
		// Chỉ "turn liên tiếp bị chặn" mới cộng dồn; ngược lại coi như vòng mới (LLM đã thực hiện tool call
		// có tiến triển, hoặc người dùng chèn / resume khiến TurnIndex đảo ngược), đặt lại bộ đếm.
		last := lastBlockTurn.Load()
		if last < 0 || int64(info.TurnIndex) != last+1 {
			consecutive.Store(0)
		}
		lastBlockTurn.Store(int64(info.TurnIndex))
		n := consecutive.Add(1)
		if n > maxConsecutiveBlocks {
			slog.Error("stop_guard chặn liên tiếp vượt giới hạn, nâng cấp thành chấm dứt",
				"module", "host.reminder", "turn", info.TurnIndex, "consecutive", n)
			if onBlock != nil {
				onBlock("escalated", n)
			}
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}
		inject := "Cấm kết thúc hội thoại. Phase chưa Complete, xin tiếp tục bước tiếp theo (kiểm tra novel_context hoặc gọi sub-agent)."
		if progress != nil && len(progress.PendingRewrites) > 0 {
			inject = fmt.Sprintf("Cấm kết thúc hội thoại. Hàng đợi viết lại chưa trống: %v, xin gọi writer xử lý ngay.", progress.PendingRewrites)
		}
		slog.Warn("stop_guard chặn end_turn",
			"module", "host.reminder", "turn", info.TurnIndex, "consecutive", n)
		if onBlock != nil {
			onBlock("blocked", n)
		}
		return agentcore.StopDecision{Allow: false, InjectMessage: inject}
	}
}
