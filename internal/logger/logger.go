package logger

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Setup khởi tạo logger mặc định của slog.
// w là đích xuất nhật ký, level là cấp nhật ký thấp nhất.
func Setup(w io.Writer, level slog.Level) {
	h := slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			// thời gian chỉ giữ giờ phút giây, tiết kiệm không gian
			if a.Key == slog.TimeKey {
				a.Value = slog.StringValue(a.Value.Time().Format("15:04:05"))
			}
			return a
		},
	})
	slog.SetDefault(slog.New(h))
}

// SetupFile khởi tạo nhật ký ra tệp, trả về hàm dọn dẹp.
// alsoStderr=true thì đồng thời xuất ra stderr.
func SetupFile(outputDir, filename string, alsoStderr bool) func() {
	logPath := filepath.Join(outputDir, "logs", filename)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		Setup(io.Discard, slog.LevelInfo)
		return func() {}
	}

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		Setup(io.Discard, slog.LevelInfo)
		return func() {}
	}

	var w io.Writer = f
	if alsoStderr {
		w = io.MultiWriter(os.Stderr, f)
	}
	Setup(w, slog.LevelDebug)

	return func() { _ = f.Close() }
}
