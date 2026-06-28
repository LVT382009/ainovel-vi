package tools

import (
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

var premiseHeadingAliases = map[string]string{
	"Định vị thể loại":       "Định vị thể loại",
	"Thể loại và giai điệu":  "Thể loại và giai điệu",
	"Xung đột cốt lõi":       "Xung đột cốt lõi",
	"Mục tiêu nhân vật chính": "Mục tiêu nhân vật chính",
	"Hướng kết thúc":         "Hướng kết thúc",
	"Vùng cấm viết":          "Vùng cấm viết",
	"Điểm bán khác biệt":     "Điểm bán khác biệt",
	"Lưỡi câu khác biệt":     "Lưỡi câu khác biệt",
	"Lời hứa thanh toán cốt lõi": "Lời hứa thanh toán cốt lõi",
	"Động cơ cốt truyện":     "Động cơ cốt truyện",
	"Chuỗi quan hệ/phát triển": "Chuỗi quan hệ/phát triển",
	"Lộ trình thăng tiến":    "Lộ trình thăng tiến",
	"Nút chuyển giữa kỳ":     "Nút chuyển giữa kỳ",
	"Đề mô khúc cuối":        "Đề mô khúc cuối",
	"Tính thích ứng truyện ngắn": "Tính thích ứng truyện ngắn",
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
		"found":          found,
		"missing":        missing,
	}
	if len(sections) > 0 {
		structure["section_count"] = len(sections)
	}
	return structure
}

func requiredPremiseHeadings(tier domain.PlanningTier) []string {
	common := []string{
		"Thể loại và giai điệu",
		"Định vị thể loại",
		"Xung đột cốt lõi",
		"Mục tiêu nhân vật chính",
		"Hướng kết thúc",
		"Vùng cấm viết",
		"Điểm bán khác biệt",
		"Lưỡi câu khác biệt",
		"Lời hứa thanh toán cốt lõi",
	}

	switch tier {
	case domain.PlanningTierLong:
		return append(common,
			"Động cơ cốt truyện",
			"Chuỗi quan hệ/phát triển",
			"Lộ trình thăng tiến",
			"Nút chuyển giữa kỳ",
			"Đề mô khúc cuối",
		)
	case domain.PlanningTierMid:
		return append(common,
			"Động cơ cốt truyện",
			"Nút chuyển giữa kỳ",
		)
	case domain.PlanningTierShort:
		return append(common,
			"Tính thích ứng truyện ngắn",
		)
	default:
		return common
	}
}
