package rules

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Merge gộp nhiều nguồn do loader trả về thành Bundle cuối cùng.
//
// Quy tắc hợp nhất：
//   - Trường cấu trúc thường: ưu tiên gần (cái sau phủ cái trước), nhiều nguồn khai báo cùng trường mà giá trị không nhất trí thì ghi field_conflict
//   - fatigue_words: hợp nhất theo từ; cùng từ nhiều nguồn khai báo mà ngưỡng không nhất trí thì ưu tiên gần và ghi field_conflict
//   - Markdown thân văn: ghép theo thứ tự nguồn, mỗi đoạn thêm tiêu đề nguồn, không phủ
//   - sources: tất cả đường dẫn file tải thành công
//   - conflicts: giai đoạn phân tích conflicts + giai đoạn hợp nhất field_conflict
//
// Tham số đầu vào layers đã được sắp xếp tăng dần theo SourceKind (đầu ra của loader.Load).
func Merge(layers []Parsed) Bundle {
	bundle := Bundle{
		Structured:  Structured{},
		Preferences: "",
		Sources:     make([]string, 0, len(layers)),
		Conflicts:   nil,
	}

	// Giai đoạn A: thu thập mọi khai báo nguồn của từng trường, để xác định xung đột sau này
	declarations := map[string][]Parsed{}
	declare := func(field string, p Parsed) {
		declarations[field] = append(declarations[field], p)
	}
	for _, p := range layers {
		if p.Structured.Genre != "" {
			declare("genre", p)
		}
		if p.Structured.ChapterWords != nil {
			declare("chapter_words", p)
		}
		if len(p.Structured.ForbiddenChars) > 0 {
			declare("forbidden_chars", p)
		}
		if len(p.Structured.ForbiddenPhrases) > 0 {
			declare("forbidden_phrases", p)
		}
		if len(p.Structured.FatigueWords) > 0 {
			declare("fatigue_words", p)
		}
	}

	// Giai đoạn B: hợp nhất trường cấu trúc, được trường cấu trúc cuối cùng.
	// Trường vô hướng/list giữ ưu tiên gần; fatigue_words là map, ghép theo từ, để người dùng chỉ thêm ít từ mệt mỏi.
	for _, p := range layers {
		if p.Structured.Genre != "" {
			bundle.Structured.Genre = p.Structured.Genre
		}
		if p.Structured.ChapterWords != nil {
			bundle.Structured.ChapterWords = p.Structured.ChapterWords
		}
		if len(p.Structured.ForbiddenChars) > 0 {
			bundle.Structured.ForbiddenChars = p.Structured.ForbiddenChars
		}
		if len(p.Structured.ForbiddenPhrases) > 0 {
			bundle.Structured.ForbiddenPhrases = p.Structured.ForbiddenPhrases
		}
		if len(p.Structured.FatigueWords) > 0 {
			bundle.Structured.FatigueWords = mergeFatigueWords(bundle.Structured.FatigueWords, p.Structured.FatigueWords)
		}
	}

	// Giai đoạn C: xây dựng field_conflict (nhiều nguồn + giá trị không nhất trí mới là xung đột)
	for field, sources := range declarations {
		if len(sources) < 2 {
			continue
		}
		if field == "fatigue_words" {
			bundle.Conflicts = append(bundle.Conflicts, fatigueWordConflicts(sources)...)
			continue
		}
		if allEqual(field, sources) {
			continue
		}
		bundle.Conflicts = append(bundle.Conflicts, Conflict{
			Source: sources[len(sources)-1].Source,
			Kind:   ConflictFieldConflict,
			Field:  field,
			Detail: describeFieldConflict(field, sources),
		})
	}

	// Giai đoạn D: hợp nhất thân văn Markdown ưu tiên
	var sb strings.Builder
	for _, p := range layers {
		if strings.TrimSpace(p.Preference) == "" {
			continue
		}
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		fmt.Fprintf(&sb, "## [%s] %s\n\n", p.Kind, p.Source)
		sb.WriteString(p.Preference)
	}
	bundle.Preferences = sb.String()

	// Giai đoạn E: tổng hợp sources và giai đoạn phân tích conflicts
	for _, p := range layers {
		bundle.Sources = append(bundle.Sources, p.Source)
		bundle.Conflicts = append(bundle.Conflicts, p.Conflicts...)
	}

	return bundle
}

func mergeFatigueWords(dst, src map[string]int) map[string]int {
	if len(src) == 0 {
		return dst
	}
	if dst == nil {
		dst = make(map[string]int, len(src))
	}
	for word, limit := range src {
		dst[word] = limit
	}
	return dst
}

func fatigueWordConflicts(sources []Parsed) []Conflict {
	type declaration struct {
		source string
		limit  int
	}
	byWord := make(map[string][]declaration)
	for _, p := range sources {
		for word, limit := range p.Structured.FatigueWords {
			if word == "" {
				continue
			}
			byWord[word] = append(byWord[word], declaration{source: p.Source, limit: limit})
		}
	}

	words := make([]string, 0, len(byWord))
	for word := range byWord {
		words = append(words, word)
	}
	sort.Strings(words)

	var conflicts []Conflict
	for _, word := range words {
		ds := byWord[word]
		if len(ds) < 2 {
			continue
		}
		first := ds[0].limit
		allSame := true
		for _, d := range ds[1:] {
			if d.limit != first {
				allSame = false
				break
			}
		}
		if allSame {
			continue
		}
		parts := make([]string, 0, len(ds))
		for _, d := range ds {
			parts = append(parts, fmt.Sprintf("%s=%d", d.source, d.limit))
		}
		winner := ds[len(ds)-1]
		conflicts = append(conflicts, Conflict{
			Source: winner.source,
			Kind:   ConflictFieldConflict,
			Field:  "fatigue_words." + word,
			Detail: fmt.Sprintf("trường fatigue_words[%q] khai báo ở nhiều nguồn mà ngưỡng không nhất trí: %s; ưu tiên gần có hiệu lực: %s",
				word, strings.Join(parts, " | "), winner.source),
		})
	}
	return conflicts
}

// allEqual xác định cùng trường ở nhiều nguồn có giá trị hoàn toàn nhất trí hay không; nhất trí thì không báo xung đột.
//
// Trường list về mặt ngữ nghĩa không quan tâm thứ tự, nhưng về mặt triển khai yaml deserialize đã giữ thứ tự khai báo,
// Hai cấu hình hoàn toàn giống nhau reflect.DeepEqual trả về true, đã đáp ứng điều kiện "giá trị nhất trí".
// Trường hợp đặc biệt thứ tự khác nhưng phần tử giống nhau xử lý theo "không nhất trí" là chấp nhận được (vẫn just info, không chặn).
func allEqual(field string, sources []Parsed) bool {
	if len(sources) < 2 {
		return true
	}
	first := extractField(field, sources[0].Structured)
	for _, p := range sources[1:] {
		if !reflect.DeepEqual(first, extractField(field, p.Structured)) {
			return false
		}
	}
	return true
}

func extractField(field string, s Structured) any {
	switch field {
	case "genre":
		return s.Genre
	case "chapter_words":
		if s.ChapterWords == nil {
			return nil
		}
		return *s.ChapterWords
	case "forbidden_chars":
		return s.ForbiddenChars
	case "forbidden_phrases":
		return s.ForbiddenPhrases
	case "fatigue_words":
		return s.FatigueWords
	default:
		return nil
	}
}

// describeFieldConflict mô tả xung đột theo cách con người có thể đọc: liệt kê tất cả nguồn + giá trị mỗi nguồn.
// Cuối ghi chú nguồn có hiệu lực cuối cùng (ưu tiên gần).
func describeFieldConflict(field string, sources []Parsed) string {
	var parts []string
	for _, p := range sources {
		parts = append(parts, fmt.Sprintf("%s=%s", p.Source, formatFieldValue(field, p.Structured)))
	}
	winner := sources[len(sources)-1]
	return fmt.Sprintf(
		"trường %s khai báo ở nhiều nguồn mà giá trị không nhất trí: %s; ưu tiên gần có hiệu lực: %s",
		field, strings.Join(parts, " | "), winner.Source,
	)
}

func formatFieldValue(field string, s Structured) string {
	switch field {
	case "genre":
		return s.Genre
	case "chapter_words":
		if s.ChapterWords == nil {
			return "<nil>"
		}
		return fmt.Sprintf("%d-%d", s.ChapterWords.Min, s.ChapterWords.Max)
	case "forbidden_chars":
		return fmt.Sprintf("%v", s.ForbiddenChars)
	case "forbidden_phrases":
		return fmt.Sprintf("%v", s.ForbiddenPhrases)
	case "fatigue_words":
		return fmt.Sprintf("%v", s.FatigueWords)
	default:
		return "<unknown>"
	}
}
