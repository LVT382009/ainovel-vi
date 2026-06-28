package rules

import (
	"regexp"
	"strings"
)

// Lint kiem tra dong toi san pham noi bo: quet co che con lai trong noi dung, khong lien quan quy tac nguoi dung, luon chay khi commit.
// Cung hop dong voi Check -- chi tra ve su kien (quy sat mot), khong chan luong, do ham thu/nguoi dung quyet dinh.
//
// Hien tai co ba loai (tat ca tu thuc te cua issuu dai):
//   - markdown_residue: Noi dung con lai ** in dam, dau # ngoai dong dau tien (xuat ra txt se de lo ky hieu)
//   - non_cjk_fragments: Doan chu latin lien tuc (ngon ngu model lon xon, vi du noi dung che la "pattern")
func Lint(text string) []Violation {
	var vs []Violation
	vs = appendMarkdownResidue(vs, text)
	vs = appendNonCJKFragments(vs, text)
	return vs
}

func appendMarkdownResidue(vs []Violation, text string) []Violation {
	if n := strings.Count(text, "**"); n > 0 {
		vs = append(vs, Violation{
			Rule:     "markdown_residue",
			Target:   "**",
			Actual:   n,
			Severity: SeverityWarning,
		})
	}
	headings := 0
	seenContent := false
	for line := range strings.SplitSeq(text, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		// Dong # cua dong dau tien khac rong la dinh dang hop le cua chuong (khong cung theo so dong, chiu dung dong trong dan)
		first := !seenContent
		seenContent = true
		if !first && strings.HasPrefix(t, "#") {
			headings++
		}
	}
	if headings > 0 {
		vs = append(vs, Violation{
			Rule:     "markdown_residue",
			Target:   "#",
			Actual:   headings,
			Severity: SeverityWarning,
		})
	}
	return vs
}

var latinFragmentRe = regexp.MustCompile(`[A-Za-z]{2,}`)

// appendNonCJKFragments bao caotongso lan va vi du loai bo trung cua doan latin.
// Tieng Anh hop le cua de tai hien dai (ten thuong hieu/viet tat) cung se trung -- su kien cap warning, do nguoi xem xet quyet dinh theo de tai.
func appendNonCJKFragments(vs []Violation, text string) []Violation {
	matches := latinFragmentRe.FindAllString(text, -1)
	if len(matches) == 0 {
		return vs
	}
	seen := make(map[string]struct{})
	var examples []string
	for _, m := range matches {
		if _, ok := seen[m]; ok {
			continue
		}
		seen[m] = struct{}{}
		if len(examples) < 3 {
			examples = append(examples, m)
		}
	}
	return append(vs, Violation{
		Rule:     "non_cjk_fragments",
		Target:   strings.Join(examples, ", "),
		Actual:   len(matches),
		Severity: SeverityWarning,
	})
}
