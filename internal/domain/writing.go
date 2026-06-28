package domain

// ChapterPlan chương写作构思，Writer 自主生成.
// không再强制cảnh拆分，Agent 自己决定如何组织内容.
type ChapterPlan struct {
	Chapter    int             `json:"chapter"`
	Title      string          `json:"title"`
	Goal       string          `json:"goal"`
	Conflict   string          `json:"conflict"`
	Hook       string          `json:"hook"`
	EmotionArc string          `json:"emotion_arc,omitempty"`
	Notes      string          `json:"notes,omitempty"` // Agent 自由备忘
	Contract   ChapterContract `json:"contract,omitempty"`
}

// ChapterContract 是 Writer 和 Editor 共享chương验收契约.
// 它定义本章phảihoàn thành推进项,禁止越界项以及xem xét关注点.
type ChapterContract struct {
	RequiredBeats    []string `json:"required_beats,omitempty"`    // 本章phải落地推进项
	ForbiddenMoves   []string `json:"forbidden_moves,omitempty"`   // 本章明确không能发生推进
	ContinuityChecks []string `json:"continuity_checks,omitempty"` // 本章需特别核对连续性点
	EvaluationFocus  []string `json:"evaluation_focus,omitempty"`  // Editor cần重点kiểm tra点
	EmotionTarget    string   `json:"emotion_target,omitempty"`    // 可选:本章希望读者主要感受到情绪
	PayoffPoints     []string `json:"payoff_points,omitempty"`     // 可选:关键章希望回应情节点/兑现点
	HookGoal         string   `json:"hook_goal,omitempty"`         // 可选:章末钩子希望驱动追读欲望
}

// ChapterSummary chươngtóm tắt，供tiếp theochương上下文窗口使用.
type ChapterSummary struct {
	Chapter    int      `json:"chapter"`
	Summary    string   `json:"summary"`
	Characters []string `json:"characters"`
	KeyEvents  []string `json:"key_events"`
}

// ArcSummary 弧级tóm tắt，弧kết thúc时由 Editor 生成.
type ArcSummary struct {
	Volume    int      `json:"volume"`
	Arc       int      `json:"arc"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// VolumeSummary 卷级tóm tắt，卷kết thúc时生成.
type VolumeSummary struct {
	Volume    int      `json:"volume"`
	Title     string   `json:"title"`
	Summary   string   `json:"summary"`
	KeyEvents []string `json:"key_events"`
}

// CharacterSnapshot nhân vậttrạng thái快照，弧边界时ghi chép.
type CharacterSnapshot struct {
	Volume     int    `json:"volume"`
	Arc        int    `json:"arc"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Power      string `json:"power,omitempty"`
	Motivation string `json:"motivation"`
	Relations  string `json:"relations,omitempty"`
}

// OutlineFeedback Writer 对đại cương反馈，nộpchương时可选.
type OutlineFeedback struct {
	Deviation  string `json:"deviation"`  // 偏离mô tả
	Suggestion string `json:"suggestion"` // 调整建议
}

// WritingStyleRules từđã写chươngtrong提炼写作规则，弧边界时由 Editor 生成.
// 取代原文片段（style_anchors / voice_samples），用规则替代搬运原文.
type WritingStyleRules struct {
	Volume    int              `json:"volume"`
	Arc       int              `json:"arc"`
	Prose     []string         `json:"prose"`      // 3-5 条叙述风格规则，每条 ≤50 字
	Dialogue  []CharacterVoice `json:"dialogue"`   // nhân vậthội thoại风格规则
	Taboos    []string         `json:"taboos"`     // 禁忌清单
	UpdatedAt string           `json:"updated_at"` // ISO8601 时间戳
}

// CharacterVoice 单个nhân vậthội thoại风格规则.
type CharacterVoice struct {
	Name  string   `json:"name"`
	Rules []string `json:"rules"` // 2-3 条语言特征规则，每条 ≤30 字
}

// RelatedChapter đề xuất回读相关chương.
type RelatedChapter struct {
	Chapter int    `json:"chapter"`
	Reason  string `json:"reason"`
}

// RecallItem 是按hiện tại任务选择性召回长期信息.
// 它không替代正式工件，只负责把hiện tại轮真正相关少量历史信息回注给model.
type RecallItem struct {
	Kind    string `json:"kind"`
	Key     string `json:"key,omitempty"`
	Chapter int    `json:"chapter,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Summary string `json:"summary,omitempty"`
}

// CommitResult 是 commit_chapter công cụcấu trúc化trả về值.
// 只chứa事实字段;"下一步做什么"由 Reminder 通道基于hiện tại Progress 自行生成.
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
	// 长篇分层tín hiệu
	ArcEnd         bool `json:"arc_end,omitempty"`
	VolumeEnd      bool `json:"volume_end,omitempty"`
	Volume         int  `json:"volume,omitempty"`
	Arc            int  `json:"arc,omitempty"`
	NeedsExpansion bool `json:"needs_expansion,omitempty"`  // 下一弧是骨架，cần展开chương
	NeedsNewVolume bool `json:"needs_new_volume,omitempty"` // cần Architect tạo下一卷
	NextVolume     int  `json:"next_volume,omitempty"`      // 下一弧/卷序号
	NextArc        int  `json:"next_arc,omitempty"`         // 下一弧序号
	// hoàn thành态事实:本次 commit sau是否整本书đãhoàn thành
	BookComplete bool `json:"book_complete,omitempty"`
	// hiện tại Progress.Flow 快照（writing / reviewing / rewriting / polishing）
	Flow string `json:"flow,omitempty"`
}
