package host

import (
	"fmt"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// buildStoryStateSummary tổng hợp tóm tắt tinh giản tình trạng truyện hiện tại, giúp trợ lý sáng tạo giai đoạn hiểu "đã viết gì".
// Tái sử dụng điểm truy cập store, chỉ lấy sự kiện cấp cao cần cho hướng quy hoạch (tiến độ / la bàn / tập gần nhất / nhân vật chính / tiềm ẩn hoạt động);
// Không kéo văn bản chính, không truyền toàn bộ JSON novel_context — sáng tạo cùng là hội thoại, cần tóm tắt đọc được, không phải ngữ cảnh viết.
// Bất kỳ mục nào thiếu đều bỏ qua (best-effort), trả về chuỗi rống biểu thị chưa có tiến độ khả dụng.
func buildStoryStateSummary(s *store.Store) string {
	if s == nil {
		return ""
	}
	var b strings.Builder

	if progress, _ := s.Progress.Load(); progress != nil {
		if name := strings.TrimSpace(progress.NovelName); name != "" {
			fmt.Fprintf(&b, "- Tên sách: 《%s》\n", name)
		}
		fmt.Fprintf(&b, "- Tiến độ: Đã hoàn thành %d chương", len(progress.CompletedChapters))
		if progress.TotalChapters > 0 {
			fmt.Fprintf(&b, " / Quy hoạch %d chương", progress.TotalChapters)
		}
		fmt.Fprintf(&b, ", khoảng %d từ, chương tiếp theo là chương %d\n", progress.TotalWordCount, progress.NextChapter())
		if progress.Layered && progress.CurrentVolume > 0 {
			fmt.Fprintf(&b, "- Vị trí hiện tại: Tập %d, Chuỗi %d\n", progress.CurrentVolume, progress.CurrentArc)
		}
	}

	if compass, _ := s.Outline.LoadCompass(); compass != nil {
		if dir := strings.TrimSpace(compass.EndingDirection); dir != "" {
			fmt.Fprintf(&b, "- Hướng kết thúc: %s\n", dir)
		}
		if compass.EstimatedScale != "" {
			fmt.Fprintf(&b, "- Quy mô ước tính: %s\n", compass.EstimatedScale)
		}
		if len(compass.OpenThreads) > 0 {
			fmt.Fprintf(&b, "- Chuỗi dài hoạt động: %s\n", strings.Join(compass.OpenThreads, "; "))
		}
	}

	// Tóm tắt tập gần nhất, để trợ lý biết truyện vừa đi đến đâu
	if vols, _ := s.Summaries.LoadAllVolumeSummaries(); len(vols) > 0 {
		last := vols[len(vols)-1]
		fmt.Fprintf(&b, "- Gần đây 《%s》: %s\n", last.Title, truncate(last.Summary, 200))
	}

	// Nhân vật chính (core/important), tối đa 8 người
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
			fmt.Fprintf(&b, "- Nhân vật chính: %s\n", strings.Join(names, ", "))
		}
	}

	// Tiềm ẩn chưa thu thập, tối đa 6 mục
	if fs, _ := s.World.LoadActiveForeshadow(); len(fs) > 0 {
		var items []string
		for _, f := range fs {
			items = append(items, truncate(f.Description, 40))
			if len(items) >= 6 {
				break
			}
		}
		fmt.Fprintf(&b, "- Tiềm ẩn chưa thu thập: %s\n", strings.Join(items, "; "))
	}

	return strings.TrimSpace(b.String())
}

// stageSystemPrompt tổng hợp đầy đủ prompt hệ thống sáng tạo cùng giai đoạn: prompt giai đoạn + tóm tắt trạng thái truyện hiện tại.
// Tóm tắt được gắn như phụ lục dữ liệu ở cuối (dùng ngăn cách với quy cách định dạng), phản hồi chỉ dẫn "tiến độ xem dưới" trong prompt.
func stageSystemPrompt(s *store.Store) string {
	prompt := stageCoCreateSystemPrompt
	if summary := buildStoryStateSummary(s); summary != "" {
		prompt += "\n\n---\n## Trạng thái truyện hiện tại\n（Dưới đây là tóm tắt khách quan của nội dung đã viết, để bạn tham khảo khi quy hoạch bước tiếp theo, đừng chép nguyên văn trong <draft>）\n" + summary
	}
	return prompt
}
