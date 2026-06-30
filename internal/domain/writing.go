package domain

// ChapterPlan chương写作xây dựng，Writer 自主tạo.
// không再cưỡng bứccảnh拆分，Agent 自己决定如何tổ chức内容.
type ChapterPlan struct {
	Chapter int `json:"chapter"`
	Title string `json:"title"`
	Goal string `json:"goal"`
	Conflict string `json:"conflict"`
	Hook string `json:"hook"`
	EmotionArc string `json:"emotion_arc,omitempty"`
	Notes string `json:"notes,omitempty"` // Agent tự do备忘
	Contract ChapterContract `json:"contract,omitempty"`
}

// ChapterContract 是 Writer 和 Editor 共享chươngnghiệm thukhế ước.
// 它định nghĩa本章phảihoàn thành推进项,禁止vượt biên项以及xem xétquan tâm点.
type ChapterContract struct {
	RequiredBeats []string `json:"required_beats,omitempty"` // 本章phải落地推进项
	ForbiddenMoves []string `json:"forbidden_moves,omitempty"` // 本章minh bạchkhông能发生推进
	ContinuityChecks []string `json:"continuity_checks,omitempty"` // 本章需特别核对liên tục性点
	EvaluationFocus []string `json:"evaluation_focus,omitempty"` // Editor cần重点kiểm tra点
	EmotionTarget string `json:"emotion_target,omitempty"` // tùy chọn:本章希望độc giảchính感受到情绪
	PayoffPoints []string `json:"payoff_points,omitempty"` // tùy chọn:th then chốt章希望回应情nút/兑现点
	HookGoal string `json:"hook_goal,omitempty"` // tùy chọn:章末móc nối希望驱动追读欲望
}

// ChapterSummary chươngtóm tắt，供tiếp theochươngngữ cảnh窗口使用.
type ChapterSummary struct {
	Chapter int `json:"chapter"`
	Summary string `json:"summary"`
	Characters []string `json:"characters"`
	KeyEvents []string `json:"key_events"`
}

// ArcSummary chuỗi级tóm tắt，chuỗikết thúc时由 Editor tạo.
type ArcSummary struct {
	Volume int `json:"volume"`
	Arc int `json:"arc"`
	Title string `json:"title"`
	Summary string `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// VolumeSummary tập级tóm tắt，tậpkết thúc时tạo.
type VolumeSummary struct {
	Volume int `json:"volume"`
	Title string `json:"title"`
	Summary string `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// CharacterSnapshot nhân vậttrạng tháiảnh chụp nhanh，chuỗibiên giới时ghi chép.
type CharacterSnapshot struct {
	Volume int `json:"volume"`
	Arc int `json:"arc"`
	Name string `json:"name"`
	Status string `json:"status"`
	Power string `json:"power,omitempty"`
	Motivation string `json:"motivation"`
	Relations string `json:"relations,omitempty"`
}

// OutlineFeedback Writer 对đại cươngphản hồi，nộpchương时tùy chọn.
type OutlineFeedback struct {
	Deviation string `json:"deviation"` // 偏离mô tả
	Suggestion string `json:"suggestion"` // điều chỉnhđề nghị
}

// WritingStyleRules từđã写chươngtrong提炼写作quy tắc，chuỗibiên giới时由 Editor tạo.
// 取代原文片đoạn(style_anchors / voice_samples)，用quy tắc替代vận chuyển原文.
type WritingStyleRules struct {
	Volume int `json:"volume"`
	Arc int `json:"arc"`
	Prose []string `json:"prose"` // 3-5 条kể lại风格quy tắc，每条 ≤50 字
	Dialogue []CharacterVoice `json:"dialogue"` // nhân vậthội thoại风格quy tắc
	Taboos []string `json:"taboos"` // 禁忌清单
	UpdatedAt string `json:"updated_at"` // ISO8601 dấu thời gian
}

// CharacterVoice 单个nhân vậthội thoại风格quy tắc.
type CharacterVoice struct {
	Name string `json:"name"`
	Rules []string `json:"rules"` // 2-3 条ngôn ngữđặc trưngquy tắc，每条 ≤30 字
}

// RelatedChapter đề xuất回读相关chương.
type RelatedChapter struct {
	Chapter int `json:"chapter"`
	Reason string `json:"reason"`
}

// RecallItem 是按hiện tạinhiệm vụchọn lọc性召回长期信息.
// 它không替代正式工件，只负责把hiện tại轮真正相关少量lịch sử信息回注给model.
type RecallItem struct {
	Kind string `json:"kind"`
	Key string `json:"key,omitempty"`
	Chapter int `json:"chapter,omitempty"`
	Reason string `json:"reason,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// CommitResult 是 commit_chapter công cụcấu trúc化trả về值.
// 只chứa事实trường;"下一步做什么"由 Reminder 通道基于hiện tại Progress 自行tạo.
type CommitResult struct {
	Chapter int `json:"chapter"`
	Committed bool `json:"committed"`
	WordCount int `json:"word_count"`
	NextChapter int `json:"next_chapter"`
	ReviewRequired bool `json:"review_required"`
	ReviewReason string `json:"review_reason,omitempty"`
	HookType string `json:"hook_type,omitempty"`
	DominantStrand string `json:"dominant_strand,omitempty"`
	Feedback *OutlineFeedback `json:"feedback,omitempty"`
	// 长篇分层tín hiệu
	ArcEnd bool `json:"arc_end,omitempty"`
	VolumeEnd bool `json:"volume_end,omitempty"`
	Volume int `json:"volume,omitempty"`
	Arc int `json:"arc,omitempty"`
	NeedsExpansion bool `json:"needs_expansion,omitempty"` // 下一chuỗi是骨架，cầnmởchương
	NeedsNewVolume bool `json:"needs_new_volume,omitempty"` // cần Architect tạo下一tập
	NextVolume int `json:"next_volume,omitempty"` // 下一chuỗi/tập序号
	NextArc int `json:"next_arc,omitempty"` // 下一chuỗi序号
	// hoàn thành态事实:本次 commit sau是否整本书đãhoàn thành
	BookComplete bool `json:"book_complete,omitempty"`
	// hiện tại Progress.Flow ảnh chụp nhanh(writing / reviewing / rewriting / polishing)
	Flow string `json:"flow,omitempty"`
}
