package startup

import "fmt"

// Tầng startup chịu trách nhiệm biên soạn khởi động "trước khi vào Engine".
// Quy ước phân tầng:
// 1. entry/tui, entry/headless là đầu vào host;
// 2. startup chịu trách nhiệm các chiến lược khởi động nhanh/cộng sáng/tiếp tục viết;
// 3. orchestrator.Engine chỉ chịu trách nhiệm thực hiện phiên chính thức, không chịu trách nhiệm chuẩn bị tiền chế độ.

// Mode biểu thị loại chiến lược khởi động trước khi vào Engine.
type Mode string

const (
	// ModeQuick trực tiếp dùng đầu vào của người dùng làm điểm xuất phát sáng tác.
	ModeQuick Mode = "quick"
	// ModeCoCreate trước làm nhiều vòng làm rõ, rồi sản xuất bản nháp sáng tác để vào Engine.
	ModeCoCreate Mode = "cocreate"
	// ModeContinueFromNovel dựa trên nội dung tiểu thuyết đã có trang bị ngữ cảnh rồi tiếp tục viết.
	ModeContinueFromNovel Mode = "continue_from_novel"
)

// Request mô tả đầu vào thô do tầng đầu vào gửi cho tầng chiến lược khởi động.
// Đầu vào host trước tiên thu thập đầu vào người dùng, rồi startup sắp xếp nó thành kế hoạch có thể vào Engine.
type Request struct {
	Mode        Mode
	UserPrompt  string
	NovelPath   string
	OutputDir   string
	Interactive bool
}

// Plan mô tả kết quả do tầng chiến lược khởi động sản xuất.
// Đầu vào host không nên tự ghép prompt khởi động chính thức, mà nên tiêu thụ Plan rồi điều khiển Engine.
type Plan struct {
	Mode        Mode
	DisplayName string
	StartPrompt string
	ResumeOnly  bool
}

// ErrNotImplemented đánh dấu chiến lược giữ chỗ chưa hoàn thiện.
var ErrNotImplemented = fmt.Errorf("startup mode not implemented")

// PrepareContinueFromNovel là điểm hạ cánh dự phòng thống nhất của "tiếp tục viết dựa trên tiểu thuyết đã có".
// TUI/headless tương lai nên trước tiên sắp xếp đầu vào vào Request, rồi từ đây sản xuất Plan có thể vào Engine.
func PrepareContinueFromNovel(req Request) (Plan, error) {
	return Plan{}, fmt.Errorf("%w: %s", ErrNotImplemented, ModeContinueFromNovel)
}
