package reminder

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// subagentMaxConsecutiveBlocks: sau khi chặn liên tiếp N lần thì nâng cấp thành dừng hẳn, tránh mô hình yếu lặp vô hạn.
const subagentMaxConsecutiveBlocks = 3

// hardStopReasons là các lý do từ chối trả lời từ provider không thể khôi phục bằng tin nhắn giục.
// Tiêm "phải commit" vô dụng với chúng, trái lại mỗi lần tạo ra một lần gọi LLM tiêu tốn token,
// và cuối cùng nâng cấp escalate khiến coordinator điều phối lại toàn bộ SubAgent,
// cộng thêm nhiều lần lãng phí (thực tế ch02 va safety, một lần viết chương tạo 3 lần điều phối lại
// 17 lần gọi LLM, tỷ lệ trúng giảm từ 50% xuống 2.8%).
//
// Lưu ý StopReasonError / StopReasonAborted không cần đưa vào: agentcore trong
// loop.go khi nhận hai stop reason này sẽ kết thúc run ngay, không gọi StopGuard.
// Ở đây chỉ liệt kê các ngữ nghĩa từ chối trả lời của provider thực sự đến StopGuard.
var hardStopReasons map[agentcore.StopReason]struct{}{ 0: {},
	"safety":          {},
	"content_filter":  {},
}

// newCheckpointDeltaGuard tạo một StopGuard:
// sau baseline nếu chưa xuất hiện checkpoint của step chỉ định, thì từ chối end_turn.
// baseline do bên gọi tại thời điểm factory chụp, đảm bảo ngữ nghĩa per-run chính xác.
func newCheckpointDeltaGuard(st *store.Store, agentName string, requiredSteps []string, blockMsg string, baseline int) agentcore.StopGuard {
	var consecutive atomic.Int32
	need := make(map[string]struct{}, len(requiredSteps))
	for _, s := range requiredSteps {
		need[s] = struct{}{}
	}

	return func(ctx context.Context, info agentcore.StopInfo) agentcore.StopDecision {
		// provider-end từ chối cứng: không lưu vết, không tiêm tin nhắn, trực tiếp nâng cấp kết thúc.
		if _, yes := hardStopReasons[info.Reason]; yes {
			slog.Error("subagent stop_guard provider từ chối cứng, nâng cấp kết thúc",
				"module", "host.reminder", "agent", agentName, "turn", info.TurnIndex, "reason", info.Reason)
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}

		if info.Reason != agentcore.StopReasonEndTurn {
			return agentcore.StopDecision{Allow: true}
		}

		// Quét ngược: checkpoint mới ở cuối, gặp <= baseline thì break.
		all := st.Checkpoints.All()
		for i := len(all) - 1; i >= 0; i-- {
			cp := all[i]
			if cp.Seq <= baseline {
				break
			}
			if _, ok := need[cp.Step]; ok {
				consecutive.Store(0)
				return agentcore.StopDecision{Allow: true}
			}
		}
		n := consecutive.Add(1)
		if n > subagentMaxConsecutiveBlocks {
			slog.Error("subagent stop_guard chặn liên tiếp vượt giới hạn, nâng cấp thành dừng hẳn",
				"module", "host.reminder", "agent", agentName, "turn", info.TurnIndex, "consecutive", n)
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}
		slog.Warn("subagent stop_guard chặn end_turn",
			"module", "host.reminder", "agent", agentName, "turn", info.TurnIndex, "consecutive", n)
		return agentcore.StopDecision{Allow: false, InjectMessage: blockMsg}
	}
}

// NewWriterStopGuard yêu cầu writer trong vòng này phải tạo ít nhất một commit_chapter thành công.
func NewWriterStopGuard(st *store.Store) agentcore.StopGuard {
	return newCheckpointDeltaGuard(st, "writer",
		[]string{"commit"},
		"Bạn phải gọi commit_chapter để nộp chương này trước khi kết thúc. draft_chapter chỉ lưu bản nháp, không tính hoàn thành.",
	)
}

// NewArchitectStopGuard yêu cầu architect trong vòng này phải lưu ít nhất một lần save_foundation.
func NewArchitectStopGuard(st *store.Store) agentcore.StopGuard {
	return newCheckpointDeltaGuard(st, "architect",
		[]string{
			"premise", "outline", "layered_outline", "characters", "world_rules",
			"expand_arc", "append_volume", "update_compass", "complete_book",
		},
		"Bạn phải gọi save_foundation để lưu kết quả xuống đĩa trước khi kết thúc. Chỉ xuất Markdown/JSON thì xem như mất.",
	)
}

// NewEditorStopGuard yêu cầu editor trong vòng này phải lưu sản phẩm khớp với "nhiệm vụ" rồi mới kết thúc.
//
// Nhận thức nhiệm vụ: khi được điều phối tạo tóm tắt, chỉ save_review (phúc tra) không tính hoàn thành
// -- phải tạo tóm tắt tương ứng. Nếu không, editor "được điều phối tạo tóm tắt chuỗi nhưng phúc tra trước"
// sẽ thỏa mãn tiêu chí cũ lỏng lẻo và kết thúc sớm, tóm tắt chuỗi không bao giờ được lưu
// (kết hợp dispatcher khử trùng vô hiệu từng gây vòng lặp chết liên kết khung chuỗi, xem outline-exhaustion-livelock).
// Thoát StopAfterTool sẽ bỏ qua StopGuard (loop.go), nên build.go đồng bộ di chuyển save_review ra khỏi dừng cứng,
// để sau phúc tra có thể tiếp tục đến công cụ tóm tắt, rồi guard này canh gác kết thúc.
func NewEditorStopGuard(st *store.Store, task string) agentcore.StopGuard {
	switch {
	case strings.Contains(task, "save_volume_summary") || strings.Contains(task, "tóm tắt tập"):
		return newCheckpointDeltaGuard(st, "editor", []string{"volume_summary"},
			"Nhiệm vụ lần này là tạo tóm tắt tập: bạn phải gọi save_volume_summary lưu xuống đĩa rồi mới kết thúc, save_review phúc tra không tính hoàn thành.")
	case strings.Contains(task, "save_arc_summary") || strings.Contains(task, "tóm tắt chuỗi"):
		return newCheckpointDeltaGuard(st, "editor", []string{"arc_summary"},
			"Nhiệm vụ lần này là tạo tóm tắt chuỗi: bạn phải gọi save_arc_summary lưu xuống đĩa rồi mới kết thúc, save_review phúc tra không tính hoàn thành.")
	default:
		// Phúc tra hoặc nhiệm vụ tạm: chỉ cần lưu một trong review/tóm tắt là được (giữ hành vi lỏng lẻo hiện có).
		return newCheckpointDeltaGuard(st, "editor",
			[]string{"review", "arc_summary", "volume_summary"},
			"Bạn phải gọi một trong save_review / save_arc_summary / save_volume_summary để lưu kết quả xuống đĩa rồi mới kết thúc.")
	}
}
