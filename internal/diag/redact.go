package diag

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/store"
)

// SkelEvent 是一条会话消息giảm nhạysau行为骨架:保留cấu trúctín hiệu(nhân vật / công cụ / lỗi /
// lặp lại指纹)，所有tự dovăn bản(nội dung chính,prompt,思考)一律打码.这是比
// store.compactMessage 更严一层投影 — — sau者按体积压(>4KB)，这里không看体积，
// 任何văn bản都không出包.
type SkelEvent struct {
	Agent string // 来源会话:coordinator / writer-ch07 …
	Role string // assistant / tool / user
	Tools []SkelTool // 该消息内công cụ调用
	ErrClass string // role=tool 且 is_error:lỗi首行(khunglỗi串，không含nội dung chính)
	TextSha string // 打码nội dung chính短哈希;同 sha = 反复tạo同一đoạn(vòng lặptín hiệu)
	Redacted int // 本条打码văn bản/思考块数(用于giảm nhạy自检)
}

// SkelTool 是一次công cụ调用giảm nhạy投影.
type SkelTool struct {
	Name string // công cụ名(cấu trúctín hiệu，không含nội dung chính)
	Args map[string]string // key → 标量原值 / 短chuỗi ký tự带引号 / "<redacted len sha>"
	Invalid bool // ArgsInvalid:model发来tham sốkhông có法phân tích(#34 tín hiệu)
	ParseErr string // ArgsParseError:phân tíchthất bạinguyên nhân
}

// redactMessage 把一条 agentcore.Message 投影成行为骨架.
func redactMessage(agent string, m agentcore.Message) SkelEvent {
	ev := SkelEvent{Agent: agent, Role: string(m.Role)}
	isErr, _ := m.Metadata["is_error"].(bool)

	var text strings.Builder
	for _, b := range m.Content {
		switch b.Type {
		case agentcore.ContentText:
			// tool lỗikết quả保留首行:这是我们自己lỗi串(如 InputValidationError)，
			// không含nội dung chính，且是定位vòng lặpth then chốt.còn lạivăn bản一律进打码池.
			if m.Role == agentcore.RoleTool && isErr && ev.ErrClass == "" {
				ev.ErrClass = firstLine(b.Text, 160)
				continue
			}
			if strings.TrimSpace(b.Text) != "" {
				text.WriteString(b.Text)
				ev.Redacted++
			}
		case agentcore.ContentThinking:
			if strings.TrimSpace(b.Thinking) != "" {
				text.WriteString(b.Thinking)
				ev.Redacted++
			}
		case agentcore.ContentToolCall:
			if b.ToolCall != nil {
				ev.Tools = append(ev.Tools, redactToolCall(b.ToolCall))
			}
		}
	}
	if t := text.String(); t != "" {
		ev.TextSha = shortHash(t)
	}
	return ev
}

// redactToolCall 投影一次công cụ调用:công cụ名 + tham số(值giảm nhạy)+ phân tíchbất thườngđánh dấu.
func redactToolCall(tc *agentcore.ToolCall) SkelTool {
	return SkelTool{
		Name: tc.Name,
		Args: redactArgs(tc.Args),
		Invalid: tc.ArgsInvalid,
		ParseErr: tc.ArgsParseError,
	}
}

// redactArgs 把công cụtham sốđối tượng投影成 key → giảm nhạy值.非đối tượngtham sốtrả về nil
// (ArgsInvalid/ParseErr đã在 SkelTool 另行ghi chép).
func redactArgs(raw json.RawMessage) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = projectValue(v)
	}
	return out
}

// projectValue 按 JSON kiểu投影单个tham số值:
// - 标量(数字 / bool / null):原值即cấu trúctín hiệu，保留(chapter: 7)
// - 短nhận dạng符型chuỗi ký tự:带引号保留，暴露kiểu(chapter: "7" ← #34 chuỗi ký tự化数字tín hiệu)
// - 含trong文 / 空格 / 长văn bảnchuỗi ký tự,đối tượng,mảng:打码为 <redacted …>(nội dung chính零出包)
// - đã是 [session_compact: …] 占位:an toàn且有信息，原样保留
func projectValue(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	if s == "" {
		return ""
	}
	switch s[0] {
	case '"':
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return redactPlaceholder(s)
		}
		if strings.HasPrefix(str, store.CompactTag) {
			return str
		}
		// 只保留"像nhận dạng符/数字/枚举"短值(chapter:"7",type:"premise",agent:"writer");
		// 任何含trong文,空格或其他ký hiệuchuỗi ký tự都视为nội dung chính，一律打码.
		if utf8.RuneCountInString(str) <= 32 && isStructuralToken(str) {
			return strconv.Quote(str)
		}
		return redactPlaceholder(str)
	case '{':
		return fmt.Sprintf("<redacted object len=%d>", len(raw))
	case '[':
		return fmt.Sprintf("<redacted array len=%d>", len(raw))
	default:
		return s
	}
}

// isStructuralToken 判断chuỗi ký tự是否"像nhận dạng符" — — 纯 ASCII 字母 / 数字 / `_-.:/`，
// không có空格,không cótrong文.用来区分cấu trúctín hiệu(保留)vớinội dung chính片đoạn(打码).
func isStructuralToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '_' || r == '-' || r == '.' || r == ':' || r == '/':
		default:
			return false
		}
	}
	return true
}

func redactPlaceholder(s string) string {
	return fmt.Sprintf("<redacted len=%d sha=%s>", utf8.RuneCountInString(s), shortHash(s))
}

// shortHash 取văn bản短哈希;只用于"是否同一đoạnvăn bản反复出现"判断，非mã hóa用途.
func shortHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

// firstLine 取首行并按 rune 截断，供lỗi串tóm tắt.
func firstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n\r"); i >= 0 {
		s = s[:i]
	}
	if utf8.RuneCountInString(s) > max {
		r := []rune(s)
		s = string(r[:max]) + "…"
	}
	return s
}
