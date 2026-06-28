package domain

import "strings"

// Phase biểu thị giai đoạn sáng tác tiểu thuyết.
type Phase string

const (
	PhaseInit     Phase = "init"
	PhasePremise  Phase = "premise"
	PhaseOutline  Phase = "outline"
	PhaseWriting  Phase = "writing"
	PhaseComplete Phase = "complete"
)

// FlowState loại quy trình đang hoạt động, dùng để khôi phục checkpoint.
type FlowState string

const (
	FlowWriting   FlowState = "writing"
	FlowReviewing FlowState = "reviewing"
	FlowRewriting FlowState = "rewriting"
	FlowPolishing FlowState = "polishing"
	FlowSteering  FlowState = "steering"
)

// PlanningTier biểu thị cấp độ độ dài quy hoạch tác phẩm.
type PlanningTier string

const (
	PlanningTierShort PlanningTier = "short"
	PlanningTierMid   PlanningTier = "mid"
	PlanningTierLong  PlanningTier = "long"
)

// Progress theo dõi tiến độ, lưu trữ vào meta/progress.json.
type Progress struct {
	NovelName         string      `json:"novel_name"`
	Phase             Phase       `json:"phase"`
	CurrentChapter    int         `json:"current_chapter"`
	TotalChapters     int         `json:"total_chapters"`
	CompletedChapters []int       `json:"completed_chapters"`
	TotalWordCount    int         `json:"total_word_count"`
	ChapterWordCounts map[int]int `json:"chapter_word_counts,omitempty"` // Số từ mỗi chương, hỗ trợ sửa tổng từ khi viết lại
	InProgressChapter int         `json:"in_progress_chapter,omitempty"` // Chương đang viết (khôi phục cấp cảnh)
	CompletedScenes   []int       `json:"completed_scenes,omitempty"`    // Số cảnh đã hoàn thành của chương hiện tại
	Flow              FlowState   `json:"flow,omitempty"`                // Quy trình hiện tại
	PendingRewrites   []int       `json:"pending_rewrites,omitempty"`    // Hàng đợi chương cần viết lại
	RewriteReason     string      `json:"rewrite_reason,omitempty"`      // Lý do viết lại
	StrandHistory     []string    `json:"strand_history,omitempty"`      // Ghi lại dominant_strand theo thứ tự chương
	HookHistory       []string    `json:"hook_history,omitempty"`        // Ghi lại hook_type theo thứ tự chương
	// Theo dõi phân tầng truyện dài (chỉ dùng chế độ truyện dài, truyện ngắn/trung bình là giá trị 0)
	CurrentVolume int  `json:"current_volume,omitempty"`
	CurrentArc    int  `json:"current_arc,omitempty"`
	Layered       bool `json:"layered,omitempty"`
	// ReopenedFromComplete đánh dấu cuốn sách này đã được reopen từ trạng thái hoàn kết để vào lại làm lại.
	// Làm lại chỉ sửa chương hiện có, không thêm bớt cấu trúc, nên sau khi rỗng hàng đợi
	// nên theo "cấu trúc hoàn chỉnh tức hoàn kết lại" thông qua (tránh tiền oán cuối quyển bị
	// làm lại quấy rối rồi kẹt trong writing → vòng lặp viết tiếp vượt giới hạn);
	// viết xuôi không đặt cờ này, xác định hoàn kết giữ ngữ nghĩa thận trọng của thu gom manh mối.
	ReopenedFromComplete bool `json:"reopened_from_complete,omitempty"`
}

// IsResumable xác định có thể khôi phục từ điểm gián đoạn không.
func (p *Progress) IsResumable() bool {
	return p.Phase == PhaseWriting && p.CurrentChapter > 0
}

// NextChapter trả về số chương tiếp theo cần viết.
func (p *Progress) NextChapter() int {
	return p.LatestCompleted() + 1
}

// LatestCompleted trả về số chương hoàn thành lớn nhất; trả về 0 nếu chưa có chương hoàn thành.
func (p *Progress) LatestCompleted() int {
	max := 0
	for _, ch := range p.CompletedChapters {
		if ch > max {
			max = ch
		}
	}
	return max
}

// ExtractNovelNameFromPremise từ dòng đầu tiên premise `# Tên sách` (có thể bọc trong 《》) trích tên sách.
// Đôi khi mô hình sao chép giữ chỗ trong prompt thay vì tạo tên thật, các giá trị này được xem như chưa trích trả về rỗng,
// giao cho tầng trên xử lý dự phòng (UI hiển thị "Chưa định tên sách"), tránh giao diện trực tiếp hiển thị chữ "Tên sách".
func ExtractNovelNameFromPremise(premise string) string {
	for raw := range strings.SplitSeq(strings.ReplaceAll(premise, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if !strings.HasPrefix(line, "# ") {
			return ""
		}
		name := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "# ")), "《》«»\"")
		switch name {
		case "Tên sách", "Tên sách thật", "Tên sách mẫu":
			return "" // Giữ chỗ prompt, không phải tên sách thật
		}
		return name
	}
	return ""
}

// ContextProfile chiến lược tải ngữ cảnh, tự thích ứng theo tổng số chương.
type ContextProfile struct {
	SummaryWindow  int  // Tải tóm tắt N chương gần nhất
	TimelineWindow int  // Tải dòng thời gian N chương gần nhất
	Layered        bool // true = bật tải tóm tắt phân tầng (tóm tắt quyển + tóm tắt arc + tóm tắt chương)
}

// MemoryPolicy biểu thị chiến lược sử dụng trí nhớ chia sẻ lúc chạy.
// Nó vừa dùng cho xuất ngữ cảnh, vừa dùng cho quyết định handoff / reminder ở tầng host.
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

// NewContextProfile tính chiến lược ngữ cảnh theo tổng số chương.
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

// NewChapterMemoryPolicy sinh chiến lược trí nhớ chạy chương theo tiến độ và chiến lược ngữ cảnh.
func NewChapterMemoryPolicy(progress *Progress, profile ContextProfile, currentOutlineBound bool) MemoryPolicy {
	policy := MemoryPolicy{
		Mode:                "chapter",
		SummaryWindow:       profile.SummaryWindow,
		TimelineWindow:      profile.TimelineWindow,
		LayeredSummaries:    profile.Layered,
		WorkingRefresh:      "Làm mới mỗi lần tải theo chương",
		EpisodicRefresh:     "Làm mới khi cam kết chương, đánh giá và thay đổi trạng thái truyện dài",
		PreviousTailChars:   800,
		ChapterPlanEnabled:  true,
		CurrentOutlineBound: currentOutlineBound,
		ReadOnlyThreshold:   5,
	}
	if profile.Layered {
		policy.SummaryStrategy = "Tóm tắt quyển+tóm tắt arc+tóm tắt chương gần nhất"
	} else {
		policy.SummaryStrategy = "Tóm tắt chương gần nhất"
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

// NewArchitectMemoryPolicy trả về chiến lược trí nhớ dùng ở giai đoạn quy hoạch.
func NewArchitectMemoryPolicy() MemoryPolicy {
	return MemoryPolicy{
		Mode:               "architect",
		PlanningRefresh:    "Làm mới khi cấu trúc quyển/arc, la bàn hoặc tóm tắt cập nhật",
		FoundationRefresh:  "Làm mới khi nhân vật, tiền oán, cài đặt thay đổi",
		PlanningFocus:      "Dàn ý phân tầng, la bàn, tóm tắt quyển",
		FoundationFocus:    "Cài đặt nhân vật, ảnh chụp nhân vật, sổ tiền oán",
		HandoffPreferred:   true,
		ChapterPlanEnabled: false,
		ReadOnlyThreshold:  4,
	}
}

// RunMeta thông tin meta chạy, lưu trữ vào meta/run.json.
type RunMeta struct {
	StartedAt    string       `json:"started_at"`
	Provider     string       `json:"provider,omitempty"`
	Style        string       `json:"style"`
	Model        string       `json:"model"`
	PlanningTier PlanningTier `json:"planning_tier,omitempty"`
	SteerHistory []SteerEntry `json:"steer_history,omitempty"`
	PendingSteer string       `json:"pending_steer,omitempty"` // Lệnh Steer chưa hoàn thành, tiêm lại khi khôi phục gián đoạn
}

// SteerEntry bản ghi can thiệp của người dùng.
type SteerEntry struct {
	Input     string `json:"input"`
	Timestamp string `json:"timestamp"`
}

// UserDirective yêu cầu sáng tác dài hạn do người dùng ban hành, có hiệu lực xuyên các chương.
// Lưu trữ vào meta/user_directives.json, do novel_context tiêm vào
// working_memory.user_directives để tất cả tiểu tác tử tuân thủ.
//
// Chapter/TotalChapters là ảnh chụp tiến độ lúc ban hành: giúp chỉ lệnh có điểm bắt đầu hiệu lực rõ ràng
// (không hồi tố chương trước), cũng giúp chỉ lệnh tương đối lưu nhầm (như "tăng 10 chương")
// có thể bị phía đọc xác định là đã đáp ứng, thay vì mỗi lần đọc lại lại thực thi thêm lần.
type UserDirective struct {
	Text          string `json:"text"`
	Chapter       int    `json:"chapter"`        // Tiến độ viết lúc ban hành
	TotalChapters int    `json:"total_chapters"` // Tổng số chương quy hoạch lúc ban hành
	CreatedAt     string `json:"created_at"`     // RFC3339
}
