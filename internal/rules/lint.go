package rules

import (
	"regexp"
	"strings"
)

// Lint 内置产品底线kiểm tra:quétnội dung chínhtrong机制残留，với用户quy tắckhông có关，commit 时始终thực thi.
// với Check 同khế ước — — 仅返事实(铁律一)，không阻断quy trình，由评审/用户裁定.
//
// hiện tại三类(toàn bộ来自thật长跑产物实证khuyết tật):
// - markdown_residue:nội dung chính残留 ** 加粗,首行之外 # 标题行(xuất txt 会裸露ký hiệu)
// - non_cjk_fragments:liên tục拉丁字母片đoạn(modelngôn ngữ混杂，如trong文nội dung chính裸混 "pattern")
func Lint(text string) []Violation {
	var vs []Violation
	vs = appendMarkdownResidue(vs, text)
	vs = appendNonCJKFragments(vs, text)
	return vs
}

func appendMarkdownResidue(vs []Violation, text string) []Violation {
	if n := strings.Count(text, "**"); n > 0 {
		vs = append(vs, Violation{
			Rule: "markdown_residue",
			Target: "**",
			Actual: n,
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
		// 第一个非空行 # 标题是章tệphợp phápđịnh dạng(không按số dòng写死，容忍trước导空行)
		first := !seenContent
		seenContent = true
		if !first && strings.HasPrefix(t, "#") {
			headings++
		}
	}
	if headings > 0 {
		vs = append(vs, Violation{
			Rule: "markdown_residue",
			Target: "#",
			Actual: headings,
			Severity: SeverityWarning,
		})
	}
	return vs
}

var latinFragmentRe = regexp.MustCompile(`[A-Za-z]{2,}`)

// appendNonCJKFragments báo cáo拉丁字母片đoạn总次数vớiloại trùng lặp示例.
// 现代题材hợp pháp英文(品牌名/缩写)也会命trong — — warning 级事实，由评审按题材裁定.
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
		Rule: "non_cjk_fragments",
		Target: strings.Join(examples, ","),
		Actual: len(matches),
		Severity: SeverityWarning,
	})
}
