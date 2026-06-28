package rules

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Tập hợp các trường front matter đã biết, dùng để nhận diện trường chưa xác định và ghi vào conflicts.
var knownFrontMatterFields = map[string]struct{}{
	"genre":             {},
	"chapter_words":     {},
	"forbidden_chars":   {},
	"forbidden_phrases": {},
	"fatigue_words":     {},
}

// Parse phân tích nội dung một tệp rules.md (front matter + Markdown).
//
// Chiến lược dung sai:
//   - Phân tích toàn bộ front matter thất bại: không chặn, nội dung vẫn làm ưu tiên, conflicts ghi parse_error
//   - Trường chưa xác định: loại bỏ, conflicts ghi unknown_field
//   - Lỗi kiểu trường: loại bỏ trường đó, conflicts ghi type_error
//   - Giá trị trường không hợp lệ (ví dụ chapter_words không thể phân tích thành phạm vi): loại bỏ, conflicts ghi invalid_value
//
// source là đường dẫn tệp, chỉ dùng cho conflicts.source; kind quyết định ưu tiên.
func Parse(source string, kind SourceKind, content []byte) Parsed {
	parsed := Parsed{Source: source, Kind: kind}

	fmText, bodyText := splitFrontMatter(content)
	parsed.Preference = strings.TrimSpace(bodyText)

	if strings.TrimSpace(fmText) == "" {
		return parsed
	}

	// Trước tiên unmarshal vào map[string]any, rồi phân tích kiểu mạnh từng trường.
	// Như vậy có thể phân biệt "trường không tồn tại" và "lỗi kiểu trường", và nhận diện trường chưa xác định.
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(fmText), &raw); err != nil {
		parsed.Conflicts = append(parsed.Conflicts, Conflict{
			Source: source,
			Kind:   ConflictParseError,
			Detail: fmt.Sprintf("phân tích front matter YAML thất bại: %v", err),
		})
		return parsed
	}

	for key, val := range raw {
		if _, ok := knownFrontMatterFields[key]; !ok {
			parsed.Conflicts = append(parsed.Conflicts, Conflict{
				Source: source,
				Kind:   ConflictUnknownField,
				Field:  key,
				Detail: fmt.Sprintf("trường chưa xác định %q, Phase 1 không hỗ trợ; đã bỏ qua", key),
			})
			continue
		}
		applyField(&parsed, key, val)
	}

	return parsed
}

// splitFrontMatter cắt phần front matter bọc bởi `---` với nội dung còn lại.
//
// Quy ước:
//   - Tệp bắt đầu bằng `---` (chấp nhận BOM / dòng trống) mới coi là có front matter
//   - Sau `---` thứ hai là nội dung
//   - Không có front matter: toàn bộ văn bản là nội dung
//   - Chỉ có `---` bắt đầu mà không có `---` kết thúc: coi như không có front matter (tránh mất toàn bộ nội dung)
func splitFrontMatter(content []byte) (fm, body string) {
	text := string(bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})) // Loại bỏ UTF-8 BOM
	lines := strings.Split(text, "\n")

	// Tìm dòng không trống đầu tiên; không phải `---` thì toàn bộ là nội dung
	start := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if strings.TrimSpace(line) == "---" {
			start = i
		}
		break
	}
	if start < 0 {
		return "", text
	}

	// Tìm `---` thứ hai
	end := -1
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		// Có `---` bắt đầu nhưng không đóng: bảo thủ coi như không có front matter
		return "", text
	}

	fm = strings.Join(lines[start+1:end], "\n")
	body = strings.Join(lines[end+1:], "\n")
	return fm, body
}

// applyField đưa một trường raw vào Parsed.Structured, khi kiểu không khớp thì ghi vào conflicts.
func applyField(p *Parsed, key string, val any) {
	switch key {
	case "genre":
		s, ok := asString(val)
		if !ok {
			p.Conflicts = append(p.Conflicts, typeErr(p.Source, key, "string", val))
			return
		}
		p.Structured.Genre = strings.TrimSpace(s)

	case "chapter_words":
		rng, ok := parseChapterWords(val)
		if !ok {
			p.Conflicts = append(p.Conflicts, Conflict{
				Source: p.Source,
				Kind:   ConflictInvalidValue,
				Field:  key,
				Detail: fmt.Sprintf("chapter_words cần phạm vi \"min-max\" (như 3000-6000) hoặc giá trị mục tiêu đơn (như 2500), nhận được %v", val),
			})
			return
		}
		p.Structured.ChapterWords = rng

	case "forbidden_chars":
		list, ok := asStringList(p, key, val)
		if !ok {
			p.Conflicts = append(p.Conflicts, typeErr(p.Source, key, "[]string", val))
			return
		}
		p.Structured.ForbiddenChars = list

	case "forbidden_phrases":
		list, ok := asStringList(p, key, val)
		if !ok {
			p.Conflicts = append(p.Conflicts, typeErr(p.Source, key, "[]string", val))
			return
		}
		p.Structured.ForbiddenPhrases = list

	case "fatigue_words":
		m, ok := parseFatigueWords(p, val)
		if !ok {
			p.Conflicts = append(p.Conflicts, typeErr(p.Source, key, "map[string]int hoặc []string", val))
			return
		}
		p.Structured.FatigueWords = m
	}
}

// parseChapterWords phân tích phạm vi số từ chương thành *WordRange, chấp nhận ba cách viết:
//   - Chuỗi phạm vi "min-max" (như "3000-6000")
//   - Ánh xạ {min, max}
//   - Số nguyên dương đơn N (số trần 2500 hoặc chuỗi "2500") — hiểu là "mục tiêu N từ/chương", tự động
//     mở rộng thành phạm vi N±20%. Nếu không người dùng viết giá trị đơn theo trực giác sẽ bị loại bỏ âm thầm, trở về mặc định nội bộ (issue #41).
func parseChapterWords(val any) (*WordRange, bool) {
	switch v := val.(type) {
	case string:
		s := strings.TrimSpace(v)
		if !strings.Contains(s, "-") { // Cách viết giá trị đơn, như "2500"
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				return wordBandAround(n), true
			}
			return nil, false
		}
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return nil, false
		}
		minV, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		maxV, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil || minV < 0 || maxV < 0 || minV > maxV {
			return nil, false
		}
		return &WordRange{Min: minV, Max: maxV}, true
	case map[string]any:
		minV, ok1 := asInt(v["min"])
		maxV, ok2 := asInt(v["max"])
		if !ok1 || !ok2 || minV < 0 || maxV < 0 || minV > maxV {
			return nil, false
		}
		return &WordRange{Min: minV, Max: maxV}, true
	default: // Số trần, YAML phân tích thành int / float64
		if n, ok := asInt(v); ok && n > 0 {
			return wordBandAround(n), true
		}
		return nil, false
	}
}

// wordBandAround mở rộng "mục tiêu N từ/chương" thành phạm vi thoải mái ±20% (như 2500 → 2000-3000),
// để cách viết giá trị đơn tương đương một phạm vi hợp lý, chứ không phải bức tường cứng N-N (phạm vi chật sẽ ép ra vòng lặp nén vô hạn).
func wordBandAround(n int) *WordRange {
	return &WordRange{Min: n * 4 / 5, Max: n * 6 / 5}
}

// parseFatigueWords đồng thời chấp nhận map[string]int (có ngưỡng) và []string (ngưỡng mặc định 1).
//
// Lỗi kiểu key đơn hoặc ngưỡng không hợp lệ đều ghi conflict vào p.Conflicts, tuyệt đối không bỏ qua âm thầm.
// Trả về (map, true) nghĩa là có mục hợp lệ; (nil, false) nghĩa là toàn bộ sai kiểu hoặc tất cả mục không hợp lệ.
func parseFatigueWords(p *Parsed, val any) (map[string]int, bool) {
	switch v := val.(type) {
	case map[string]any:
		out := make(map[string]int, len(v))
		for k, raw := range v {
			trimmed := strings.TrimSpace(k)
			if trimmed == "" {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind:   ConflictInvalidValue,
					Field:  "fatigue_words",
					Detail: "fatigue_words có key trống, đã bỏ qua",
				})
				continue
			}
			n, ok := asInt(raw)
			if !ok {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind:   ConflictTypeError,
					Field:  "fatigue_words." + trimmed,
					Detail: fmt.Sprintf("fatigue_words[%q] cần ngưỡng int, nhận được %T (%v); đã loại bỏ key đó", trimmed, raw, raw),
				})
				continue
			}
			if n <= 0 {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind:   ConflictInvalidValue,
					Field:  "fatigue_words." + trimmed,
					Detail: fmt.Sprintf("fatigue_words[%q] ngưỡng phải > 0, nhận được %d; đã loại bỏ key đó", trimmed, n),
				})
				continue
			}
			out[trimmed] = n
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	case []any:
		out := make(map[string]int, len(v))
		for i, raw := range v {
			s, ok := raw.(string)
			if !ok {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind:   ConflictTypeError,
					Field:  fmt.Sprintf("fatigue_words[%d]", i),
					Detail: fmt.Sprintf("fatigue_words phần tử danh sách cần string, nhận được %T (%v); đã loại bỏ phần tử đó", raw, raw),
				})
				continue
			}
			s = strings.TrimSpace(s)
			if s == "" {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind:   ConflictInvalidValue,
					Field:  fmt.Sprintf("fatigue_words[%d]", i),
					Detail: "fatigue_words phần tử danh sách trống; đã loại bỏ",
				})
				continue
			}
			out[s] = 1
		}
		if len(out) == 0 {
			return nil, false
		}
		return out, true
	default:
		return nil, false
	}
}

// asString / asInt / asStringList là công cụ nhỏ chuẩn hóa kiểu sau khi yaml.v3 phản tuần tự hóa.
//
// Chiến lược nghiêm ngặt (Debug-First): chỉ chấp nhận kiểu mục tiêu, không tự động chuyển đổi kiểu khác.
// Lỗi kiểu do bên gọi ghi vào conflicts, không sửa âm thầm trong công cụ.

// asString chỉ chấp nhận vô hướng string.
// Lưu ý: Trong YAML `genre: 42` (không có ngoặc kép) sẽ được phản tuần tự hóa thành int, theo hàm này xác định là lỗi kiểu.
// Người dùng nên viết `genre: "42"` để khai báo string rõ ràng.
func asString(v any) (string, bool) {
	if s, ok := v.(string); ok {
		return s, true
	}
	return "", false
}

// asInt chấp nhận mọi kiểu số nguyên; float64 chỉ chấp nhận khi đúng là số nguyên (số YAML mặc định phân tích thành float64).
// Chuỗi số không còn tự động chuyển — tránh nhầm lẫn với lỗi "trường đặt sai thành chuỗi".
func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		// Chỉ chấp nhận khi float đúng là số nguyên (như yaml phân tích `5` → float64(5.0))
		if x == float64(int(x)) {
			return int(x), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// asStringList phần tử phải là string; kiểu khác phần tử đó bị bỏ qua và ghi vào conflicts.
// Trả về (list, true) nghĩa là có phần tử hợp lệ; (nil, false) nghĩa là toàn bộ sai kiểu hoặc tất cả phần tử không hợp lệ.
func asStringList(p *Parsed, field string, v any) ([]string, bool) {
	arr, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(arr))
	for i, raw := range arr {
		s, ok := raw.(string)
		if !ok {
			p.Conflicts = append(p.Conflicts, Conflict{
				Source: p.Source,
				Kind:   ConflictTypeError,
				Field:  fmt.Sprintf("%s[%d]", field, i),
				Detail: fmt.Sprintf("%s phần tử danh sách cần string, nhận được %T (%v); đã loại bỏ phần tử đó", field, raw, raw),
			})
			continue
		}
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

func typeErr(source, field, expected string, got any) Conflict {
	return Conflict{
		Source: source,
		Kind:   ConflictTypeError,
		Field:  field,
		Detail: fmt.Sprintf("trường %s lỗi kiểu, cần %s, nhận được %T (%v); đã loại bỏ", field, expected, got, got),
	}
}
