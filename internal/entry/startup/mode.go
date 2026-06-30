package startup

import "fmt"

// startup 层承载“vào Engine 之trước”khởi độngđiều phối.
// 分层thỏa thuận:
// 1. entry/tui,entry/headless 是宿主入口;
// 2. startup 负责快速/共创/tiếp viết等khởi độngchiến lược;
// 3. orchestrator.Engine 只负责正式会话thực thi，không负责mô hìnhtiên quyết准备.

// Mode 表示vào Engine 之trướckhởi độngchiến lượckiểu.
type Mode string

const (
	// ModeQuick trực tiếp以用户nhập作为sáng tácđiểm đầu.
	ModeQuick Mode = "quick"
	// ModeCoCreate 先做多轮澄清，再sản phẩmsáng tácnhápvào Engine.
	ModeCoCreate Mode = "cocreate"
	// ModeContinueFromNovel 基于đã有tiểu thuyết内容装配ngữ cảnhtiếp theo写.
	ModeContinueFromNovel Mode = "continue_from_novel"
)

// Request mô tả入口层nộp给khởi độngchiến lược层gốcnhập.
// 宿主入口先thu thập用户nhập，再由 startup 把它整理为可vào Engine kế hoạch.
type Request struct {
	Mode Mode
	UserPrompt string
	NovelPath string
	OutputDir string
	Interactive bool
}

// Plan mô tảkhởi độngchiến lược层sản phẩmkết quả.
// 宿主入口không应自己nối正式khởi động prompt，而应消费 Plan 再驱动 Engine.
type Plan struct {
	Mode Mode
	DisplayName string
	StartPrompt string
	ResumeOnly bool
}

// ErrNotImplemented đánh dấu占位chiến lược尚chưa落地.
var ErrNotImplemented = fmt.Errorf("startup mode not implemented")

// PrepareContinueFromNovel 是“根据đã有tiểu thuyếttiếp viết”thống nhất预留落点.
// TUI/headless chưa来都应先把nhập整理到 Request，再từ这里sản phẩm可vào Engine Plan.
func PrepareContinueFromNovel(req Request) (Plan, error) {
	return Plan{}, fmt.Errorf("%w: %s", ErrNotImplemented, ModeContinueFromNovel)
}
