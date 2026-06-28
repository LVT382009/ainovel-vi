package diag

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// SkelEvent là bộ xương hành vi sau khi một tin nhắn hội thoại đã được ẩn danh: giữ tín hiệu cấu trúc
// (vai / công cụ / lỗi / dấu vân trùng lặp), mọi văn bản tự do (chính văn, prompt, suy nghĩ) đều ẩn danh.
// Đây là một lớp chiếu khắt hơn store.compactMessage——cái nén theo thể tích (>4KB), ở đây
// không nhìn thể tích, bất kỳ văn bản nào cũng không lọt ra ngoài gói.
type SkelEvent struct {
	Agent    string     // Nguồn hội thoại: coordinator / writer-ch07 …
	Role     string     // assistant / tool / user
	Tools    []SkelTool // Lời gọi công cụ trong tin nhắn này
	ErrClass string     // role=tool và is_error: dòng đầu lỗi (chuỗi lỗi framework, không chứa chính văn)
	TextSha  string     // Băm ngắn của chính văn đã ẩn danh; cùng sha = lặp lại cùng đoạn (tín hiệu vòng lặp)
	Redacted int        // Số khối văn bản/suy nghĩ đã ẩn danh trong mục này (dùng để tự kiểm tra ẩn danh)
}

// SkelTool là chiếu ẩn danh của một lời gọi công cụ.
type SkelTool struct {
	Name     string            // Tên công cụ (tín hiệu cấu trúc, không chứa chính văn)
	Args     map[string]string // key → giá trị vô hướng gốc / chuỗi ngắn kèm ngoặc kép / "<redacted len sha>"
	Invalid  bool              // ArgsInvalid: tham số do mô hình gửi không thể phân tích (tín hiệu #34)
	ParseErr string            // ArgsParseError: nguyên nhân phân tích thất bại
}

// redactMessage chiếu một agentcore.Message thành bộ xương hành vi.
func redactMessage(agent string, m agentcore.Message) SkelEvent {
	ev := SkelEvent{Agent: agent, Role: string(m.Role)}
	isErr, _ := m.Metadata["is_error"].(bool)

	var text strings.Builder
	for _, b := range m.Content {
		switch b.Type {
		case agentcore.ContentText:
			// Kết quả lỗi tool giữ lại dòng đầu: đây là chuỗi lỗi của chúng ta (như InputValidationError),
			// không chứa chính văn, và là chìa khóa định vị vòng lặp. Phần văn còn lại đều vào hồ ẩn danh.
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

// redactToolCall chiếu một lời gọi công cụ: tên công cụ + tham số (giá trị ẩn danh) + đánh dấu ngoại lệ phân tích.
func redactToolCall(tc *agentcore.ToolCall) SkelTool {
	return SkelTool{
		Name:     tc.Name,
		Args:     redactArgs(tc.Args),
		Invalid:  tc.ArgsInvalid,
		ParseErr: tc.ArgsParseError,
	}
}

// redactArgs chiếu đối tượng tham số công cụ thành key → giá trị đã ẩn danh. Tham số không phải đối tượng trả về nil
// (ArgsInvalid/ParseErr đã ghi riêng ở SkelTool).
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

// projectValue theo loại JSON chiếu giá trị tham số đơn lẻ:
//   - Vô hướng (số / bool / null): giá trị gốc là tín hiệu cấu trúc, giữ (chapter: 7)
//   - Chuỗi nhận dạng ngắn: giữ kèm ngoặc kép, tiết lộ loại (chapter: "7" ← tín hiệu số chuyển chuỗi #34)
//   - Chuỗi có chữ Hán / khoảng trắng / văn bản dài, đối tượng, mảng: ẩn danh thành <redacted …> (chính văn không lọt)
//   - Đã là giữ chỗ [session_compact: …]: an toàn và có thông tin, giữ nguyên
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
		// Chỉ giữ giá trị ngắn "nhận dạng/số/liệt kê" (chapter:"7", type:"premise", agent:"writer");
		// bất kỳ chuỗi có chữ Hán, khoảng trắng hoặc ký hiệu khác đều được xem là chính văn, ẩn danh hết.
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

// isStructuralToken xác định chuỗi có "giống nhận dạng" hay không——chỉ ASCII chữ / số / `_-.:/`,
// không khoảng trắng, không chữ Hán. Dùng để phân biệt tín hiệu cấu trúc (giữ) với đoạn chính văn (ẩn danh).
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

// shortHash lấy băm ngắn của văn bản; chỉ dùng để "đoán xem có phải cùng đoạn văn bản lặp lại không", không dùng cho mục đích mã hóa.
func shortHash(s string) string {
	h := fnv.New32a()
	_, _ = h.Write([]byte(s))
	return fmt.Sprintf("%08x", h.Sum32())
}

// firstLine lấy dòng đầu và cắt theo rune, dùng để tóm tắt chuỗi lỗi.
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
