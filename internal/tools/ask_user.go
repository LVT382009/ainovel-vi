package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/voocel/agentcore/schema"
)

// AskUserResponse Kết quả trả lời người dùng.
type AskUserResponse struct {
	Answers map[string]string // question text → đáp án người dùng chọn
	Notes   map[string]string // question text → nhập tùy chỉnh (khi chọn "khác")
}

// AskUserHandler Chờblocking chờ người dùng trả lời, do CLI hoặc TUI tiêm triển khai cụ thể.
type AskUserHandler func(ctx context.Context, questions []Question) (*AskUserResponse, error)

// Question Câu hỏi đơn lẻ.
type Question struct {
	Question    string   `json:"question"`
	Header      string   `json:"header"`
	Options     []Option `json:"options"`
	MultiSelect bool     `json:"multiSelect"`
}

// Option Tùy chọn.
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// AskUserTool Công cụ cho LLM đặt câu hỏi có cấu trúc tới người dùng.
type AskUserTool struct {
	mu      sync.RWMutex
	handler AskUserHandler
}

func NewAskUserTool() *AskUserTool {
	return &AskUserTool{}
}

// SetHandler Tiêm callback UI, CLI và TUI triển khai riêng.
func (t *AskUserTool) SetHandler(h AskUserHandler) {
	t.mu.Lock()
	t.handler = h
	t.mu.Unlock()
}

func (t *AskUserTool) Name() string { return "ask_user" }
func (t *AskUserTool) Label() string { return "Hỏi người dùng" }

// Công cụ tương tác: chờblocking chờ người dùng trả lời, rõ ràng không thể lên lịch đồng thời.
func (t *AskUserTool) ReadOnly(_ json.RawMessage) bool   { return false }
func (t *AskUserTool) ConcurrencySafe(_ json.RawMessage) bool { return false }
func (t *AskUserTool) Description() string {
	return "Khi thông tin yêu cầu không đủ và thiếu thông tin sẽ ảnh hưởng rõ ràng đến hướng lên đại cương, đặt 1-4 câu hỏi có cấu trúc cho người dùng. Mỗi câu hỏi phải bao gồm header, question 2-4 tùy chọn; người dùng có thể chọn mục đặt trước hoặc tự do bổ sung. Kết quả trả về là tóm tắt tiếng Việt có thể đọc trực tiếp, định dạng như: Người dùng trả lời: [quy mô] dài; [trọng tâm] cốt truyện thăng cấp (bổ sung: không hậu cung). Chỉ sử dụng khi không thể xác định ổn định quy mô, trọng tâm cốt truyện, ràng buộc quan trọng hoặc sở thích rõ ràng; không đưa tất cả câu hỏi có thể tự suy luận hợp lý cho người dùng."
}

func (t *AskUserTool) Schema() map[string]any {
	option := schema.Object(
		schema.Property("label", schema.String("Văn bản hiển thị tùy chọn (1-5 từ)")).Required(),
		schema.Property("description", schema.String("Giải thích ý nghĩa tùy chọn")).Required(),
	)
	question := schema.Object(
		schema.Property("question", schema.String("Văn bản câu hỏi đầy đủ")).Required(),
		schema.Property("header", schema.String("Nhãn ngắn (tối đa 12 ký tự)")).Required(),
		schema.Property("options", schema.Array("2-4 tùy chọn", option)).Required(),
		schema.Property("multiSelect", schema.Bool("Cho phép chọn nhiều")),
	)
	return schema.Object(
		schema.Property("questions", schema.Array("1-4 câu hỏi", question)).Required(),
	)
}

type askUserArgs struct {
	Questions []Question `json:"questions"`
}

func (t *AskUserTool) Execute(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a askUserArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}
	if err := validateQuestions(a.Questions); err != nil {
		return json.Marshal(fmt.Sprintf("Xác thực tham số thất bại: %s", err))
	}

	t.mu.RLock()
	h := t.handler
	t.mu.RUnlock()

	if h == nil {
		return json.Marshal("Môi trường hiện tại không hỗ trợ hỏi tương tác, vui lòng tự quyết định dựa trên đánh giá và tiếp tục.")
	}

	resp, err := h(ctx, a.Questions)
	if err != nil {
		return json.Marshal(fmt.Sprintf("Tương tác người dùng thất bại: %s. Vui lòng tự quyết định dựa trên đánh giá và tiếp tục.", err))
	}

	return json.Marshal(formatAnswers(a.Questions, resp))
}

func validateQuestions(questions []Question) error {
	if len(questions) == 0 {
		return fmt.Errorf("Cần ít nhất một câu hỏi")
	}
	if len(questions) > 4 {
		return fmt.Errorf("Tối đa 4 câu hỏi, hiện có %d", len(questions))
	}
	for i, q := range questions {
		if q.Question == "" {
			return fmt.Errorf("Câu hỏi %d: văn bản câu hỏi không được để trống", i+1)
		}
		if q.Header == "" {
			return fmt.Errorf("Câu hỏi %d: header không được để trống", i+1)
		}
		if utf8.RuneCountInString(q.Header) > 12 {
			return fmt.Errorf("Câu hỏi %d: header %q vượt quá 12 ký tự", i+1, q.Header)
		}
		if len(q.Options) < 2 || len(q.Options) > 4 {
			return fmt.Errorf("Câu hỏi %d: cần 2-4 tùy chọn, hiện có %d", i+1, len(q.Options))
		}
		for j, opt := range q.Options {
			if opt.Label == "" {
				return fmt.Errorf("Câu hỏi %d tùy chọn %d: label không được để trống", i+1, j+1)
			}
			if opt.Description == "" {
				return fmt.Errorf("Câu hỏi %d tùy chọn %d: description không được để trống", i+1, j+1)
			}
		}
	}
	return nil
}

func formatAnswers(questions []Question, resp *AskUserResponse) string {
	if resp == nil || len(resp.Answers) == 0 {
		return "Người dùng chưa cung cấp trả lời, vui lòng tự quyết định dựa trên đánh giá và tiếp tục."
	}
	var parts []string
	for _, q := range questions {
		answer, ok := resp.Answers[q.Question]
		if !ok {
			continue
		}
		entry := fmt.Sprintf("[%s] %s", q.Header, answer)
		if note, hasNote := resp.Notes[q.Question]; hasNote {
			entry += "（bổ sung：" + note + "）"
		}
		parts = append(parts, entry)
	}
	return fmt.Sprintf("Người dùng trả lời：%s", strings.Join(parts, "；"))
}
