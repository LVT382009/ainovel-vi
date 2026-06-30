package rules

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Check kiểm tra văn bản chương theo quy tắc cấu trúc hóa, trả về danh sách vi phạm.
//
// Thiết kế hợp đồng:
//   - Chỉ trả về sự thật, không ra lệnh (luật sắt 1)
//   - Không chặn bất kỳ luồng gọi nào
//   - severity ánh xạ cố định theo kiểu quy tắc (xem bảng ghi chú types.go)
//
// tham số:
//   - text: nội dung chương (bản cuối hoặc bản nháp đều được)
//   - wordCount: số chữ chương (rune). <0 thì checker tự tính, tránh bên gọi lặp lại quét O(n).
//   - s: hợp nhất sau cấu trúc hóa quy tắc; IsEmpty thì trực tiếp trả về nil.
func Check(text string, wordCount int, s Structured) []Violation {
	if s.IsEmpty() {
		return nil
	}
	if wordCount < 0 {
		wordCount = utf8.RuneCountInString(text)
	}

	var violations []Violation
	violations = appendForbiddenChars(violations, text, s.ForbiddenChars)
	violations = appendForbiddenPhrases(violations, text, s.ForbiddenPhrases)
	violations = appendFatigueWords(violations, text, s.FatigueWords)
	violations = appendChapterWords(violations, wordCount, s.ChapterWords)
	return violations
}

// forbidden_chars: xuất hiện >= 1 lần thì error.
// Cùng một quy tắc chỉ tạo một violation, actual là số lần xuất hiện.
func appendForbiddenChars(vs []Violation, text string, list []string) []Violation {
	for _, ch := range list {
		if ch == "" {
			continue
		}
		n := strings.Count(text, ch)
		if n == 0 {
			continue
		}
		vs = append(vs, Violation{
			Rule:     "forbidden_chars",
			Target:   ch,
			Actual:   n,
			Severity: SeverityError,
		})
	}
	return vs
}

// forbidden_phrases: xuất hiện >= 1 lần thì error; hành vi với forbidden_chars nhất quán, chỉ khác tên quy tắc.
func appendForbiddenPhrases(vs []Violation, text string, list []string) []Violation {
	for _, ph := range list {
		if ph == "" {
			continue
		}
		n := strings.Count(text, ph)
		if n == 0 {
			continue
		}
		vs = append(vs, Violation{
			Rule:     "forbidden_phrases",
			Target:   ph,
			Actual:   n,
			Severity: SeverityError,
		})
	}
	return vs
}

// fatigue_words: chương này xuất hiện vượt ngưỡng mới vi phạm, cấp warning.
// không cộng dồn xuyên chương - vấn đề xuyên chương giao chẩn đoán tiếp theo.
func appendFatigueWords(vs []Violation, text string, m map[string]int) []Violation {
	for word, limit := range m {
		if word == "" || limit <= 0 {
			continue
		}
		n := strings.Count(text, word)
		if n <= limit {
			continue
		}
		vs = append(vs, Violation{
			Rule:     "fatigue_words",
			Target:   word,
			Limit:    limit,
			Actual:   n,
			Severity: SeverityWarning,
		})
	}
	return vs
}

// chapter_words: độ lệch số chữ.
// lệch < 20%: warning; lệch >= 20%: error.
// công thức lệch: dưới min dùng (min-actual)/min; trên max dùng (actual-max)/max.
func appendChapterWords(vs []Violation, wordCount int, rng *WordRange) []Violation {
	if rng == nil {
		return vs
	}
	var deviation float64
	switch {
	case wordCount < rng.Min:
		if rng.Min == 0 {
			return vs
		}
		deviation = float64(rng.Min-wordCount) / float64(rng.Min)
	case wordCount > rng.Max:
		if rng.Max == 0 {
			return vs
		}
		deviation = float64(wordCount-rng.Max) / float64(rng.Max)
	default:
		return vs // trong phạm vi
	}

	severity := SeverityWarning
	if deviation >= ChapterWordsDeviationThreshold {
		severity = SeverityError
	}
	vs = append(vs, Violation{
		Rule:      "chapter_words",
		Limit:     fmt.Sprintf("%d-%d", rng.Min, rng.Max),
		Actual:    wordCount,
		Deviation: deviation,
		Severity:  severity,
	})
	return vs
}
