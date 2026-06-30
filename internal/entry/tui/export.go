package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/host/exp"
)

// exportDoneMsg 是 /export lệnhcuối cùngkết quả.
//
// không像 /import 走sự kiện流:xuất是đồng bộcục bộ IO，没有trong间tiến độ可言;
// 在 goroutine 里跑完sau一次性回投这条消息.
type exportDoneMsg struct {
	result *exp.Result
	err error
}

// startExport phân tíchtham số并trả về tea.Cmd.
// 真正xuất在 tea.Cmd 里跑(避免chặn UI)，hoàn thànhsau投递 exportDoneMsg.
func startExport(rt *host.Host, args []string) (tea.Cmd, error) {
	opts, err := parseExportArgs(args)
	if err != nil {
		return nil, err
	}
	return func() tea.Msg {
		// 30s 足够cục bộ写一本trong长篇tiểu thuyết;hết giờ只是phòng hờ防卡死.
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := rt.Export(ctx, opts)
		return exportDoneMsg{result: res, err: err}
	}, nil
}

// parseExportArgs phân tích `/export [path] [from=N] [to=M] [--overwrite]`.
//
// vị trítham số:最多一个，作为xuấtđường dẫn;缺省由 exp.Run 决定({novelDir}/{NovelName}.txt).
func parseExportArgs(args []string) (exp.Options, error) {
	var opts exp.Options
	for _, a := range args {
		if a == "--overwrite" {
			opts.Overwrite = true
			continue
		}
		if k, v, ok := strings.Cut(a, "="); ok {
			switch strings.ToLower(k) {
			case "from":
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 {
					return exp.Options{}, fmt.Errorf("from 需为非负整数:%q", v)
				}
				opts.From = n
			case "to":
				n, err := strconv.Atoi(v)
				if err != nil || n < 0 {
					return exp.Options{}, fmt.Errorf("to 需为非负整数:%q", v)
				}
				opts.To = n
			default:
				return exp.Options{}, fmt.Errorf("chưa知tham số %q(ủng hộ:from / to)", k)
			}
			continue
		}
		if strings.HasPrefix(a, "-") {
			return exp.Options{}, fmt.Errorf("chưa知 flag %q", a)
		}
		if opts.OutPath != "" {
			return exp.Options{}, fmt.Errorf("仅ủng hộ一个đường dẫntham số:%q", a)
		}
		opts.OutPath = a
	}
	return opts, nil
}

// formatExportSuccess 把 Result 渲染成sự kiện Summary.
func formatExportSuccess(res *exp.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "✓ đãxuất %d 章 / %s 到 %s", res.Chapters, humanBytes(res.Bytes), res.Path)
	if n := len(res.Skipped); n > 0 {
		fmt.Fprintf(&b, "(bỏ qua %d 章chưahoàn thành:%s)", n, briefIntList(res.Skipped, 5))
	}
	return b.String()
}

func humanBytes(n int) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

func briefIntList(xs []int, max int) string {
	if len(xs) == 0 {
		return ""
	}
	parts := make([]string, 0, len(xs))
	for i, x := range xs {
		if i >= max {
			parts = append(parts, "...")
			break
		}
		parts = append(parts, strconv.Itoa(x))
	}
	return strings.Join(parts, ",")
}
