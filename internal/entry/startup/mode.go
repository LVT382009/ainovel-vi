package startup

import "fmt"

// startup 层承载“进入 Engine 之trước”khởi độngđiều phối.
// 分层约定:
// 1. entry/tui,entry/headless 是宿主入口;
// 2. startup 负责快速/共创/续写等khởi động策略;
// 3. orchestrator.Engine 只负责正式会话thực thi，không负责模式tiên quyết准备.

// Mode 表示进入 Engine 之trướckhởi động策略kiểu.
type Mode string

const (
	// ModeQuick 直接以用户nhập作为创作起点.
	ModeQuick Mode = "quick"
	// ModeCoCreate 先做多轮澄清，再产出创作草稿进入 Engine.
	ModeCoCreate Mode = "cocreate"
	// ModeContinueFromNovel 基于đã有小说内容装配上下文tiếp theo写.
	ModeContinueFromNovel Mode = "continue_from_novel"
)

// Request mô tả入口层nộp给khởi động策略层原始nhập.
// 宿主入口先收集用户nhập，再由 startup 把它整理为可进入 Engine 计划.
type Request struct {
	Mode        Mode
	UserPrompt  string
	NovelPath   string
	OutputDir   string
	Interactive bool
}

// Plan mô tảkhởi động策略层产出kết quả.
// 宿主入口không应自己nối正式khởi động prompt，而应消费 Plan 再驱动 Engine.
type Plan struct {
	Mode        Mode
	DisplayName string
	StartPrompt string
	ResumeOnly  bool
}

// ErrNotImplemented 标记占位策略尚chưa落地.
var ErrNotImplemented = fmt.Errorf("startup mode not implemented")

// PrepareContinueFromNovel 是“根据đã有小说续写”统一预留落点.
// TUI/headless chưa来都应先把nhập整理到 Request，再từ这里产出可进入 Engine  Plan.
func PrepareContinueFromNovel(req Request) (Plan, error) {
	return Plan{}, fmt.Errorf("%w: %s", ErrNotImplemented, ModeContinueFromNovel)
}
