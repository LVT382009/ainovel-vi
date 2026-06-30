package host

import (
	"fmt"
	"strings"

	"github.com/voocel/ainovel-cli/internal/store"
)

// buildStoryStateSummary tổng hợp đoạn ngắn gọn tóm tắt trạng thái câu chuyện, để giai đoạn cộng sáng tạo trợ lý hiểu "đã viết được những gì".
// tái sử dụng store điểm truy cập, chỉ lấy hướng kế hoạch cần thực trạng cấp cao (tiến độ / la bàn / tập gần nhất / nhân vật chính / mạch tiềm ẩn);
// không kéo văn bản, không nạp novel_context toàn bộ JSON — — cộng sáng tạo là hội thoại, cần là tổng quan readable, không là ngữ cảnh viết.
// bỏ qua nếu bất kỳ mục nào thiếu (best-effort), trả về chuỗi rỗng biểu thị vẫn không có tiến độ khả dụng.
func buildStoryStateSummary(s *store.Store) string {
	if s == nil {
		return ""
	}
	var b strings.Builder

	if progress, _ := s.Progress.Load(); progress != nil {
		if name := strings.TrimSpace(progress.NovelName); name != "" {
			fmt.Fprintf(&b, "- Tên sách:%s\n", name)
		}
		fmt.Fprintf(&b, "- Tiến độ: đã hoàn thành %d chương", len(progress.CompletedChapters))
		if progress.TotalChapters > 0 {
			fmt.Fprintf(&b, " / kế hoạch %d chương", progress.TotalChapters)
		}
		fmt.Fprintf(&b, "，khoảng %d chữ, chương tiếp theo là chương %d\n", progress.TotalWordCount, progress.NextChapter())
		if progress.Layered && progress.CurrentVolume > 0 {
			fmt.Fprintf(&b, "- Vị trí hiện tại: tập %d chuỗi %d\n", progress.CurrentVolume, progress.CurrentArc)
		}
	}

	if compass, _ := s.Outline.LoadCompass(); compass != nil {
		if dir := strings.TrimSpace(compass.EndingDirection); dir != "" {
			fmt.Fprintf(&b, "- Hướng kết thúc:%s\n", dir)
		}
		if compass.EstimatedScale != "" {
			fmt.Fprintf(&b, "- Quy mô ước tính:%s\n", compass.EstimatedScale)
		}
		if len(compass.OpenThreads) > 0 {
			fmt.Fprintf(&b, "- Mạch tiềm ẩn:%s\n", strings.Join(compass.OpenThreads, ";"))
		}
	}

	// Tóm tắt tập gần nhất, để trợ lý biết câu chuyện vừa đi tới đâu
	if vols, _ := s.Summaries.LoadAllVolumeSummaries(); len(vols) > 0 {
		last := vols[len(vols)-1]
		fmt.Fprintf(&b, "- Gần nhất %s:%s\n", last.Title, truncate(last.Summary, 200))
	}

	// Nhân vật chính (core/important), tối đa 8
	if chars, _ := s.Characters.Load(); len(chars) > 0 {
		var names []string
		for _, c := range chars {
			if c.Tier == "secondary" || c.Tier == "decorative" {
				continue
			}
			line := c.Name
			if role := strings.TrimSpace(c.Role); role != "" {
				line += "(" + role + ")"
			}
			names = append(names, line)
			if len(names) >= 8 {
				break
			}
		}
		if len(names) > 0 {
			fmt.Fprintf(&b, "- chính人物:%s\n", strings.Join(names, ","))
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

// stageSystemPrompt 组装phễu共创đầy đủ系统gợi ý:phễu prompt + hiện tạinên事trạng tháitóm tắt.
// tóm tắt作为dữ liệuphụ lục挂在末尾(用分隔线vớiđịnh dạngtiêu chuẩn隔开)，呼应 prompt 里"tiến độ见下方"指引.
func stageSystemPrompt(s *store.Store) string {
	prompt := stageCoCreateSystemPrompt
	if summary := buildStoryStateSummary(s); summary != "" {
		prompt += "\n\n---\n## hiện tạinên事trạng thái\n(以下是đã写内容客观tóm tắt，供你规划tiếp theo时参照，không要在 <draft> 里照抄原文)\n" + summary
	}
	return prompt
}
