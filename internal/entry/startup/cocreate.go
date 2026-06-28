package startup

import (
	"fmt"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/host"
)

// CoCreateSession mang trạng thái chế độ cộng sáng không phải UI.
type CoCreateSession struct {
	history        []host.CoCreateMessage
	draftPrompt    string
	ready          bool
	streamReply    string
	streamThinking string
	suggestions    []string
}

func NewCoCreateSession(initial string) *CoCreateSession {
	return &CoCreateSession{
		history: []host.CoCreateMessage{
			{Role: "user", Content: strings.TrimSpace(initial)},
		},
	}
}

func (s *CoCreateSession) History() []host.CoCreateMessage {
	if s == nil {
		return nil
	}
	return append([]host.CoCreateMessage(nil), s.history...)
}

func (s *CoCreateSession) ApplyReply(reply host.CoCreateReply) {
	if s == nil {
		return
	}
	s.streamReply = ""
	s.streamThinking = ""
	// Trong history của assistant lưu cả ba đoạn Raw (gồm [DRAFT]), vòng tiếp mô hình mới thấy
	// bản nháp vòng trước, trên đó tích lũy cập nhật; chỉ lưu Message sẽ khiến [DRAFT] hoàn toàn
	// không vào ngữ cảnh, mô hình mỗi vòng chỉ có thể dựa vào hội thoại suy lại, chi tiết giai đoạn đầu dễ mất. Đường thoái dưới Raw == Message, tương đương.
	text := strings.TrimSpace(reply.Raw)
	if text == "" {
		text = strings.TrimSpace(reply.Message)
	}
	if text != "" {
		s.history = append(s.history, host.CoCreateMessage{Role: "assistant", Content: text})
	}
	// Chỉ khi Prompt không rỗng mới ghi đè draft: đường thoái phân tích trả về Prompt="", lúc đó
	// phải giữ draft của vòng trước, nếu không "chỉ thị sáng tác hiện tại" người dùng đã tích lũy sẽ bị xoá bởi reply bị cắt cụt.
	if prompt := strings.TrimSpace(reply.Prompt); prompt != "" {
		s.draftPrompt = prompt
	}
	s.ready = reply.Ready
	// suggestions ghi đè trực tiếp (kể cả ghi rỗng): hướng dẫn của mỗi vòng chỉ có ý nghĩa tại thời điểm đó.
	s.suggestions = append(s.suggestions[:0], reply.Suggestions...)
}

func (s *CoCreateSession) AppendUser(text string) {
	if s == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	// Người dùng đã quyết định câu tiếp theo muốn nói gì, suggestions lập tức vô hiệu, tránh AI chưa phản hồi
	// mà gợi ý cũ treo trên hộp nhập gây hiểu nhầm.
	s.suggestions = nil
	s.history = append(s.history, host.CoCreateMessage{Role: "user", Content: text})
}

// ApplyDelta tiếp nhận tích lũy luồng; kind="thinking" ghi vào luồng suy luận, "reply" ghi vào xem trước phản hồi.
// Hai luồng tích lũy riêng, UI có thể phân khối hiển thị màu sắc, để người dùng trong giai đoạn thinking cũng thấy LLM đang làm việc.
func (s *CoCreateSession) ApplyDelta(kind, text string) {
	if s == nil {
		return
	}
	text = strings.TrimSpace(text)
	switch kind {
	case host.CoCreateProgressThinking:
		s.streamThinking = text
	case host.CoCreateProgressReply:
		s.streamReply = text
	}
}

func (s *CoCreateSession) StreamReply() string {
	if s == nil {
		return ""
	}
	return s.streamReply
}

func (s *CoCreateSession) StreamThinking() string {
	if s == nil {
		return ""
	}
	return s.streamThinking
}

func (s *CoCreateSession) DraftPrompt() string {
	if s == nil {
		return ""
	}
	return s.draftPrompt
}

func (s *CoCreateSession) Suggestions() []string {
	if s == nil {
		return nil
	}
	return s.suggestions
}

func (s *CoCreateSession) Ready() bool {
	if s == nil {
		return false
	}
	return s.ready
}

func (s *CoCreateSession) CanStart() bool {
	return strings.TrimSpace(s.DraftPrompt()) != ""
}

func (s *CoCreateSession) InitialInput() string {
	if s == nil || len(s.history) == 0 {
		return ""
	}
	return strings.TrimSpace(s.history[0].Content)
}

func (s *CoCreateSession) BuildPlan() (Plan, error) {
	if s == nil || !s.CanStart() {
		return Plan{}, fmt.Errorf("cocreate draft prompt is required")
	}
	return Plan{
		Mode:        ModeCoCreate,
		DisplayName: "Quy hoạch cộng sáng",
		StartPrompt: host.BuildStartPrompt(s.DraftPrompt()),
	}, nil
}
