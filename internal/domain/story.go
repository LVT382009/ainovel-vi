package domain

// Novel thông tin gốc tiểu thuyết.
type Novel struct {
	Name          string `json:"name"`
	TotalChapters int    `json:"total_chapters"`
}

// OutlineEntry mục đại cương, tương ứng một chương.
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
	Aliases     []string `json:"aliases,omitempty"` // biệt danh/xưng hiệu/ngoại hiệu (như "thiếu niên phế vật", "Viêm ca")
	Role        string   `json:"role"`
	Description string   `json:"description"`
	Arc         string   `json:"arc"`
	Traits      []string `json:"traits"`
	Tier        string   `json:"tier,omitempty"` // core / important / secondary / decorative (mặc định important)
}

// VolumeOutline đại cương cấp tập (chế độ phân tầng tiểu thuyết dài).
type VolumeOutline struct {
	Index int          `json:"index"`
	Title string       `json:"title"`
	Theme string       `json:"theme"` // xung đột cốt lõi/chủ đề của tập này
	Arcs  []ArcOutline `json:"arcs"`
}

// IsExpanded kiểm tra tập đã mở rộng chưa (có cấu trúc cấp chuỗi).
func (v *VolumeOutline) IsExpanded() bool { return len(v.Arcs) > 0 }

// StoryCompass la bàn hướng kết cục, thay thế danh sách tập khung cố định.
// Architect có thể cập nhật tại mỗi ranh giới tập, cho phép hướng sự việc diễn biến theo sáng tác.
type StoryCompass struct {
	EndingDirection string   `json:"ending_direction"`          // hướng kết cục (mô tả chủ đề)
	OpenThreads     []string `json:"open_threads,omitempty"`    // tuyến dài hoạt động (cần thu kết mới kết cục được)
	EstimatedScale  string   `json:"estimated_scale,omitempty"` // quy mô mơ hồ (như "dự kiến 4-6 tập")
	LastUpdated     int      `json:"last_updated,omitempty"`    // số chương đã hoàn thành lúc cập nhật
}

// ArcOutline đại cương cấp chuỗi.
type ArcOutline struct {
	Index             int            `json:"index"` // số thứ tự chuỗi trong tập
	Title             string         `json:"title"`
	Goal              string         `json:"goal"`                         // mục tiêu chuỗi (khởi - thừa - chuyển - hợp)
	EstimatedChapters int            `json:"estimated_chapters,omitempty"` // số chương dự kiến chuỗi khung (về 0 sau khi mở rộng)
	Chapters          []OutlineEntry `json:"chapters"`
}

// IsExpanded kiểm tra chuỗi đã mở rộng chưa (có chương chi tiết).
func (a *ArcOutline) IsExpanded() bool { return len(a.Chapters) > 0 }

// TotalChapters tính tổng số chương quy hoạch hiện tại của đại cương phân tầng.
// chuỗi đã mở rộng tính theo số chương thực tế, chuỗi khung tính theo EstimatedChapters.
// Progress.TotalChapters dùng nó để xác định chiến lược ngữ cảnh tiểu thuyết dài; chương thực sự ghi được vẫn đến từ FlattenOutline.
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

// FlattenOutline mở rộng đại cương phân tầng thành danh sách chương phẳng, giữ số chương toàn cục liên tục.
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

// WorldRule mục quy luật thế giới quan.
type WorldRule struct {
	Category string `json:"category"` // magic / technology / geography / society / other
	Rule     string `json:"rule"`     // mô tả quy tắc
	Boundary string `json:"boundary"` // biên giới không thể vi phạm
}
