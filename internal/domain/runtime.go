package domain

import "strings"

// Phase 表示小说创作阶段.
type Phase string

const (
	PhaseInit     Phase = "init"
	PhasePremise  Phase = "premise"
	PhaseOutline  Phase = "outline"
	PhaseWriting  Phase = "writing"
	PhaseComplete Phase = "complete"
)

// FlowState hiện tại活动流程kiểu，用于 checkpoint khôi phục.
type FlowState string

const (
	FlowWriting   FlowState = "writing"
	FlowReviewing FlowState = "reviewing"
	FlowRewriting FlowState = "rewriting"
	FlowPolishing FlowState = "polishing"
	FlowSteering  FlowState = "steering"
)

// PlanningTier 表示作品规划长度级别.
type PlanningTier string

const (
	PlanningTierShort PlanningTier = "short"
	PlanningTierMid   PlanningTier = "mid"
	PlanningTierLong  PlanningTier = "long"
)

// Progress 进度追踪，持久化到 meta/progress.json.
type Progress struct {
	NovelName         string      `json:"novel_name"`
	Phase             Phase       `json:"phase"`
	CurrentChapter    int         `json:"current_chapter"`
	TotalChapters     int         `json:"total_chapters"`
	CompletedChapters []int       `json:"completed_chapters"`
	TotalWordCount    int         `json:"total_word_count"`
	ChapterWordCounts map[int]int `json:"chapter_word_counts,omitempty"` // 每章字数，支持重写时修正总字数
	InProgressChapter int         `json:"in_progress_chapter,omitempty"` // 正在写作chương（cảnh级khôi phục）
	CompletedScenes   []int       `json:"completed_scenes,omitempty"`    // hiện tạichươngđãhoàn thànhcảnh编号
	Flow              FlowState   `json:"flow,omitempty"`                // hiện tại流程
	PendingRewrites   []int       `json:"pending_rewrites,omitempty"`    // 待重写chươnghàng đợi
	RewriteReason     string      `json:"rewrite_reason,omitempty"`      // 重写原因
	StrandHistory     []string    `json:"strand_history,omitempty"`      // 按chương顺序ghi chép dominant_strand
	HookHistory       []string    `json:"hook_history,omitempty"`        // 按chương顺序ghi chép hook_type
	// 长篇分层追踪（仅长篇模式使用，短篇/trong篇为零值）
	CurrentVolume int  `json:"current_volume,omitempty"`
	CurrentArc    int  `json:"current_arc,omitempty"`
	Layered       bool `json:"layered,omitempty"`
	// ReopenedFromComplete 标记本书是经 reopen từ完结态重开进入返工.返工只改đã有章,
	// không增减cấu trúc，nên排空sau应按"cấu trúc完整即重新完结"放行（避免终卷末tiềm ẩnđược返工扰动sau卡在
	// writing → 越界续写死vòng lặp）;正向写作không置此标记，完结判定保持线索收束保守语义.
	ReopenedFromComplete bool `json:"reopened_from_complete,omitempty"`
}

// IsResumable 判断是否可以từ断点khôi phục.
func (p *Progress) IsResumable() bool {
	return p.Phase == PhaseWriting && p.CurrentChapter > 0
}

// NextChapter trả về下一个要写chương号.
func (p *Progress) NextChapter() int {
	return p.LatestCompleted() + 1
}

// LatestCompleted trả về最大đãhoàn thànhchương号;không cóđãhoàn thànhchương时trả về 0.
func (p *Progress) LatestCompleted() int {
	max := 0
	for _, ch := range p.CompletedChapters {
		if ch > max {
			max = ch
		}
	}
	return max
}

// ExtractNovelNameFromPremise từ premise 第一行 `# 书名`（可带包裹）提取书名.
// model偶尔会照抄gợi ý词里占位符而非生成真名，这些值视同chưa提取trả về空，
// 交由上层phòng hờ（UI 显示"chưa定书名"），避免界面直接显示"书名"二字.
func ExtractNovelNameFromPremise(premise string) string {
	for raw := range strings.SplitSeq(strings.ReplaceAll(premise, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "# ") {
			return ""
		}
		name := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "# ")), "\"")
		switch name {
		case "书名", "实际书名", "示例书名":
			return "" // gợi ý词占位符，非真实书名
		}
		return name
	}
	return ""
}

// ContextProfile 上下文tải策略，根据总chương数自适应.
type ContextProfile struct {
	SummaryWindow  int  // tải最近 N 章tóm tắt
	TimelineWindow int  // tải最近 N 章时间线
	Layered        bool // true = 启用分层tóm tắttải（卷tóm tắt+弧tóm tắt+章tóm tắt）
}

// MemoryPolicy 表示运行时共享记忆使用策略.
// 它既用于上下文xuất，也用于宿主层 handoff / reminder 决策.
type MemoryPolicy struct {
	Mode                string `json:"mode,omitempty"`
	SummaryWindow       int    `json:"summary_window,omitempty"`
	TimelineWindow      int    `json:"timeline_window,omitempty"`
	LayeredSummaries    bool   `json:"layered_summaries,omitempty"`
	SummaryStrategy     string `json:"summary_strategy,omitempty"`
	WorkingRefresh      string `json:"working_refresh,omitempty"`
	EpisodicRefresh     string `json:"episodic_refresh,omitempty"`
	PlanningRefresh     string `json:"planning_refresh,omitempty"`
	FoundationRefresh   string `json:"foundation_refresh,omitempty"`
	PlanningFocus       string `json:"planning_focus,omitempty"`
	FoundationFocus     string `json:"foundation_focus,omitempty"`
	PreviousTailChars   int    `json:"previous_tail_chars,omitempty"`
	ChapterPlanEnabled  bool   `json:"chapter_plan_enabled,omitempty"`
	RelatedLookup       bool   `json:"related_chapter_lookup,omitempty"`
	CurrentOutlineBound bool   `json:"current_outline_bound,omitempty"`
	TotalChapters       int    `json:"total_chapters,omitempty"`
	HandoffPreferred    bool   `json:"handoff_preferred,omitempty"`
	ReadOnlyThreshold   int    `json:"read_only_threshold,omitempty"`
}

// NewContextProfile 根据总chương数计算上下文策略.
func NewContextProfile(totalChapters int) ContextProfile {
	switch {
	case totalChapters <= 15:
		return ContextProfile{SummaryWindow: 10, TimelineWindow: 10}
	case totalChapters <= 50:
		return ContextProfile{SummaryWindow: 5, TimelineWindow: 8}
	default:
		return ContextProfile{SummaryWindow: 3, TimelineWindow: 5, Layered: true}
	}
}

// NewChapterMemoryPolicy 根据进度với上下文策略生成chương运行时记忆策略.
func NewChapterMemoryPolicy(progress *Progress, profile ContextProfile, currentOutlineBound bool) MemoryPolicy {
	policy := MemoryPolicy{
		Mode:                "chapter",
		SummaryWindow:       profile.SummaryWindow,
		TimelineWindow:      profile.TimelineWindow,
		LayeredSummaries:    profile.Layered,
		WorkingRefresh:      "每次按chươngtải时刷新",
		EpisodicRefresh:     "随chươngnộp,评审和长篇trạng thái变更刷新",
		PreviousTailChars:   800,
		ChapterPlanEnabled:  true,
		CurrentOutlineBound: currentOutlineBound,
		ReadOnlyThreshold:   5,
	}
	if profile.Layered {
		policy.SummaryStrategy = "卷tóm tắt+弧tóm tắt+最近chươngtóm tắt"
	} else {
		policy.SummaryStrategy = "最近chươngtóm tắt"
	}
	if progress != nil {
		policy.TotalChapters = progress.TotalChapters
		if progress.TotalChapters > 30 {
			policy.RelatedLookup = true
		}
		if progress.Flow == FlowReviewing || progress.Flow == FlowRewriting || progress.Flow == FlowPolishing {
			policy.HandoffPreferred = true
		}
		if progress.Layered && len(progress.CompletedChapters) >= 6 {
			policy.HandoffPreferred = true
		}
		if len(progress.CompletedChapters) >= 12 {
			policy.HandoffPreferred = true
		}
		if progress.Layered && len(progress.CompletedChapters) >= 6 {
			policy.ReadOnlyThreshold = 4
		}
		if len(progress.CompletedChapters) >= 12 {
			policy.ReadOnlyThreshold = 4
		}
	}
	return policy
}

// NewArchitectMemoryPolicy trả về规划阶段使用记忆策略.
func NewArchitectMemoryPolicy() MemoryPolicy {
	return MemoryPolicy{
		Mode:               "architect",
		PlanningRefresh:    "卷弧cấu trúc,指南针或tóm tắtcập nhật时刷新",
		FoundationRefresh:  "nhân vật,tiềm ẩn,设定变更时刷新",
		PlanningFocus:      "分层đại cương,指南针,卷tóm tắt",
		FoundationFocus:    "nhân vật设定,nhân vật快照,tiềm ẩn台账",
		HandoffPreferred:   true,
		ChapterPlanEnabled: false,
		ReadOnlyThreshold:  4,
	}
}

// RunMeta 运行元信息，持久化到 meta/run.json.
type RunMeta struct {
	StartedAt    string       `json:"started_at"`
	Provider     string       `json:"provider,omitempty"`
	Style        string       `json:"style"`
	Model        string       `json:"model"`
	PlanningTier PlanningTier `json:"planning_tier,omitempty"`
	SteerHistory []SteerEntry `json:"steer_history,omitempty"`
	PendingSteer string       `json:"pending_steer,omitempty"` // chưahoàn thành Steer 指令，trong断khôi phục时重新注入
}

// SteerEntry 用户干预ghi chép.
type SteerEntry struct {
	Input     string `json:"input"`
	Timestamp string `json:"timestamp"`
}

// UserDirective 用户下达长效创作要求，跨chương持续生效.
// 持久化到 meta/user_directives.json，由 novel_context 注入
// working_memory.user_directives 供所有子代理遵守.
//
// Chapter/TotalChapters 是下达时进度快照:让指令有明确生效起点（không追溯
// 之trướcchương），也让误存相对式指令（如"增加10章"）可đượcđọc方判定为đã满足，
// 而không是每次重读都再thực thi一次.
type UserDirective struct {
	Text          string `json:"text"`
	Chapter       int    `json:"chapter"`        // 下达时写作进度
	TotalChapters int    `json:"total_chapters"` // 下达时规划总章数
	CreatedAt     string `json:"created_at"`     // RFC3339
}
