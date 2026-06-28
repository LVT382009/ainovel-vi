// Package notify cung cap kenh canh bao khong nguoi truc.
//
// Dinh vi hop hien (architecture.md 2.3): hanh dong tang quan sat thuan -- canh bao khong bao gio can thap
// dong luong dieu khien (khong thu lai, khong chuyen tiep, khong dung may), chi "keu" su kien
// da co trong TUI ra ngoai man hinh.
// Send thuc hien bat dong bo, khong bao gio chan Host, that bai chi ghi slog.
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

// Notification toan bo su that cua mot canh bao.
type Notification struct {
	Kind  string `json:"kind"`  // run_end / repeat / budget
	Level string `json:"level"` // info / warn / error
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Notifier phan phat thong bao theo cau hinh. Gia tri 0 khong dung duoc, phai tao qua New; nil an toan (Send noop).
type Notifier struct {
	command string          // Khong rong thi thay the kenh system (day dien thoai di qua day)
	events  map[string]bool // nil = tat ca kind duoc chap nhan
	timeout time.Duration
}

// New tao Notifier. command rong thi dung kenh system noi bo (macOS osascript /
// Linux notify-send, khong tim thay lenh thi ha cap lang le chi ghi slog); events khac rong thi chi chap nhan cac kind da liet ke.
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

// Send gui bat dong bo mot thong bao. Loc, thuc thi, xu ly that bai toan bo khong anh huong ben goi.
func (n *Notifier) Send(nt Notification) {
	if !n.allows(nt.Kind) {
		return
	}
	go n.deliver(nt)
}

// allows tra ve kind do co duoc chap nhan khong (nil Notifier / khong nam trong events thi chan).
func (n *Notifier) allows(kind string) bool {
	if n == nil {
		return false
	}
	return n.events == nil || n.events[kind]
}

// deliver thuc hien dong bo mot lan gui (chay trong goroutine; test co the goi truc tiepDe de khang dinh dong bo).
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
		slog.Warn("Gui thong bao that bai", "module", "notify", "kind", nt.Kind, "err", err)
	}
}

// runCommand thuc hien lenh do nguoi dung cau hinh: truong truyen qua bien moi truong (mot dong curl
// khong phu thuoc, khong rui ro tiem), dong thoi JSON hoan chinh ghi vao stdin (phuong an phan phat
// phuc tap tu phan tich). Thoi gian cho do ctx giet manh.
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

// runSystem thong bao desktop noi bo: chi phu phap truong hop "nguoi dang o gan may tinh",
// khong tim thay lenh thi ha cap lang le.
func runSystem(ctx context.Context, nt Notification) error {
	switch runtime.GOOS {
	case "darwin":
		script := "display notification " + appleScriptString(nt.Body) + " with title " + appleScriptString(nt.Title)
		return exec.CommandContext(ctx, "osascript", "-e", script).Run()
	case "linux":
		if _, err := exec.LookPath("notify-send"); err != nil {
			slog.Info("Thong bao ha cap thanh nhat ky (khong co notify-send)", "module", "notify", "title", nt.Title, "body", nt.Body)
			return nil
		}
		return exec.CommandContext(ctx, "notify-send", nt.Title, nt.Body).Run()
	default:
		slog.Info("Thong bao ha cap thanh nhat ky (nen tang khong co kenh system)", "module", "notify", "title", nt.Title, "body", nt.Body)
		return nil
	}
}

// appleScriptString boc van ban tuy y thanh chuoi ki tu chuoi AppleScript.
func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
