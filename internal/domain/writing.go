package domain

// ChapterPlan dàn ý viết chương, do Writer tự tạo.
// Không còn bắt buộc tách cảnh, Agent tự quyết định cách tổ chức nội dung.
type ChapterPlan struct {
	Chapter    int             `json:"chapter"`
	Title      string          `json:"title"`
	Goal       string          `json:"goal"`
	Conflict   string          `json:"conflict"`
	Hook       string          `json:"hook"`
	EmotionArc string          `json:"emotion_arc,omitempty"`
	Notes      string          `json:"notes,omitempty"` // Ghi nhớ tự do của Agent
	Contract   ChapterContract `json:"contract,omitempty"`
}

// ChapterContract là hợp đồng nghiệm thu chương do Writer và Editor chia sẻ.
// Nó định nghĩa các mục phải hoàn thành, các mục cấm vượt ranh và điểm chú ý đánh giá.
type ChapterContract struct {
	RequiredBeats    []string `json:"required_beats,omitempty"`    // Mục phải triển khai trong chương này
	ForbiddenMoves   []string `json:"forbidden_moves,omitempty"`   // Mục không được phép xảy ra trong chương này
	ContinuityChecks []string `json:"continuity_checks,omitempty"` // Điểm liên tục cần kiểm tra đặc biệt trong chương này
	EvaluationFocus  []string `json:"evaluation_focus,omitempty"`  // Điểm Editor cần kiểm tra trọng tâm
	EmotionTarget    string   `json:"emotion_target,omitempty"`    // Tùy chọn: cảm xúc chính muốn độc giả cảm nhận trong chương này
	PayoffPoints     []string `json:"payoff_points,omitempty"`     // Tùy chọn: điểm tình tiết/diễn biến muốn đáp ứng trong chương trọng điểm
	HookGoal         string   `json:"hook_goal,omitempty"`         // Tùy chọn: ham muốn đọc tiếp mà móc cuối chương muốn thúc đẩy
}

// ChapterSummary tóm tắt chương, dùng cho cửa sổ ngữ cảnh các chương sau.
type ChapterSummary struct {
	Chapter    int      `json:"chapter"`
	Summary    string   `json:"summary"`
	Characters []string `json:"characters"`
	KeyEvents  []string `json:"key_events"`
}

// ArcSummary tóm tắt cấp arc, do Editor tạo khi arc kết thúc.
type ArcSummary struct {
	Volume    int      `json:"volume"`
	Arc       int      `json:"arc"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// VolumeSummary tóm tắt cấp quyển, tạo khi quyển kết thúc.
type VolumeSummary struct {
	Volume    int      `json:"volume"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// CharacterSnapshot ảnh chụp trạng thái nhân vật, ghi lại ở ranh giới arc.
type CharacterSnapshot struct {
	Volume     int    `json:"volume"`
	Arc        int    `json:"arc"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Power      string `json:"power,omitempty"`
	Motivation string `json:"motivation"`
	Relations  string `json:"relations,omitempty"`
}

// OutlineFeedback phản hồi của Writer về dàn ý, tùy chọn khi cam kết chương.
type OutlineFeedback struct {
	Deviation  string `json:"deviation"`  // Mô tả sai lệch
	Suggestion string `json:"suggestion"` // Gợi ý điều chỉnh
}

// WritingStyleRules quy tắc viết trích từ các chương đã viết, do Editor tạo ở ranh giới arc.
// Thay thế đoạn văn gốc (style_anchors / voice_samples), dùng quy tắc thay vì chép nguyên văn.
type WritingStyleRules struct {
	Volume    int              `json:"volume"`
	Arc       int              `json:"arc"`
	Prose     []string         `json:"prose"`      // 3-5 quy tắc phong cách tường thuật, mỗi quy tắc ≤50 ký tự
	Dialogue  []CharacterVoice `json:"dialogue"`   // Quy tắc phong cách đối thoại nhân vật
	Taboos    []string         `json:"taboos"`     // Danh sách cấm kỵ
	UpdatedAt string           `json:"updated_at"` // Dấu thời gian ISO8601
}

// CharacterVoice quy tắc phong cách đối thoại của một nhân vật.
type CharacterVoice struct {
	Name  string   `json:"name"`
	Rules []string `json:"rules"` // 2-3 quy tắc đặc trưng ngôn ngữ, mỗi quy tắc ≤30 ký tự
}

// RelatedChapter chương liên quan được gợi ý đọc lại.
type RelatedChapter struct {
	Chapter int    `json:"chapter"`
	Reason  string `json:"reason"`
}

// RecallItem là thông tin dài hạn được gọi lại theo nhiệm vụ hiện tại.
// Nó không thay thế sản phẩm chính thức, chỉ phụ trách gọi lại một lượng nhỏ thông tin lịch sử thực sự liên quan đến vòng hiện tại để tiêm lại cho mô hình.
type RecallItem struct {
	Kind    string `json:"kind"`
	Key     string `json:"key,omitempty"`
	Chapter int    `json:"chapter,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// CommitResult là giá trị trả về có cấu trúc của công cụ commit_chapter.
// Chỉ chứa trường sự thật; "bước tiếp theo làm gì" do kênh Reminder tự sinh dựa trên Progress hiện tại.
type CommitResult struct {
	Chapter        int              `json:"chapter"`
	Committed      bool             `json:"committed"`
	WordCount      int              `json:"word_count"`
	NextChapter    int              `json:"next_chapter"`
	ReviewRequired bool             `json:"review_required"`
	ReviewReason   string           `json:"review_reason,omitempty"`
	HookType       string           `json:"hook_type,omitempty"`
	DominantStrand string           `json:"dominant_strand,omitempty"`
	Feedback       *OutlineFeedback `json:"feedback,omitempty"`
	// Tín hiệu phân tầng truyện dài
	ArcEnd         bool `json:"arc_end,omitempty"`
	VolumeEnd      bool `json:"volume_end,omitempty"`
	Volume         int  `json:"volume,omitempty"`
	Arc            int  `json:"arc,omitempty"`
	NeedsExpansion bool `json:"needs_expansion,omitempty"`  // Arc tiếp theo là khung, cần triển khai chương
	NeedsNewVolume bool `json:"needs_new_volume,omitempty"` // Cần Architect tạo quyển tiếp theo
	NextVolume     int  `json:"next_volume,omitempty"`      // Số thứ tự arc/quyển tiếp theo
	NextArc        int  `json:"next_arc,omitempty"`         // Số thứ tự arc tiếp theo
	// Sự thật trạng thái hoàn thành: sau lần commit này cuốn sách đã hoàn thành chưa
	BookComplete bool `json:"book_complete,omitempty"`
	// Ảnh chụp Progress.Flow hiện tại (writing / reviewing / rewriting / polishing)
	Flow string `json:"flow,omitempty"`
}
