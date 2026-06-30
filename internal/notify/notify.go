// Package notify 提供không có人值守cảnh báo通道.
//
// 合宪定位(architecture.md §2.3):纯quan sát层动作 — — cảnh báo永không介入控制流
// (khôngthử lại,không改派,không停机)，只是把 TUI 内đã有sự kiện"喊"到屏幕之外.
// Send bất đồng bộthực thi,永khôngchặn Host,thất bại只记 slog.
package notify

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Notification 一条cảnh báotoàn bộ事实.
type Notification struct {
	Kind string `json:"kind"` // run_end / repeat / budget
	Level string `json:"level"` // info / warn / error
	Title string `json:"title"`
	Body string `json:"body"`
}

// Notifier 按cấu hình分发thông báo.零值khôngkhả dụng，phải经 New tạo;nil an toàn(Send noop).
type Notifier struct {
	command string // 非空时替代 system 通道(手机đẩy走这里)
	events map[string]bool // nil = toàn bộ kind 放行
	timeout time.Duration
}

// New tạo Notifier.command 为空走内置 system 通道(macOS osascript /
// Linux notify-send，找không到lệnh静默hạ cấp为仅 slog);events 非空时只放行列出 kind.
func New(command string, events []string) *Notifier {
	n := &Notifier{command: strings.TrimSpace(command), timeout: 10 * time.Second}
	if len(events) > 0 {
		n.events = make(map[string]bool, len(events))
		for _, ev := range events {
			n.events[ev] = true
		}
	}
	return n
}

// Send bất đồng bộgửi一条thông báo.lọc,thực thi,thất bạixử lýtoàn bộkhôngtác động调用方.
func (n *Notifier) Send(nt Notification) {
	if !n.allows(nt.Kind) {
		return
	}
	go n.deliver(nt)
}

// allows trả về该 kind 是否放行(nil Notifier / chưa列入 events 时chặn).
func (n *Notifier) allows(kind string) bool {
	if n == nil {
		return false
	}
	return n.events == nil || n.events[kind]
}

// deliver đồng bộthực thi一次gửi(goroutine 内đang chạy;kiểm thử可trực tiếp调用以đồng bộ断言).
func (n *Notifier) deliver(nt Notification) {
	defer func() { recover() }()
	ctx, cancel := context.WithTimeout(context.Background(), n.timeout)
	defer cancel()

	var err error
	if n.command != "" {
		err = runCommand(ctx, n.command, nt)
	} else {
		err = runSystem(ctx, nt)
	}
	if err != nil {
		slog.Warn("thông báogửithất bại", "module", "notify", "kind", nt.Kind, "err", err)
	}
}

// runCommand thực thi用户cấu hìnhlệnh:trường经môi trườngbiến传入(一行 curl 零phụ thuộc,không có注入
// 风险)，đầy đủ JSON 同时写 stdin(phức tạp分发cảnh自行phân tích).hết giờ由 ctx 强杀.
func runCommand(ctx context.Context, command string, nt Notification) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Env = append(os.Environ(),
		"NOTIFY_KIND="+nt.Kind,
		"NOTIFY_LEVEL="+nt.Level,
		"NOTIFY_TITLE="+nt.Title,
		"NOTIFY_BODY="+nt.Body,
	)
	payload, _ := json.Marshal(nt)
	cmd.Stdin = strings.NewReader(string(payload))
	return cmd.Run()
}

// runSystem 内置桌面thông báo:只覆盖"人在电脑旁"cảnh，找không到lệnh静默hạ cấp.
func runSystem(ctx context.Context, nt Notification) error {
	switch runtime.GOOS {
	case "darwin":
		script := "display notification " + appleScriptString(nt.Body) + " with title " + appleScriptString(nt.Title)
		return exec.CommandContext(ctx, "osascript", "-e", script).Run()
	case "linux":
		if _, err := exec.LookPath("notify-send"); err != nil {
			slog.Info("thông báohạ cấp为nhật ký(không có notify-send)", "module", "notify", "title", nt.Title, "body", nt.Body)
			return nil
		}
		return exec.CommandContext(ctx, "notify-send", nt.Title, nt.Body).Run()
	default:
		slog.Info("thông báohạ cấp为nhật ký(nền tảngkhông có system 通道)", "module", "notify", "title", nt.Title, "body", nt.Body)
		return nil
	}
}

// appleScriptString 把任意văn bản包装为 AppleScript chuỗi ký tự字面量.
func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
