package domain

// Novel siêu dữ liệu tiểu thuyết.
type Novel struct {
	Name          string `json:"name"`
	TotalChapters int    `json:"total_chapters"`
}

// OutlineEntry mục mục lục đại cương, tương ứng với một chương.
type OutlineEntry struct {
	Chapter   int      `json:"chapter"`
	Title     string   `json:"title"`
	CoreEvent string   `json:"core_event"`
	Hook      string   `json:"hook"`
	Scenes    []string `json:"scenes"`
}

// Character hồ sơ nhân vật.
type Character struct {
	Name        string   `json:"name"`
	Aliases     []string `json:"aliases,omitempty"` // Biệt danh/Xưng hiệu/Ngoại hiệu (ví dụ "thiếu niên phế vật", "Yan Ge")
	Role        string   `json:"role"`
	Description string   `json:"description"`
	Arc         string   `json:"arc"`
	Traits      []string `json:"traits"`
	Tier        string   `json:"tier,omitempty"` // core / important / secondary / decorative (mặc định important)
}

// VolumeOutline dàn ý cấp quyển (chế độ phân tầng tiểu thuyết dài).
type VolumeOutline struct {
	Index int          `json:"index"`
	Title string       `json:"title"`
	Theme string       `json:"theme"` // Xung đột nền tảng/Chủ đề của quyển
	Arcs  []ArcOutline `json:"arcs"`
}

// IsExpanded kiểm tra quyển đã được mở rộng chưa (có cấu trúc cấp arc).
func (v *VolumeOutline) IsExpanded() bool { return len(v.Arcs) > 0 }

// StoryCompass la bàn hướng kết thúc, thay thế danh sách quyển khung cố định.
// Architect có thể cập nhật tại mỗi ranh giới quyển, cho phép hướng câu chuyện tiến hóa theo sáng tác.
type StoryCompass struct {
	EndingDirection string   `json:"ending_direction"`          // Hướng kết thúc (mô tả theo chủ đề)
	OpenThreads     []string `json:"open_threads,omitempty"`    // Tuyến dài đang hoạt động (cần thu gom mới kết thúc được)
	EstimatedScale  string   `json:"estimated_scale,omitempty"` // Quy mô ước lượng (ví dụ "dự kiến 4-6 quyển")
	LastUpdated     int      `json:"last_updated,omitempty"`    // Số chương đã hoàn thành khi cập nhật
}

// ArcOutline dàn ý cấp arc.
type ArcOutline struct {
	Index             int            `json:"index"` // Số thứ tự arc trong quyển
	Title             string         `json:"title"`
	Goal              string         `json:"goal"`                         // Mục tiêu arc (mở - kế - chuyển - hợp)
	EstimatedChapters int            `json:"estimated_chapters,omitempty"` // Số chương ước lượng của arc khung (xóa khi mở rộng)
	Chapters          []OutlineEntry `json:"chapters"`
}

// IsExpanded kiểm tra arc đã được mở rộng chưa (có chương chi tiết).
func (a *ArcOutline) IsExpanded() bool { return len(a.Chapters) > 0 }

// TotalChapters tính tổng số chương dự kiến hiện tại của dàn ý phân tầng.
// Arc đã mở rộng tính theo số chương thực tế, arc khung tính theo EstimatedChapters.
// Progress.TotalChapters dùng nó xác định chiến lược ngữ cảnh tiểu thuyết dài; chương thực tế có thể viết vẫn đến từ FlattenOutline.
func TotalChapters(volumes []VolumeOutline) int {
	n := 0
	for _, v := range volumes {
		for _, a := range v.Arcs {
			if a.IsExpanded() {
				n += len(a.Chapters)
			} else {
				n += a.EstimatedChapters
			}
		}
	}
	return n
}

// FlattenOutline triển khai dàn ý phân tầng thành danh sách chương phẳng, giữ số chương toàn cục liên tục.
func FlattenOutline(volumes []VolumeOutline) []OutlineEntry {
	var result []OutlineEntry
	ch := 1
	for _, v := range volumes {
		for _, a := range v.Arcs {
			for _, e := range a.Chapters {
				e.Chapter = ch
				result = append(result, e)
				ch++
			}
		}
	}
	return result
}

// WorldRule mục quy tắc thế giới quan.
type WorldRule struct {
	Category string `json:"category"` // magic / technology / geography / society / other
	Rule     string `json:"rule"`     // Mô tả quy tắc
	Boundary string `json:"boundary"` // Ranh giới không thể vi phạm
}
