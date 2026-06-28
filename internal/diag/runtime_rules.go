package diag

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/store"
)

// 运行时检测阈值.
const (
	repeatCritical = 8 // 近端lặp lại达到此次数升为 critical
	streamIdleWarn = 3 // stream_idle 累计告警阈值
)

// RuntimeRuleFunc 是运行时诊断规则统一签名（对应创作侧 RuleFunc）.
// 入参是脱敏聚合sau RuntimeCapture，产出报告型 Finding——全部 AutoNone，
// 只诊断,không产 Action（观察者纪律，见 architecture.md §2.3）.
type RuntimeRuleFunc func(rc *RuntimeCapture) []Finding

var runtimeRules = []RuntimeRuleFunc{
	repeatedErrors,
	stuckStep,
	streamIdleStorm,
}

// runtimeFindings 跑全部运行时规则.
func runtimeFindings(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, rule := range runtimeRules {
		out = append(out, rule(rc)...)
	}
	return out
}

// Diagnose 是 /diag 完整诊断入口:创作诊断 + 运行时tín hiệu + 运行时检测，
// trả về合并sau Report với原始 RuntimeCapture（供导出复用，避免lặp lại抓取）.
// 运行时 Finding 仅并入 Findings 供展示，không改 Actions——保持纯观察.
func Diagnose(s *store.Store) (Report, RuntimeCapture) {
	rep := Analyze(s)
	rc := CaptureRuntime(s)
	rep.Findings = append(rep.Findings, runtimeFindings(&rc)...)
	sortFindings(rep.Findings)
	return rep, rc
}

// repeatedErrors 只把"近端反复出现lỗi / tham sốkhông có效"判成 Finding.
// không碰普通công cụlặp lại——subagent/novel_context/read_chapter 等在长跑里天然
// 高频，累计次数không是vòng lặptín hiệu;真正"反复而không推进"由 stuckStep 兜住.
func repeatedErrors(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, r := range rc.Repeats {
		var rule, title, sugg string
		switch {
		case strings.Contains(r.Sig, " · err: "):
			rule = "RepeatedToolError"
			title = "công cụ反复报同一lỗi"
			sugg = "近端同一công cụ反复trả về同一lỗi，多为modeltham sốkhông合规或công cụ契约không符;查 agentcore công cụ校验 / prompt tham số约定（参见 #34）."
		case strings.Contains(r.Sig, "(args invalid)"):
			rule = "ArgsInvalidLoop"
			title = "tham số反复không có法解析"
			sugg = "model发来tham sốkhông có法解析却không断thử lại;看 agentcore 是否对该kiểu做了宽松强转（参见 #34）."
		default:
			continue // 普通công cụlặp lạikhông产 Finding
		}
		sev := SevWarning
		if r.Count >= repeatCritical {
			sev = SevCritical
		}
		out = append(out, Finding{
			Rule:       rule,
			Category:   CatFlow,
			Severity:   sev,
			Confidence: ConfHigh,
			AutoLevel:  AutoNone,
			Target:     "runtime.flow",
			Title:      title,
			Evidence:   fmt.Sprintf("`%s` ×%d", r.Sig, r.Count),
			Suggestion: sugg,
		})
	}
	return out
}

// stuckStep 检测 checkpoint 连续停在同一 step.
func stuckStep(rc *RuntimeCapture) []Finding {
	if rc.StuckStep == "" {
		return nil
	}
	sev := SevWarning
	if rc.StuckCount >= repeatCritical {
		sev = SevCritical
	}
	return []Finding{{
		Rule:       "StuckStep",
		Category:   CatFlow,
		Severity:   sev,
		Confidence: ConfHigh,
		AutoLevel:  AutoNone,
		Target:     "runtime.flow",
		Title:      "checkpoint 停滞在同一 step",
		Evidence:   fmt.Sprintf("连续停在 `%s` ×%d", rc.StuckStep, rc.StuckCount),
		Suggestion: "同一 step 反复ghi而không推进;结合上面lặp lại签名定位是哪个子代理卡住.",
	}}
}

// streamIdleStorm 检测流式trong断频发（#32）.
func streamIdleStorm(rc *RuntimeCapture) []Finding {
	n := rc.LogKinds["stream_idle"]
	if n < streamIdleWarn {
		return nil
	}
	return []Finding{{
		Rule:       "StreamIdleStorm",
		Category:   CatFlow,
		Severity:   SevWarning,
		Confidence: ConfHigh,
		AutoLevel:  AutoNone,
		Target:     "runtime.provider",
		Title:      "流式trong断频发（stream_idle）",
		Evidence:   fmt.Sprintf("stream_idle ×%d", n),
		Suggestion: "上游长时间không吐 token được watchdog 误杀;慢思考model调大 streamIdleTimeout，或排查 provider 连接稳定性（参见 #32）.",
	}}
}
