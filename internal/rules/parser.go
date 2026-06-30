package rules

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// đã知 front matter trườngtập hợp，用于识别chưa知trường并ghi conflicts.
var knownFrontMatterFields = map[string]struct{}{
	"genre": {},
	"chapter_words": {},
	"forbidden_chars": {},
	"forbidden_phrases": {},
	"fatigue_words": {},
}

// Parse phân tích单份 rules.md 内容(front matter + Markdown).
//
// 容错chiến lược:
// - front matter tổng thểphân tíchthất bại:không阻断，nội dung chính仍作为sở thích，conflicts ghi chép parse_error
// - chưa知trường:丢弃，conflicts ghi chép unknown_field
// - trườngkiểulỗi:丢弃该trường，conflicts ghi chép type_error
// - trường值bất hợp pháp(如 chapter_words không có法phân tích为phạm vi):丢弃，conflicts ghi chép invalid_value
//
// source 是tệpđường dẫn，仅用于 conflicts.source;kind 决定ưu tiên.
func Parse(source string, kind SourceKind, content []byte) Parsed {
	parsed := Parsed{Source: source, Kind: kind}

	fmText, bodyText := splitFrontMatter(content)
	parsed.Preference = strings.TrimSpace(bodyText)

	if strings.TrimSpace(fmText) == "" {
		return parsed
	}

	// 先 unmarshal 到 map[string]any，再逐trường强kiểuphân tích.
	// 这样能区分"trườngkhông存在"和"trườngkiểulỗi"，并能识别chưa知trường.
	var raw map[string]any
	if err := yaml.Unmarshal([]byte(fmText), &raw); err != nil {
		parsed.Conflicts = append(parsed.Conflicts, Conflict{
			Source: source,
			Kind: ConflictParseError,
			Detail: fmt.Sprintf("front matter YAML phân tíchthất bại: %v", err),
		})
		return parsed
	}

	for key, val := range raw {
		if _, ok := knownFrontMatterFields[key]; !ok {
			parsed.Conflicts = append(parsed.Conflicts, Conflict{
				Source: source,
				Kind: ConflictUnknownField,
				Field: key,
				Detail: fmt.Sprintf("chưa知trường %q，Phase 1 khôngủng hộ;đãphớt lờ", key),
			})
			continue
		}
		applyField(&parsed, key, val)
	}

	return parsed
}

// splitFrontMatter 切分 `---` 包裹 front matter vớicòn lạinội dung chính.
//
// thỏa thuận:
// - tệp以 `---` 起始(cho phép BOM / 空行)才认为有 front matter
// - 第二个 `---` 之sau是nội dung chính
// - 没有 front matter:全文作为nội dung chính
// - 只有起始 `---` 没有dừng `---`:视为không có front matter(避免吞掉整篇nội dung chính)
func splitFrontMatter(content []byte) (fm, body string) {
	text := string(bytes.TrimPrefix(content, []byte{0xEF, 0xBB, 0xBF})) // 去 UTF-8 BOM
	lines := strings.Split(text, "\n")

	// 找第一个非空行;không是 `---` 则全是nội dung chính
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

	// 找第二个 `---`
	end := -1
	for i := start + 1; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		// 起始有 `---` 但没闭合:保守视为không có front matter
		return "", text
	}

	fm = strings.Join(lines[start+1:end], "\n")
	body = strings.Join(lines[end+1:], "\n")
	return fm, body
}

// applyField 把单条 raw trường塞进 Parsed.Structured，kiểukhôngkhớp时写 conflicts.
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
				Kind: ConflictInvalidValue,
				Field: key,
				Detail: fmt.Sprintf("chapter_words 期望khoảng \"min-max\"(如 3000-6000)或单个mục tiêu值(如 2500)，收到 %v", val),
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
			p.Conflicts = append(p.Conflicts, typeErr(p.Source, key, "map[string]int 或 []string", val))
			return
		}
		p.Structured.FatigueWords = m
	}
}

// parseChapterWords phân tíchchương字数phạm vi为 *WordRange，接受三种写法:
// - "min-max" khoảngchuỗi ký tự(如 "3000-6000")
// - {min, max} ánh xạ
// - 单个正整数 N(裸数字 2500 或chuỗi ký tự "2500") — — 按"mục tiêu N 字/章"理解，tự động
// mở为 N±20% khoảng.否则用户凭直觉写单值会được静默丢弃,回落内置mặc định(issue #41).
func parseChapterWords(val any) (*WordRange, bool) {
	switch v := val.(type) {
	case string:
		s := strings.TrimSpace(v)
		if !strings.Contains(s, "-") { // 单值写法，如 "2500"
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
	default: // 裸数字，YAML phân tích为 int / float64
		if n, ok := asInt(v); ok && n > 0 {
			return wordBandAround(n), true
		}
		return nil, false
	}
}

// wordBandAround 把"mục tiêu N 字/章"mở为 ±20% 舒适khoảng(如 2500 → 2000-3000)，
// 让单值写法tương đương于一个合理khoảng，而không是 N-N 硬墙(紧khoảng会逼出nén死vòng lặp).
func wordBandAround(n int) *WordRange {
	return &WordRange{Min: n * 4 / 5, Max: n * 6 / 5}
}

// parseFatigueWords 同时接受 map[string]int(带ngưỡng)với []string(mặc địnhngưỡng 1).
//
// 单 key kiểu错或ngưỡngbất hợp pháp都会写 conflict 进 p.Conflicts，绝không静默吞.
// trả về (map, true) 表示存在hợp pháp项;(nil, false) 表示tổng thểkiểu错或toàn bộ项bất hợp pháp.
func parseFatigueWords(p *Parsed, val any) (map[string]int, bool) {
	switch v := val.(type) {
	case map[string]any:
		out := make(map[string]int, len(v))
		for k, raw := range v {
			trimmed := strings.TrimSpace(k)
			if trimmed == "" {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind: ConflictInvalidValue,
					Field: "fatigue_words",
					Detail: "fatigue_words 出现空白 key，đãbỏ qua",
				})
				continue
			}
			n, ok := asInt(raw)
			if !ok {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind: ConflictTypeError,
					Field: "fatigue_words." + trimmed,
					Detail: fmt.Sprintf("fatigue_words[%q] 期望 int ngưỡng，收到 %T(%v);đã丢弃该 key", trimmed, raw, raw),
				})
				continue
			}
			if n <= 0 {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind: ConflictInvalidValue,
					Field: "fatigue_words." + trimmed,
					Detail: fmt.Sprintf("fatigue_words[%q] ngưỡngphải > 0，收到 %d;đã丢弃该 key", trimmed, n),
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
					Kind: ConflictTypeError,
					Field: fmt.Sprintf("fatigue_words[%d]", i),
					Detail: fmt.Sprintf("fatigue_words 列表phần tử期望 string，收到 %T(%v);đã丢弃该phần tử", raw, raw),
				})
				continue
			}
			s = strings.TrimSpace(s)
			if s == "" {
				p.Conflicts = append(p.Conflicts, Conflict{
					Source: p.Source,
					Kind: ConflictInvalidValue,
					Field: fmt.Sprintf("fatigue_words[%d]", i),
					Detail: "fatigue_words 列表phần tử为空白;đã丢弃",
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

// asString / asInt / asStringList 是 yaml.v3 反tuần tự hóasaukiểu归一化小công cụ.
//
// nghiêm ngặtchiến lược(Debug-First):只接受mục tiêukiểu，khôngtự độngbiến đổi其他kiểu.
// kiểulỗi由调用方ghi conflicts，không在công cụ内静默sửa.

// asString 仅接受 string 标量.
// 注意:YAML 里 `genre: 42`(không có引号)会được反tuần tự hóa成 int，按本hàm判定为kiểulỗi.
// 用户应写 `genre: "42"` rõkhai báo string.
func asString(v any) (string, bool) {
	if s, ok := v.(string); ok {
		return s, true
	}
	return "", false
}

// asInt 接受所有整型;float64 仅在恰好是整数时接受(YAML 数字mặc địnhphân tích为 float64).
// chuỗi ký tự数字không再tự động转 — — 避免với"trường错放成chuỗi ký tự"失误混淆.
func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		// 仅当 float 恰好是整数时接受(如 yaml phân tích `5` → float64(5.0))
		if x == float64(int(x)) {
			return int(x), true
		}
		return 0, false
	default:
		return 0, false
	}
}

// asStringList phần tửphải是 string;其他kiểu该phần tửbỏ qua并ghi conflicts.
// trả về (list, true) 表示存在hợp phápphần tử;(nil, false) 表示tổng thểkiểu错或toàn bộphần tửbất hợp pháp.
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
				Kind: ConflictTypeError,
				Field: fmt.Sprintf("%s[%d]", field, i),
				Detail: fmt.Sprintf("%s 列表phần tử期望 string，收到 %T(%v);đã丢弃该phần tử", field, raw, raw),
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
		Kind: ConflictTypeError,
		Field: field,
		Detail: fmt.Sprintf("trường %s kiểulỗi，期望 %s，收到 %T(%v);đã丢弃", field, expected, got, got),
	}
}
