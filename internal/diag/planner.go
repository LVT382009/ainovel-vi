package diag

import "fmt"

// PlanActions generates executable actions based on high-confidence Findings.
// Only Findings with Confidence==high && AutoLevel==safe will produce Actions.
func PlanActions(findings []Finding) []Action {
	var actions []Action
	seen := make(map[string]struct{})

	for _, f := range findings {
		if f.Confidence != ConfHigh || f.AutoLevel != AutoSafe {
			continue
		}
		if _, ok := seen[f.Rule]; ok {
			continue
		}
		seen[f.Rule] = struct{}{}

		actions = append(actions, planRule(f)...)
	}
	return actions
}

func planRule(f Finding) []Action {
	key := findingFingerprint(f)

	switch f.Rule {
	case "PhaseFlowMismatch":
		return []Action{
			{SourceRule: f.Rule, Kind: ActionEmitNotice, Severity: f.Severity, Summary: f.Title, Message: f.Title, Fingerprint: key},
			{SourceRule: f.Rule, Kind: ActionEnqueueFollowUp, Severity: f.Severity, Summary: "Sửa lỗi trạng thái máy bất thường", Message: "Trạng thái máy bất thường: " + f.Evidence + ". Vui lòng kiểm tra và sửa progress phase/flow trước, rồi mới tiếp tục chạy.", Fingerprint: key},
		}
	case "OutlineExhausted":
		return []Action{
			{SourceRule: f.Rule, Kind: ActionEnqueueFollowUp, Severity: f.Severity, Summary: "Xử lý đại cương cạn kiệt", Message: "Số chương đã hoàn thành đạt đến giới hạn đã quy hoạch. Vui lòng ưu tiên gọi Architect để mở chuỗi tiếp theo hoặc thêm tập mới, rồi mới tiếp tục viết.", Fingerprint: key},
		}
	case "OrphanedSteer":
		return []Action{
			{SourceRule: f.Rule, Kind: ActionEnqueueFollowUp, Severity: f.Severity, Summary: "消费chưaxử lý用户干预", Message: "存在chưa消费用户干预指令，请ưu tiênxử lý pending steer sau再tiếphiện tạinhiệm vụ.", Fingerprint: key},
		}
	default:
		return nil
	}
}

func findingFingerprint(f Finding) string {
	return fmt.Sprintf("%s|%s|%s|%s", f.Rule, f.Target, f.Title, f.Evidence)
}
