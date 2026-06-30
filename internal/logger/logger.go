package logger

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Setup khởi tạo slog mặc định logger.
// w 为nhật kýxuấtmục tiêu，level 为thấp nhấtnhật kýcấp.
func Setup(w io.Writer, level slog.Level) {
	h := slog.NewTextHandler(w, &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			// 时间只保留时分秒，节省空间
			if a.Key == slog.TimeKey {
				a.Value = slog.StringValue(a.Value.Time().Format("15:04:05"))
			}
			return a
		},
	})
	slog.SetDefault(slog.New(h))
}

// SetupFile khởi tạonhật ký到tệp，trả vềdọn dẹphàm.
// alsoStderr=true 时同时xuất到 stderr.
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
