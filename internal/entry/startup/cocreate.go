package startup

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/host"
)

// CoCreateSession承载共创mô hình非UI trạng thái.
type CoCreateSession struct {
	history []host.CoCreateMessage
	draftPrompt string
	ready bool
	streamReply string
	streamThinking string
	suggestions []string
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
	// Trong history assistant lưu đầy đủ ba đoạn Raw (có [DRAFT]), vòng sau model mới thấy
	// chính mình vòng trước viết bản nháp, trên cơ bản đó tích lũy cập nhật; chỉ lưu Message sẽ làm [DRAFT] hoàn toàn
	// không vào ngữ cảnh, model mỗi vòng chỉ凭借 hội thoại tổng hợp lại, chi tiết giai đoạn đầu dễ mất. Đường dẫn hạ cấp
	// Raw == Message, tương đương.
	text := strings.TrimSpace(reply.Raw)
	if text == "" {
		text = strings.TrimSpace(reply.Message)
	}
	if text != "" {
		s.history = append(s.history, host.CoCreateMessage{Role: "assistant", Content: text})
	}
	// 仅当 Prompt 非空才覆盖 draft:parse hạ cấpđường dẫn会trả về Prompt=""，此时
	// phải保留上一轮 draft，否则用户đã积累"hiện tạisáng tác指令"会được截断回复xóa sạch.
	if prompt := strings.TrimSpace(reply.Prompt); prompt != "" {
		s.draftPrompt = prompt
	}
	s.ready = reply.Ready
	// suggestions trực tiếp覆盖(包括覆盖为空):每轮引导只对当下有ý nghĩa.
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
	// 用户đã经决定下一句要说什么，suggestions 立即作废，避免 AI 还没回复时
	// 旧đề nghị挂在nhập框上误导.
	s.suggestions = nil
	s.history = append(s.history, host.CoCreateMessage{Role: "user", Content: text})
}

// ApplyDelta nhận流式累积;kind="thinking" ghisuy luận流，"reply" ghi回复预览.
// 两路riêng累积，UI 可分块染色hiển，让用户在 thinking phễu也看到 LLM 在工作.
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
		Mode: ModeCoCreate,
		DisplayName: "共创规划",
		StartPrompt: host.BuildStartPrompt(s.DraftPrompt()),
	}, nil
}
