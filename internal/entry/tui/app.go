package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/voocel/ainovel-cli/assets"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/logger"
)

// Run khởi động TUI.
// khởi động模式分层约定:
// 1. 快速模式,共创模式属于“khởi độngđiều phối”;
// 2. 正式创作会话进入 host.Host;
// 3. chưa来若新增“续写đã有小说”等共享模式，统一落到 internal/entry/startup.
func Run(cfg bootstrap.Config, bundle assets.Bundle, version string) error {
	rt, err := host.New(cfg, bundle)
	if err != nil {
		return err
	}
	bridge := newAskUserBridge()
	rt.AskUser().SetHandler(bridge.handler)
	cleanup := logger.SetupFile(rt.Dir(), "tui.log", false)
	defer cleanup()
	defer rt.Close()

	m := NewModel(rt, bridge, version)
	// không在khởi động时全局开启鼠标上报:欢迎页用không到鼠标，đóng上报可保留终端原生
	// 拖拽选trong复制.进入创作工作台（modeRunning）时再由 enterRunning mở上报，
	// 以支持点击切面板 / 滚轮 / 拖拽侧边栏.
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err = p.Run()
	return err
}
