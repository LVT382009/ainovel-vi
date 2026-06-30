package reminder

import (
	"context"
	"log/slog"
	"strings"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/store"
)

// subagentMaxConsecutiveBlocks chặn liên tục N lầnsaunâng cấp为dừng，避免弱model死vòng lặp.
const subagentMaxConsecutiveBlocks = 3

// hardStopReasons 是không có法用催促消息khôi phục provider 端拒答nguyên nhân.注入
// "phải commit" 对它们không có效，反而每次产生一次đầy đủ LLM 调用 token tiêu thụ，
// 并cuối cùngnâng cấp escalate sau让 coordinator 重派整个 SubAgent，叠加多倍lãng phí
// (实测 ch02 撞 safety 时一次写章产生 3 次重派 17 次 LLM 调用,命trong率
// từ 50% 跌到 2.8%).
//
// 注意 StopReasonError / StopReasonAborted khôngcần列入:agentcore 在
// loop.go 收到这两种 stop reason 时trực tiếpdừng run，根本không会调用 StopGuard.
// 这里只列那些会真正走到 StopGuard provider 拒答语义.
var hardStopReasons = map[agentcore.StopReason]struct{}{
	"safety": {},
	"content_filter": {},
}

// newCheckpointDeltaGuard 构造一个 StopGuard:
// 在 baseline 之sau若chưa出现指定 step checkpoint，则từ chối end_turn.
// baseline 由调用方在 factory 时刻捕获，bảo đảm per-run 语义正确.
func newCheckpointDeltaGuard(st *store.Store, agentName string, requiredSteps []string, blockMsg string) agentcore.StopGuard {
	var baseline int64
	if cp := st.Checkpoints.LatestGlobal(); cp != nil {
		baseline = cp.Seq
	}
	need := make(map[string]struct{}, len(requiredSteps))
	for _, s := range requiredSteps {
		need[s] = struct{}{}
	}
	var consecutive atomic.Int32
	return func(_ context.Context, info agentcore.StopInfo) agentcore.StopDecision {
		// không可khôi phụclỗi:trực tiếpnâng cấp，khônglãng phí一次催促.
		if _, hard := hardStopReasons[info.Message.StopReason]; hard {
			slog.Error("subagent stop_guard phát hiện到dừng máy không thể khôi phục，立即nâng cấp",
				"module", "host.reminder", "agent", agentName,
				"turn", info.TurnIndex, "stop_reason", info.Message.StopReason)
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}
		// 倒序quét:新 checkpoint 在尾部，遇到 <= baseline 即可 break.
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
			slog.Error("subagent stop_guard vượt quá giới hạn chặn liên tục，nâng cấp为dừng",
				"module", "host.reminder", "agent", agentName, "turn", info.TurnIndex, "consecutive", n)
			return agentcore.StopDecision{Allow: false, Escalate: true}
		}
		slog.Warn("subagent stop_guard chặn end_turn",
			"module", "host.reminder", "agent", agentName, "turn", info.TurnIndex, "consecutive", n)
		return agentcore.StopDecision{Allow: false, InjectMessage: blockMsg}
	}
}

// NewWriterStopGuard 要求 writer 本轮至少产生一次thành công commit_chapter.
func NewWriterStopGuard(st *store.Store) agentcore.StopGuard {
	return newCheckpointDeltaGuard(st, "writer",
		[]string{"commit"},
		"你phải调用 commit_chapter nộp本章sau才能kết thúc.draft_chapter 只是lưunháp，không算hoàn thành.",
	)
}

// NewArchitectStopGuard 要求 architect 本轮至少ghi xuống一次 save_foundation.
func NewArchitectStopGuard(st *store.Store) agentcore.StopGuard {
	return newCheckpointDeltaGuard(st, "architect",
		[]string{
			"premise", "outline", "layered_outline", "characters", "world_rules",
			"expand_arc", "append_volume", "update_compass", "complete_book",
		},
		"你phải调用 save_foundation sẽsản phẩmghi xuốngsau才能kết thúc.只xuất Markdown/JSON 文字等于丢失.",
	)
}

// NewEditorStopGuard 要求 editor 本轮ghi xuốngvới"nhiệm vụ"khớp产物sau才能kết thúc.
//
// nhiệm vụ感知:được派去tạotóm tắt时，仅 save_review(xem lại)không算hoàn thành — — phảisản phẩm对应tóm tắt.
// 否则"được派tạochuỗitóm tắt却先xem lại" editor 会满足旧lỏng判据提trướckết thúc，chuỗitóm tắt永khôngghi xuống
// (phối hợp dispatcher loại trùng lặp哑火曾导致tậptrong骨架chuỗi死vòng lặp，详见 outline-exhaustion-livelock).
// StopAfterTool thoát会绕过 StopGuard(loop.go)，nên build.go đồng bộ把 save_review 移出硬停，
// 让xem lạisau能tiếp走到tóm tắtcông cụ，再由本 guard 把关收尾.
func NewEditorStopGuard(st *store.Store, task string) agentcore.StopGuard {
	switch {
	case strings.Contains(task, "save_volume_summary") || strings.Contains(task, "tậptóm tắt"):
		return newCheckpointDeltaGuard(st, "editor", []string{"volume_summary"},
			"本次nhiệm vụ是tạotậptóm tắt:你phải调用 save_volume_summary ghi xuốngsau才能kết thúc，save_review xem lạikhông算hoàn thành.")
	case strings.Contains(task, "save_arc_summary") || strings.Contains(task, "chuỗitóm tắt"):
		return newCheckpointDeltaGuard(st, "editor", []string{"arc_summary"},
			"本次nhiệm vụ是tạochuỗitóm tắt:你phải调用 save_arc_summary ghi xuốngsau才能kết thúc，save_review xem lạikhông算hoàn thành.")
	default:
		// 评审或tạm thờinhiệm vụ:任一xem xét/tóm tắtghi xuống即可(保持既有lỏng行为).
		return newCheckpointDeltaGuard(st, "editor",
			[]string{"review", "arc_summary", "volume_summary"},
			"你phải调用 save_review / save_arc_summary / save_volume_summary 之一ghi xuốngkết quảsau才能kết thúc.")
	}
}
