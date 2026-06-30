package tools

import (
	"strings"

	"github.com/voocel/ainovel-cli/internal/domain"
)

var premiseHeadingAliases = map[string]string{
	"题材定位": "题材定位",
	"题材和基调": "题材和基调",
	"lõixung đột": "lõixung đột",
	"主角mục tiêu": "主角mục tiêu",
	"kết方向": "终局方向",
	"终局方向": "终局方向",
	"写作禁区": "写作禁区",
	"khác biệt化卖点": "khác biệt化卖点",
	"khác biệt化móc nối": "khác biệt化móc nối",
	"lõi兑现cam kết": "lõi兑现cam kết",
	"nên事引擎": "nên事引擎",
	"quan hệ/trưởng thành主线": "quan hệ/trưởng thành主线",
	"nâng cấpđường dẫn": "nâng cấpđường dẫn",
	"trongđoạnbước ngoặt": "trongđoạnbước ngoặt",
	"trong期转向": "trongđoạnbước ngoặt",
	"终局命题": "终局命题",
	"短篇thích ứng性": "短篇thích ứng性",
	"本作为什么适合短篇/单tập收束": "短篇thích ứng性",
}

func parsePremiseSections(premise string) map[string]string {
	lines := strings.Split(premise, "\n")
	sections := make(map[string]string)
	var current string
	var body []string

	flush := func() {
		if current == "" {
			return
		}
		text := strings.TrimSpace(strings.Join(body, "\n"))
		if text != "" {
			sections[current] = text
		}
		body = body[:0]
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if heading, ok := canonicalPremiseHeading(trimmed); ok {
			flush()
			current = heading
			continue
		}
		if current != "" {
			body = append(body, line)
		}
	}
	flush()
	return sections
}

func canonicalPremiseHeading(line string) (string, bool) {
	if !strings.HasPrefix(line, "#") {
		return "", false
	}
	title := strings.TrimSpace(strings.TrimLeft(line, "#"))
	if title == "" {
		return "", false
	}
	canonical, ok := premiseHeadingAliases[title]
	return canonical, ok
}

func premiseStructure(premise string, tier domain.PlanningTier) map[string]any {
	sections := parsePremiseSections(premise)
	required := requiredPremiseHeadings(tier)
	found := make([]string, 0, len(required))
	var missing []string
	for _, heading := range required {
		if _, ok := sections[heading]; ok {
			found = append(found, heading)
			continue
		}
		missing = append(missing, heading)
	}

	structure := map[string]any{
		"template_ready": len(missing) == 0,
		"found": found,
		"missing": missing,
	}
	if len(sections) > 0 {
		structure["section_count"] = len(sections)
	}
	return structure
}

func requiredPremiseHeadings(tier domain.PlanningTier) []string {
	common := []string{
		"题材和基调",
		"题材定位",
		"lõixung đột",
		"主角mục tiêu",
		"终局方向",
		"写作禁区",
		"khác biệt化卖点",
		"khác biệt化móc nối",
		"lõi兑现cam kết",
	}

	switch tier {
	case domain.PlanningTierLong:
		return append(common,
			"nên事引擎",
			"quan hệ/trưởng thành主线",
			"nâng cấpđường dẫn",
			"trongđoạnbước ngoặt",
			"终局命题",
		)
	case domain.PlanningTierMid:
		return append(common,
			"nên事引擎",
			"trongđoạnbước ngoặt",
		)
	case domain.PlanningTierShort:
		return append(common,
			"短篇thích ứng性",
		)
	default:
		return common
	}
}
