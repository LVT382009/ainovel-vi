package diag

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/store"
)

// đang chạy时phát hiệnngưỡng.
const (
	repeatCritical = 8 // 近端lặp lại达到此次数升为 critical
	streamIdleWarn = 3 // stream_idle tích lũycảnh báongưỡng
)

// RuntimeRuleFunc 是đang chạy时诊断quy tắcthống nhấtký(对应sáng tác侧 RuleFunc).
// 入参是giảm nhạytổng hợpsau RuntimeCapture，sản phẩmbáo cáo型 Finding — — toàn bộ AutoNone，
// 只诊断,không产 Action(quan sát者纪律，见 architecture.md §2.3).
type RuntimeRuleFunc func(rc *RuntimeCapture) []Finding

var runtimeRules = []RuntimeRuleFunc{
	repeatedErrors,
	stuckStep,
	streamIdleStorm,
}

// runtimeFindings 跑toàn bộđang chạy时quy tắc.
func runtimeFindings(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, rule := range runtimeRules {
		out = append(out, rule(rc)...)
	}
	return out
}

// Diagnose 是 /diag đầy đủ诊断入口:sáng tác诊断 + đang chạy时tín hiệu + đang chạy时phát hiện，
// trả vềhợp nhấtsau Report vớigốc RuntimeCapture(供xuất复用，避免lặp lại抓取).
// đang chạy时 Finding 仅并入 Findings 供展示，không改 Actions — — 保持纯quan sát.
func Diagnose(s *store.Store) (Report, RuntimeCapture) {
	rep := Analyze(s)
	rc := CaptureRuntime(s)
	rep.Findings = append(rep.Findings, runtimeFindings(&rc)...)
	sortFindings(rep.Findings)
	return rep, rc
}

// repeatedErrors 只把"近端反复出现lỗi / tham sốkhông có效"判成 Finding.
// không碰普通công cụlặp lại — — subagent/novel_context/read_chapter 等在长跑里天然
// 高频，tích lũy次数không是vòng lặptín hiệu;真正"反复而không推进"由 stuckStep 兜住.
func repeatedErrors(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, r := range rc.Repeats {
		var rule, title, sugg string
		switch {
		case strings.Contains(r.Sig, " · err: "):
			rule = "RepeatedToolError"
			title = "công cụ反复报同一lỗi"
			sugg = "近端同一công cụ反复trả về同一lỗi，多为modeltham sốkhônghợp quy或công cụkhế ướckhông符;查 agentcore công cụkiểm chứng / prompt tham sốthỏa thuận(参见 #34)."
		case strings.Contains(r.Sig, "(args invalid)"):
			rule = "ArgsInvalidLoop"
			title = "tham số反复không có法phân tích"
			sugg = "model发来tham sốkhông có法phân tích却không断thử lại;看 agentcore 是否对该kiểu做了lỏng强转(参见 #34)."
		default:
			continue // 普通công cụlặp lạikhông产 Finding
		}
		sev := SevWarning
		if r.Count >= repeatCritical {
			sev = SevCritical
		}
		out = append(out, Finding{
			Rule: rule,
			Category: CatFlow,
			Severity: sev,
			Confidence: ConfHigh,
			AutoLevel: AutoNone,
			Target: "runtime.flow",
			Title: title,
			Evidence: fmt.Sprintf("`%s` ×%d", r.Sig, r.Count),
			Suggestion: sugg,
		})
	}
	return out
}

// stuckStep phát hiện checkpoint liên tục停在同一 step.
func stuckStep(rc *RuntimeCapture) []Finding {
	if rc.StuckStep == "" {
		return nil
	}
	sev := SevWarning
	if rc.StuckCount >= repeatCritical {
		sev = SevCritical
	}
	return []Finding{{
		Rule: "StuckStep",
		Category: CatFlow,
		Severity: sev,
		Confidence: ConfHigh,
		AutoLevel: AutoNone,
		Target: "runtime.flow",
		Title: "checkpoint 停滞在同一 step",
		Evidence: fmt.Sprintf("liên tục停在 `%s` ×%d", rc.StuckStep, rc.StuckCount),
		Suggestion: "同一 step 反复ghi而không推进;结合上面lặp lạiký定位是哪个子đại diện卡住.",
	}}
}

// streamIdleStorm phát hiện流式trong断频发(#32).
func streamIdleStorm(rc *RuntimeCapture) []Finding {
	n := rc.LogKinds["stream_idle"]
	if n < streamIdleWarn {
		return nil
	}
	return []Finding{{
		Rule: "StreamIdleStorm",
		Category: CatFlow,
		Severity: SevWarning,
		Confidence: ConfHigh,
		AutoLevel: AutoNone,
		Target: "runtime.provider",
		Title: "流式trong断频发(stream_idle)",
		Evidence: fmt.Sprintf("stream_idle ×%d", n),
		Suggestion: "上游长时间không吐 token được watchdog 误杀;慢思考model调大 streamIdleTimeout，或排查 provider kết nốiổn định性(参见 #32).",
	}}
}
