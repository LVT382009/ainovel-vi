package domain

// CastEntry là một bản ghi nhân vật phụ trong danh sách nhân vật phụ.
//
// Tách biệt với Character (characters.json, hồ sơ cốt lõi do Architect duy trì):
//   - CastEntry do công cụ commit_chapter tự động tích lũy, ghi lại "nhân vật phụ có tên đã xuất hiện"
//   - Character do Architect thiết kế rõ ràng, ghi lại vòng cung nhân cách/đặc điểm/tier của nhân vật chính và nhân vật phụ quan trọng
//
// Khi trùng tên lấy Character làm chuẩn (nhân vật cốt lõi không vào cast_ledger), tránh trùng lặp.
type CastEntry struct {
	Name string `json:"name"`
	// Aliases hiện không có kênh ghi; dành cho công cụ "người dùng steer hợp nhất biệt danh" trong tương lai
	// (ví dụ khai báo 'Lý chưởng quỹ' và 'Lão Lý' là cùng người). MergeAppearances đã hỗ trợ tìm kiếm biệt danh.
	Aliases          []string `json:"aliases,omitempty"`
	BriefRole        string   `json:"brief_role,omitempty"` // Định vị bằng một câu (do Writer điền khi xuất hiện lần đầu, có thể bổ sung sau; không bị ghi đè)
	FirstSeenChapter int      `json:"first_seen_chapter"`
	LastSeenChapter  int      `json:"last_seen_chapter"`
	// AppearanceCount dẫn xuất từ len(AppearanceChapters), giữ đồng bộ khi merge.
	// Giữ trường rõ ràng để UI/JSON đọc trực tiếp, không cần tính lại mỗi lần.
	AppearanceCount    int   `json:"appearance_count"`
	AppearanceChapters []int `json:"appearance_chapters"`
	// Promoted đánh dấu mục này đã được nâng lên characters.json. RecentActive sẽ bỏ qua các mục này,
	// tránh gọi lại trùng với hồ sơ cốt lõi. Hiện kênh nâng cấp chưa triển khai, trường là hook dự phòng.
	Promoted bool `json:"promoted,omitempty"`
}

// CastIntro là lời khai báo tóm tắt của Writer về nhân vật mới xuất hiện khi commit_chapter.
// Chỉ được áp dụng khi tên đó xuất hiện lần đầu hoặc BriefRole trong ledger vẫn trống.
type CastIntro struct {
	Name      string `json:"name"`
	BriefRole string `json:"brief_role"`
}
