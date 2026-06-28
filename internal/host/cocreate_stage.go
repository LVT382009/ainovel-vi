package host

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/store"
)

// buildStoryStateSummary 组装一段精简nên事现状tóm tắt，供阶段共创助手了解"đã经写了什么".
// 复用 store 访问点，只取规划方向所需高层事实（进度 / 罗盘 / 最近卷 / 主要人物 / hoạt độngtiềm ẩn）;
// không拉正文,không喂 novel_context 全量 JSON——共创是hội thoại，要是可读概览，không是写作上下文.
// 任一项缺失都跳过（best-effort），trả về空串表示尚không có可用进度.
func buildStoryStateSummary(s *store.Store) string {
	if s == nil {
		return ""
	}
	var b strings.Builder

	if progress, _ := s.Progress.Load(); progress != nil {
		if name := strings.TrimSpace(progress.NovelName); name != "" {
			fmt.Fprintf(&b, "- 书名:%s\n", name)
		}
		fmt.Fprintf(&b, "- 进度:đãhoàn thành %d 章", len(progress.CompletedChapters))
		if progress.TotalChapters > 0 {
			fmt.Fprintf(&b, " / 规划 %d 章", progress.TotalChapters)
		}
		fmt.Fprintf(&b, "，约 %d 字，下一章为第 %d 章\n", progress.TotalWordCount, progress.NextChapter())
		if progress.Layered && progress.CurrentVolume > 0 {
			fmt.Fprintf(&b, "- hiện tại位置:第 %d 卷 第 %d 弧\n", progress.CurrentVolume, progress.CurrentArc)
		}
	}

	if compass, _ := s.Outline.LoadCompass(); compass != nil {
		if dir := strings.TrimSpace(compass.EndingDirection); dir != "" {
			fmt.Fprintf(&b, "- 终局方向:%s\n", dir)
		}
		if compass.EstimatedScale != "" {
			fmt.Fprintf(&b, "- 预估规模:%s\n", compass.EstimatedScale)
		}
		if len(compass.OpenThreads) > 0 {
			fmt.Fprintf(&b, "- hoạt động长线:%s\n", strings.Join(compass.OpenThreads, ";"))
		}
	}

	// 最近一卷tóm tắt，让助手知道nên事刚走到哪
	if vols, _ := s.Summaries.LoadAllVolumeSummaries(); len(vols) > 0 {
		last := vols[len(vols)-1]
		fmt.Fprintf(&b, "- 最近%s:%s\n", last.Title, truncate(last.Summary, 200))
	}

	// 主要人物（core/important），最多 8 个
	if chars, _ := s.Characters.Load(); len(chars) > 0 {
		var names []string
		for _, c := range chars {
			if c.Tier == "secondary" || c.Tier == "decorative" {
				continue
			}
			line := c.Name
			if role := strings.TrimSpace(c.Role); role != "" {
				line += "（" + role + "）"
			}
			names = append(names, line)
			if len(names) >= 8 {
				break
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(&b, "- 主要人物:%s\n", strings.Join(names, ","))
		}
	}

	// chưa收tiềm ẩn，最多 6 条
	if fs, _ := s.World.LoadActiveForeshadow(); len(fs) > 0 {
		var items []string
		for _, f := range fs {
			items = append(items, truncate(f.Description, 40))
			if len(items) >= 6 {
				break
			}
		}
		fmt.Fprintf(&b, "- chưa收tiềm ẩn:%s\n", strings.Join(items, ";"))
	}

	return strings.TrimSpace(b.String())
}

// stageSystemPrompt 组装阶段共创完整系统gợi ý:阶段 prompt + hiện tạinên事trạng tháitóm tắt.
// tóm tắt作为dữ liệu附录挂在末尾（用分隔线với格式规范隔开），呼应 prompt 里"进度见下方"指引.
func stageSystemPrompt(s *store.Store) string {
	prompt := stageCoCreateSystemPrompt
	if summary := buildStoryStateSummary(s); summary != "" {
		prompt += "\n\n---\n## hiện tạinên事trạng thái\n（以下是đã写内容客观tóm tắt，供你规划tiếp theo时参照，không要在 <draft> 里照抄原文）\n" + summary
	}
	return prompt
}
