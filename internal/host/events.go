package host

import (
	"strings"
	"time"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

// Event là sự kiện có cấu trúc mà TUI tiêu thụ.
//
// Đối với hai loại sự kiện gọi TOOL / DISPATCH, cùng một lần gọi chia sẻ một ID:
// Khi bắt đầu, gửi trước sự kiện có FinishedAt bằng giá trị không (TUI renders như "đang tiến hành");
// Khi kết thúc, gửi thêm một sự kiện cùng ID, điền FinishedAt + Duration (+ Failed),
// TUI định vị theo ID để cập nhật ngay tại dòng cũ, tránh dư thừa "một dòng bắt đầu, một dòng hoàn thành".
//
// Các sự kiện không thuộc loại gọi như SYSTEM / ERROR / CONTEXT có ID rỗng, mỗi mục được nối thêm độc lập.
type Event struct {
	ID         string    // Bắt đầu/kết thúc của cùng một lần gọi chia sẻ; sự kiện không gọi để trống
	Time       time.Time // Thời điểm phát lần đầu (thời điểm bắt đầu)
	FinishedAt time.Time // Giá trị không = đang tiến hành; giá trị khác không = đã hoàn thành
	Failed     bool      // Đã hoàn thành nhưng thất bại (chỉ có nghĩa ở trạng thái hoàn thành)
	Category   string    // DISPATCH / TOOL / SYSTEM / REVIEW / CHECK / ERROR / CONTEXT
	Agent      string    // Agent sinh ra sự kiện
	Summary    string
	Detail     string        // Văn bản đầy đủ, ghi vào log không cắt bớt, dùng để điều tra; nếu trống thì dùng lại Summary. UI chỉ đọc Summary
	Kind       string        // Phân loại lỗi (ví dụ stream_idle), xuất theo log để lọc/cảnh báo; nếu trống thì không xuất
	Level      string        // info / warn / error / success
	Depth      int           // 0 = tầng dieu phoi, 1 = tầng sub-agent
	Duration   time.Duration // Thời gian thực thi khi hoàn thành
}

// Running trả về sự kiện có đang tiến hành hay không.
// Chỉ sự kiện loại gọi (TOOL / DISPATCH có ID) mới có thể đang tiến hành; các loại khác luôn trả về false.
func (e Event) Running() bool {
	return e.ID != "" && e.FinishedAt.IsZero()
}

// UISnapshot là ảnh chụp trạng thái tổng hợp mà TUI cần để render.
type UISnapshot struct {
	Provider           string
	NovelName          string
	ModelName          string
	ModelContextWindow int // Cửa sổ ngữ cảnh của mô hình mặc định hiện tại (phân tích theo thời gian thực khi chuyển /model)
	Style              string
	RuntimeState       string // idle / running / pausing / paused / completed
	StatusLabel        string
	Phase              string
	Flow               string
	CurrentChapter     int
	TotalChapters      int
	CompletedCount     int
	TotalWordCount     int
	InProgressChapter  int
	PendingRewrites    []int
	RewriteReason      string
	PendingSteer       string
	RecoveryLabel      string
	IsRunning          bool
	Agents             []AgentSnapshot

	// Ngữ cảnh
	ContextTokens         int
	ContextWindow         int
	ContextPercent        float64
	ContextScope          string
	ContextStrategy       string
	ContextActiveMessages int
	ContextSummaryCount   int
	ContextCompactedCount int
	ContextKeptCount      int

	// Lượng tiêu hao tích lũy (toàn bộ phiên, qua tất cả agent và chuyển đổi mô hình)
	TotalInputTokens      int
	TotalOutputTokens     int
	TotalCacheReadTokens  int
	TotalCacheWriteTokens int
	TotalCostUSD          float64
	TotalSavedUSD         float64 // USD tiết kiệm được nhờ CacheRead trúng (so với tính phí đầu vào không lưu đệm toàn bộ)
	BudgetLimitUSD        float64 // Giới hạn ngân sách (config budget.book_usd); 0 = chưa kích hoạt

	// Chẩn đoán bộ nhớ đệm
	OverallCacheCapable    bool // Ít nhất một role đã chạy mô hình hỗ trợ prompt cache (phân biệt "chưa kích hoạt" và "0% trúng")
	OverallRecentCacheRead int  // Tổng cacheRead của sliding window N lần gần nhất
	OverallRecentInput     int  // Tổng input của sliding window N lần gần nhất
	OverallRecentSamples   int  // Số mẫu trong sliding window (≤ recentSampleCap)

	// MissingAssistantUsage > 0 thường có nghĩa là upstream streaming
	// không gửi final usage chunk theo giao thức OpenAI stream_options.include_usage
	// (phổ biến với proxy tự xây), khiến UsageTracker không nhận được
	// bất kỳ dữ liệu tích lũy nào. UI dựa vào đó để chỉ rõ người dùng kiểm tra backend,
	// đừng để người dùng nhầm tưởng module cache bản thân bị hỏng.
	MissingAssistantUsage int

	// Bộ nhớ đệm theo chiều per-role, sắp xếp giảm dần theo CacheRead, đã lọc role không tiêu thụ token
	CachePerAgent []AgentCacheStat
	CachePerModel []AgentCacheStat

	// Thiết lập cơ bản
	Premise          string
	Outline          []OutlineSnapshot
	Characters       []string
	SupportingCount  int      // Tổng số nhân vật phụ trong danh sách phối vai
	RecentSupporting []string // Nhân vật phụ hoạt động gần đây (tối đa 5, sắp xếp giảm dần theo LastSeenChapter)
	Layered          bool
	CurrentVolumeArc string
	NextVolumeTitle  string
	CompassDirection string
	CompassScale     string

	// Chi tiết
	LastCommitSummary  string
	LastReviewSummary  string
	LastCheckpointName string
	RecentSummaries    []string
}

// OutlineSnapshot là tóm tắt hiển thị của mục đại cương.
type OutlineSnapshot struct {
	Chapter   int
	Title     string
	CoreEvent string
}

// AgentSnapshot là hình chiếu hiển thị trạng thái của Agent.
type AgentSnapshot struct {
	Name      string
	State     string
	TaskID    string
	TaskKind  string
	Summary   string
	Tool      string
	Turn      int
	Context   AgentContextSnapshot
	UpdatedAt time.Time
}

// AgentCacheStat là số liệu trúng cache tích lũy của một agent (chiếu lên cột trái).
// HitRate = CacheRead / Input; Input ở tầng litellm đã thống nhất theo ngữ nghĩa "bao gồm CacheRead".
//
// CacheCapable dùng để phân biệt hai loại 0% trúng:
//   - true  → mô hình hỗ trợ prompt cache, 0% là do thiết kế prompt kém hoặc tiền tố không ổn định, cần tối ưu
//   - false → mô hình/provider không hỗ trợ prompt cache, 0% là dự kiến, không cần kiểm tra
//
// Recent* là dữ liệu trúng của sliding window (N lần gọi gần nhất), so với tích lũy có thể nhận diện "kéo xuống giai đoạn đầu" vs "trúng thấp trạng thái ổn định".
type AgentCacheStat struct {
	Role            string
	Model           string
	Input           int
	Output          int
	CacheRead       int
	CacheWrite      int
	Cost            float64
	Saved           float64
	CacheCapable    bool
	RecentCacheRead int
	RecentInput     int
	RecentSamples   int
}

// AgentContextSnapshot là tình hình sử dụng ngữ cảnh của Agent.
type AgentContextSnapshot struct {
	Tokens          int
	ContextWindow   int
	Percent         float64
	Scope           string
	Strategy        string
	ActiveMessages  int
	SummaryMessages int
	CompactedCount  int
	KeptCount       int
}

// CoCreateMessage là tin nhắn của hội thoại sáng tạo chung.
type CoCreateMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CoCreateReply là phản hồi LLM của hội thoại sáng tạo chung. Raw giữ nguyên văn bản bốn đoạn đầy đủ của mô hình,
// dùng để ghi ngược vào history để mô hình vòng sau thấy [DRAFT] của vòng trước, từ đó thực sự
// tích lũy cập nhật trên cơ bản đã có (chỉ có Message không chứa [DRAFT], sẽ khiến mô hình mỗi vòng tổng hợp lại từ hội thoại).
// Suggestions là gợi ý chủ động của AI "tiếp theo bạn có thể muốn nói", khi người dùng bí ý tưởng nhấn phím số để điền vào ô nhập một lần.
type CoCreateReply struct {
	Message     string
	Prompt      string
	Ready       bool
	Suggestions []string
	Raw         string
}

// ReplayDeltaText trích xuất văn bản stream có thể replay từ mục hàng đợi runtime.
func ReplayDeltaText(item domain.RuntimeQueueItem) string {
	if payload, ok := item.Payload.(map[string]any); ok {
		if text, ok := payload["delta"].(string); ok {
			return text
		}
	}
	return ""
}
