package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/ainovel-vi/ainovel-cli/assets"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
	"github.com/ainovel-vi/ainovel-cli/internal/host"
	"github.com/ainovel-vi/ainovel-cli/internal/logger"
)

// Run khoi dong TUI.
// Phan lop che do khoi dong:
// 1. Che do nhanh, che do cung tao thuoc "khoi dong bien dich";
// 2. Phien sang tao chinh thuc vao host.Host;
// 3. Tuong lai neu them "tiep viet tieu thuyet da co" v.v. che do chia se, deu dua vao internal/entry/startup.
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
	// Khong bat bao cao chuot toan cuc luc khoi dong: trang chao khong can chuot,
	// tat bao cao de giu nguyen keo chon sao chep goc cua terminal.
	// Khi vao ban lam viec sang tao (modeRunning), enterRunning se bat bao cao,
	// de ho tro click chuyen panel / cuon / keo thanh ben.
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err = p.Run()
	return err
}
