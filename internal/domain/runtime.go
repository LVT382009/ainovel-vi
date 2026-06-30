package domain

import "strings"

// Phase 表示tiểu thuyếtsáng tácphễu.
type Phase string

const (
	PhaseInit Phase = "init"
	PhasePremise Phase = "premise"
	PhaseOutline Phase = "outline"
	PhaseWriting Phase = "writing"
	PhaseComplete Phase = "complete"
)

// FlowState hiện tại活动quy trìnhkiểu，用于 checkpoint khôi phục.
type FlowState string

const (
	FlowWriting FlowState = "writing"
	FlowReviewing FlowState = "reviewing"
	FlowRewriting FlowState = "rewriting"
	FlowPolishing FlowState = "polishing"
	FlowSteering FlowState = "steering"
)

// PlanningTier 表示tác phẩm规划độ dàicấp.
type PlanningTier string

const (
	PlanningTierShort PlanningTier = "short"
	PlanningTierMid PlanningTier = "mid"
	PlanningTierLong PlanningTier = "long"
)

// Progress tiến độtheo dõi，bền化到 meta/progress.json.
type Progress struct {
	NovelName string `json:"novel_name"`
	Phase Phase `json:"phase"`
	CurrentChapter int `json:"current_chapter"`
	TotalChapters int `json:"total_chapters"`
	CompletedChapters []int `json:"completed_chapters"`
	TotalWordCount int `json:"total_word_count"`
	ChapterWordCounts map[int]int `json:"chapter_word_counts,omitempty"` // 每章字数，ủng hộ重写时修正总字数
	InProgressChapter int `json:"in_progress_chapter,omitempty"` // 正在写作chương(cảnh级khôi phục)
	CompletedScenes []int `json:"completed_scenes,omitempty"` // hiện tạichươngđãhoàn thànhcảnhmã số
	Flow FlowState `json:"flow,omitempty"` // hiện tạiquy trình
	PendingRewrites []int `json:"pending_rewrites,omitempty"` // 待重写chươnghàng đợi
	RewriteReason string `json:"rewrite_reason,omitempty"` // 重写nguyên nhân
	StrandHistory []string `json:"strand_history,omitempty"` // 按chươngthứ tựghi chép dominant_strand
	HookHistory []string `json:"hook_history,omitempty"` // 按chươngthứ tựghi chép hook_type
	// 长篇分层theo dõi(仅长篇mô hình使用，短篇/trong篇为零值)
	CurrentVolume int `json:"current_volume,omitempty"`
	CurrentArc int `json:"current_arc,omitempty"`
	Layered bool `json:"layered,omitempty"`
	// ReopenedFromComplete đánh dấu本书是经 reopen từ完结态重开vào返工.返工只改đã有章,
	// không增减cấu trúc，nên排空sau应按"cấu trúcđầy đủ即重新完结"放行(避免终tập末tiềm ẩnđược返工扰动sau卡在
	// writing → vượt biêntiếp viết死vòng lặp);chiều thuận写作không置此đánh dấu，完结判定保持线索收束保守语义.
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

// ExtractNovelNameFromPremise từ premise 第一行 `# 书名`(可带包裹)trích xuất书名.
// model偶尔会照抄gợi ý词里占位符而非tạo真名，这些值视同chưatrích xuấttrả về空，
// 交由tầng trênphòng hờ(UI hiển"chưa定书名")，避免giao diệntrực tiếphiển"书名"二字.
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
			return "" // gợi ý词占位符，非thật书名
		}
		return name
	}
	return ""
}

// ContextProfile ngữ cảnhtảichiến lược，根据总chương数自适应.
type ContextProfile struct {
	SummaryWindow int // tải最近 N 章tóm tắt
	TimelineWindow int // tải最近 N 章dòng thời gian
	Layered bool // true = 启用分层tóm tắttải(tậptóm tắt+chuỗitóm tắt+章tóm tắt)
}

// MemoryPolicy 表示đang chạy时共享记忆使用chiến lược.
// 它既用于ngữ cảnhxuất，也用于宿主层 handoff / reminder quyết định.
type MemoryPolicy struct {
	Mode string `json:"mode,omitempty"`
	SummaryWindow int `json:"summary_window,omitempty"`
	TimelineWindow int `json:"timeline_window,omitempty"`
	LayeredSummaries bool `json:"layered_summaries,omitempty"`
	SummaryStrategy string `json:"summary_strategy,omitempty"`
	WorkingRefresh string `json:"working_refresh,omitempty"`
	EpisodicRefresh string `json:"episodic_refresh,omitempty"`
	PlanningRefresh string `json:"planning_refresh,omitempty"`
	FoundationRefresh string `json:"foundation_refresh,omitempty"`
	PlanningFocus string `json:"planning_focus,omitempty"`
	FoundationFocus string `json:"foundation_focus,omitempty"`
	PreviousTailChars int `json:"previous_tail_chars,omitempty"`
	ChapterPlanEnabled bool `json:"chapter_plan_enabled,omitempty"`
	RelatedLookup bool `json:"related_chapter_lookup,omitempty"`
	CurrentOutlineBound bool `json:"current_outline_bound,omitempty"`
	TotalChapters int `json:"total_chapters,omitempty"`
	HandoffPreferred bool `json:"handoff_preferred,omitempty"`
	ReadOnlyThreshold int `json:"read_only_threshold,omitempty"`
}

// NewContextProfile 根据总chương数计算ngữ cảnhchiến lược.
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

// NewChapterMemoryPolicy 根据tiến độvớingữ cảnhchiến lượctạochươngđang chạy时记忆chiến lược.
func NewChapterMemoryPolicy(progress *Progress, profile ContextProfile, currentOutlineBound bool) MemoryPolicy {
	policy := MemoryPolicy{
		Mode: "chapter",
		SummaryWindow: profile.SummaryWindow,
		TimelineWindow: profile.TimelineWindow,
		LayeredSummaries: profile.Layered,
		WorkingRefresh: "每次按chươngtải时làm mới",
		EpisodicRefresh: "随chươngnộp,评审和长篇trạng tháithay đổilàm mới",
		PreviousTailChars: 800,
		ChapterPlanEnabled: true,
		CurrentOutlineBound: currentOutlineBound,
		ReadOnlyThreshold: 5,
	}
	if profile.Layered {
		policy.SummaryStrategy = "tậptóm tắt+chuỗitóm tắt+最近chươngtóm tắt"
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

// NewArchitectMemoryPolicy trả về规划phễu使用记忆chiến lược.
func NewArchitectMemoryPolicy() MemoryPolicy {
	return MemoryPolicy{
		Mode: "architect",
		PlanningRefresh: "tậpchuỗicấu trúc,hướng dẫn针或tóm tắtcập nhật时làm mới",
		FoundationRefresh: "nhân vật,tiềm ẩn,设定thay đổi时làm mới",
		PlanningFocus: "分层đại cương,hướng dẫn针,tậptóm tắt",
		FoundationFocus: "nhân vật设定,nhân vậtảnh chụp nhanh,tiềm ẩn台账",
		HandoffPreferred: true,
		ChapterPlanEnabled: false,
		ReadOnlyThreshold: 4,
	}
}

// RunMeta đang chạy元信息，bền化到 meta/run.json.
type RunMeta struct {
	StartedAt string `json:"started_at"`
	Provider string `json:"provider,omitempty"`
	Style string `json:"style"`
	Model string `json:"model"`
	PlanningTier PlanningTier `json:"planning_tier,omitempty"`
	SteerHistory []SteerEntry `json:"steer_history,omitempty"`
	PendingSteer string `json:"pending_steer,omitempty"` // chưahoàn thành Steer 指令，trong断khôi phục时重新注入
}

// SteerEntry 用户干预ghi chép.
type SteerEntry struct {
	Input string `json:"input"`
	Timestamp string `json:"timestamp"`
}

// UserDirective 用户下达长效sáng tác要求，跨chươngliên tục生效.
// bền化到 meta/user_directives.json，由 novel_context 注入
// working_memory.user_directives 供所有子đại diệntuân thủ.
//
// Chapter/TotalChapters 是下达时tiến độảnh chụp nhanh:让指令有minh bạch生效điểm đầu(không追溯
// 之trướcchương)，也让误存相对式指令(如"thêm10章")可đượcđọc方判定为đã满足，
// 而không是每次重读都再thực thi一次.
type UserDirective struct {
	Text string `json:"text"`
	Chapter int `json:"chapter"` // 下达时写作tiến độ
	TotalChapters int `json:"total_chapters"` // 下达时规划总章数
	CreatedAt string `json:"created_at"` // RFC3339
}
