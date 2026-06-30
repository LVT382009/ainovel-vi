package startup

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/host"
)

// PrepareQuick sẽtrực tiếpnhập整理为可vào Engine 快速khởi độngkế hoạch.
func PrepareQuick(req Request) (Plan, error) {
	prompt := strings.TrimSpace(req.UserPrompt)
	if prompt == "" {
		return Plan{}, fmt.Errorf("prompt is required")
	}
	return Plan{
		Mode: ModeQuick,
		DisplayName: "快速bắt đầu",
		StartPrompt: host.BuildStartPrompt(prompt),
	}, nil
}
