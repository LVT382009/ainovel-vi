package diag

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/voocel/ainovel-cli/internal/store"
)

// ExportRelPath 是giảm nhạy诊断tệp相对 output thư mục固定vị trí(覆盖式一份).
const ExportRelPath = "meta/diag-export.md"

// Export đầy đủ诊断 + 渲染 + ghi xuống，trả về写出绝对đường dẫn.供 headless / bên ngoài调用.
func Export(s *store.Store) (string, error) {
	rep, rc := Diagnose(s)
	return WriteExport(s, rep, rc)
}

// WriteExport 把đã算好 Report + RuntimeCapture 渲染ghi xuống，khônglặp lại抓取.
// 供 /diag lệnh复用 Diagnose kết quả.
func WriteExport(s *store.Store, rep Report, rc RuntimeCapture) (string, error) {
	data := RenderExport(rep, rc)
	abs := filepath.Join(s.Dir(), filepath.FromSlash(ExportRelPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(abs, data, 0o644); err != nil {
		return "", err
	}
	return abs, nil
}

// RenderExport 把sáng tác Report + đang chạy时抓取tổ hợp成giảm nhạy Markdown.
func RenderExport(rep Report, rc RuntimeCapture) []byte {
	var b strings.Builder
	st := rep.Stats

	b.WriteString("# diag-export\n\n")
	fmt.Fprintf(&b, "> tạo时间 %s · %s/%s\n", time.Now().Format("2006-01-02 15:04:05"), rc.GoOS, rc.GoArch)
	b.WriteString("> ⚠️ đãgiảm nhạy:tiểu thuyếtnội dung chính / prompt / 思考đã移除，仅保留行为骨架.可trực tiếp贴到 issue.\n\n")

	// 1. môi trường
	b.WriteString("## 1. môi trường\n\n")
	fmt.Fprintf(&b, "- phễu `%s`", orDash(st.Phase))
	if st.Flow != "" {
		fmt.Fprintf(&b, " / flow `%s`", st.Flow)
	}
	fmt.Fprintf(&b, " · chương %d/%d · 字数 %d\n", st.CompletedChapters, st.TotalChapters, st.TotalWords)
	if st.PlanningTier != "" {
		fmt.Fprintf(&b, "- 规划 `%s`\n", st.PlanningTier)
	}
	for _, m := range rc.Models {
		fmt.Fprintf(&b, "- %s → `%s` / `%s`\n", m.Agent, orDash(m.Provider), orDash(m.Model))
	}

	// 2. 诊断khám phá(仅đang chạy时;sáng tác类诊断含kịch bản/tiềm ẩn，留在 /diag 屏上báo cáo，không进可chia sẻxuất)
	b.WriteString("\n## 2. 诊断khám phá(đang chạy时)\n\n")
	rf := runtimeFindings(&rc)
	sortFindings(rf)
	if len(rf) == 0 {
		b.WriteString("chưakhám pháđang chạy时bất thường.\n")
	} else {
		for _, f := range rf {
			fmt.Fprintf(&b, "- [%s] %s\n", f.Severity, f.Title)
			if f.Evidence != "" {
				fmt.Fprintf(&b, " - 证据:%s\n", f.Evidence)
			}
			if f.Suggestion != "" {
				fmt.Fprintf(&b, " - → %s\n", f.Suggestion)
			}
		}
	}

	// 3. đang chạy时tín hiệu(gốctổng hợp)
	b.WriteString("\n## 3. đang chạy时tín hiệu\n\n")
	wrote := false
	if rc.CurrentStep != "" {
		fmt.Fprintf(&b, "- hiện tại step `%s`\n", rc.CurrentStep)
		wrote = true
	}
	if rc.StuckStep != "" {
		fmt.Fprintf(&b, "- ⚠️ 卡住:liên tục停在 `%s` ×%d\n", rc.StuckStep, rc.StuckCount)
		wrote = true
	}
	if len(rc.Repeats) > 0 {
		b.WriteString("- 高频ký(近端窗口 ≥3 次，含正常lặp lạicông cụ，仅供tham khảo):\n")
		for _, r := range rc.Repeats {
			fmt.Fprintf(&b, " - `%s` ×%d\n", r.Sig, r.Count)
		}
		wrote = true
	}
	if len(rc.DupContent) > 0 {
		b.WriteString("- 反复tạo同đoạnvăn bản(同 sha):\n")
		for _, d := range rc.DupContent {
			fmt.Fprintf(&b, " - sha=%s ×%d\n", d.Sha, d.Count)
		}
		wrote = true
	}
	if len(rc.LogKinds) > 0 {
		b.WriteString("- nhật kýlỗiphân loại:")
		b.WriteString(joinKinds(rc.LogKinds))
		b.WriteString("\n")
		wrote = true
	}
	if rc.LogErrors > 0 || rc.LogWarns > 0 {
		fmt.Fprintf(&b, "- nhật ký error ×%d · warn ×%d\n", rc.LogErrors, rc.LogWarns)
		wrote = true
	}
	if rc.StopGuard > 0 {
		fmt.Fprintf(&b, "- StopGuard chặn ×%d\n", rc.StopGuard)
		wrote = true
	}
	if !wrote {
		b.WriteString("- không có明显đang chạy时bất thườngtín hiệu.\n")
	}

	// 4. 行为骨架尾巴
	fmt.Fprintf(&b, "\n## 4. 行为骨架尾巴(末 %d 条)\n\n", len(rc.Tail))
	if len(rc.Tail) == 0 {
		b.WriteString("(không có会话ghi chép)\n")
	} else {
		b.WriteString("```\n")
		for _, ev := range rc.Tail {
			b.WriteString(formatSkel(ev))
			b.WriteString("\n")
		}
		b.WriteString("```\n")
	}

	// 5. giảm nhạy自检
	b.WriteString("\n## 5. giảm nhạy自检\n\n")
	fmt.Fprintf(&b, "- 打码văn bản块 %d 处 · nội dung chính出包 0 处\n", rc.RedactedTexts)
	if len(rc.Sources) > 0 {
		fmt.Fprintf(&b, "- dữ liệu源:%s\n", strings.Join(rc.Sources, " · "))
	}

	return []byte(b.String())
}

// formatSkel 把一条骨架渲染成单行，看派发先sauthứ tự.
func formatSkel(ev SkelEvent) string {
	var parts []string
	parts = append(parts, "["+ev.Agent+"/"+ev.Role+"]")
	for _, t := range ev.Tools {
		parts = append(parts, t.Name+formatArgs(t.Args)+invalidTag(t))
	}
	if ev.ErrClass != "" {
		parts = append(parts, "err: "+ev.ErrClass)
	}
	if len(ev.Tools) == 0 && ev.ErrClass == "" && ev.TextSha != "" {
		parts = append(parts, "text<sha="+ev.TextSha+">")
	}
	return strings.Join(parts, " ")
}

func formatArgs(args map[string]string) string {
	if len(args) == 0 {
		return ""
	}
	keys := make([]string, 0, len(args))
	for k := range args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	pairs := make([]string, 0, len(keys))
	for _, k := range keys {
		pairs = append(pairs, k+": "+args[k])
	}
	return "{" + strings.Join(pairs, ", ") + "}"
}

func invalidTag(t SkelTool) string {
	if !t.Invalid {
		return ""
	}
	if t.ParseErr != "" {
		return " ⚠️args-invalid(" + firstLine(t.ParseErr, 80) + ")"
	}
	return " ⚠️args-invalid"
}

func joinKinds(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s ×%d", k, m[k]))
	}
	return strings.Join(parts, " · ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
