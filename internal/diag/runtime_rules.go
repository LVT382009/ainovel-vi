package diag

import (
	"fmt"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// Ngưỡng phát hiện Runtime.
const (
	repeatCritical = 8 // Trùng gần cuối đạt số lần này nâng lên critical
	streamIdleWarn = 3 // Ngưỡng cảnh báo tích lũy stream_idle
)

// RuntimeRuleFunc là chữ ký thống nhất của quy tắc chẩn đoán Runtime (tương ứng với RuleFunc phía sáng tác).
// Tham số vào là RuntimeCapture sau khi ẩn danh tổng hợp, sinh Finding kiểu báo cáo——tất cả AutoNone,
// chỉ chẩn đoán, không sinh Action (kỷ luật người quan sát, xem architecture.md §2.3).
type RuntimeRuleFunc func(rc *RuntimeCapture) []Finding

var runtimeRules = []RuntimeRuleFunc{
	repeatedErrors,
	stuckStep,
	streamIdleStorm,
}

// runtimeFindings chạy tất cả quy tắc Runtime.
func runtimeFindings(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, rule := range runtimeRules {
		out = append(out, rule(rc)...)
	}
	return out
}

// Diagnose là đầu vào chẩn đoán hoàn chỉnh /diag: chẩn đoán sáng tác + tín hiệu Runtime + phát hiện Runtime,
// trả về Report đã hợp nhất và RuntimeCapture gốc (dùng lại khi xuất, tránh chụp lại).
// Finding Runtime chỉ đưa vào Findings để hiển thị, không đổi Actions——giữ thuần quan sát.
func Diagnose(s *store.Store) (Report, RuntimeCapture) {
	rep := Analyze(s)
	rc := CaptureRuntime(s)
	rep.Findings = append(rep.Findings, runtimeFindings(&rc)...)
	sortFindings(rep.Findings)
	return rep, rc
}

// repeatedErrors chỉ phán "lỗi/ tham số không hợp lệ xuất hiện lặp lại gần cuối" thành Finding.
// Không đụng trùng công cụ bình thường——subagent/novel_context/read_chapter v.v. trong chạy dài
// tự nhiên tần suất cao, số lần tích lũy không phải tín hiệu vòng lặp; "lặp lại mà không tiến" thật
// do stuckStep bao trùm.
func repeatedErrors(rc *RuntimeCapture) []Finding {
	var out []Finding
	for _, r := range rc.Repeats {
		var rule, title, sugg string
		switch {
		case strings.Contains(r.Sig, " · err: "):
			rule = "RepeatedToolError"
			title = "Công cụ lặp lại cùng lỗi"
			sugg = "Cùng công cụ gần cuối lặp trả lại cùng lỗi, đa phần là tham số mô hình không hợp lệ hoặc contr công cụ không khớp; kiểm tra xác thực công cụ agentcore / quy ước tham số prompt (xem #34)."
		case strings.Contains(r.Sig, "(args invalid)"):
			rule = "ArgsInvalidLoop"
			title = "Tham số lặp lại không thể phân tích"
			sugg = "Tham số mô hình gửi đến không thể phân tích lại tiếp tục thử lại; xem agentcore có chuyển đổi mạnh lỏng lẻo cho loại đó chưa (xem #34)."
		default:
			continue // Trùng công cụ bình thường không sinh Finding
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

// stuckStep phát hiện checkpoint liên tiếp dừng ở cùng step.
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
		Title:      "Checkpoint dừng đọng ở cùng step",
		Evidence:   fmt.Sprintf("Liên tiếp dừng ở `%s` ×%d", rc.StuckStep, rc.StuckCount),
		Suggestion: "Cùng step viết lại nhiều lần mà không thúc đẩy; kết hợp chữ ký trùng lặp phía trên để định vị tiểu tác tử nào bị kẹt.",
	}}
}

// streamIdleStorm phát hiện gián đoạn streaming thường xuyên (#32).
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
		Title:      "Gián đoạn streaming thường xuyên (stream_idle)",
		Evidence:   fmt.Sprintf("stream_idle ×%d", n),
		Suggestion: "Thượng du lâu không trả lời token bị watchdog nhầm giết; mô hình suy nghĩ chậm tăng streamIdleTimeout, hoặc kiểm tra ổn định kết nối provider (xem #32).",
	}}
}
