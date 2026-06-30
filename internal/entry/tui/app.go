package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/voocel/ainovel-cli/assets"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/logger"
)

// Run khởi động TUI.
// khởi độngmô hình分层thỏa thuận:
// 1. 快速mô hình,共创mô hình属于“khởi độngđiều phối”;
// 2. 正式sáng tác会话vào host.Host;
// 3. chưa来若新增“tiếp viếtđã有tiểu thuyết”等共享mô hình，thống nhất落到 internal/entry/startup.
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
	// không在khởi động时toàn cục开启鼠标上报:欢迎页用không到鼠标，đóng上报可保留终端原生
	// kéo thả选trong复制.vàosáng tác工作台(modeRunning)时再由 enterRunning mở上报，
	// 以ủng hộnhấp切面板 / 滚轮 / kéo thả侧边栏.
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err = p.Run()
	return err
}
