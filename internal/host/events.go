package host

import (
	"strings"
	"time"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// Event 是 TUI 消费cấu trúc化sự kiện.
//
// 对于 TOOL / DISPATCH 两类调用sự kiện，同一次调用bắt đầuvớikết thúc共用一个 ID:
// bắt đầu时先发 FinishedAt 为零值sự kiện（TUI 渲染为"进行trong"样式）;
// kết thúc时再发一条同 ID sự kiện，填入 FinishedAt + Duration（+ Failed），
// TUI 按 ID 定位原行原地cập nhật，避免"bắt đầu一行,hoàn thành又一行"冗余.
//
// SYSTEM / ERROR / CONTEXT 等非调用类sự kiện ID 为空，每条独立追加.
type Event struct {
	ID         string    // 同一次调用bắt đầu/kết thúc共用;非调用sự kiện为空
	Time       time.Time // 首次发出时间（bắt đầu时刻）
	FinishedAt time.Time // 零值 = 进行trong;非零 = đãhoàn thành
	Failed     bool      // đãhoàn thành但失败（仅hoàn thành态有意义）
	Category   string    // DISPATCH / TOOL / SYSTEM / REVIEW / CHECK / ERROR / CONTEXT
	Agent      string    // 产生sự kiện agent
	Summary    string
	Detail     string        // 完整文案，ghinhật kýkhông截断供排查;为空quay lại Summary.UI 只读 Summary
	Kind       string        // lỗi分类（如 stream_idle），随nhật kýxuất供lọc/告警;为空khôngxuất
	Level      string        // info / warn / error / success
	Depth      int           // 0 = coordinator 层, 1 = sub-agent 层
	Duration   time.Duration // hoàn thành时thực thi耗时
}

// Running trả vềsự kiện是否处于进行trong.
// 仅调用类sự kiện（有 ID  TOOL / DISPATCH）可能进行trong;其它kiểu总是trả về false.
func (e Event) Running() bool {
	return e.ID != "" && e.FinishedAt.IsZero()
}

// UISnapshot 是 TUI 渲染所需聚合trạng thái快照.
type UISnapshot struct {
	Provider           string
	NovelName          string
	ModelName          string
	ModelContextWindow int // hiện tạimặc địnhmodel上下文窗口（随 /model 切换实时解析）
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

	// 上下文
	ContextTokens         int
	ContextWindow         int
	ContextPercent        float64
	ContextScope          string
	ContextStrategy       string
	ContextActiveMessages int
	ContextSummaryCount   int
	ContextCompactedCount int
	ContextKeptCount      int

	// 累计用量（整个会话，跨所有 agent vớimodel切换）
	TotalInputTokens      int
	TotalOutputTokens     int
	TotalCacheReadTokens  int
	TotalCacheWriteTokens int
	TotalCostUSD          float64
	TotalSavedUSD         float64 // 因 CacheRead 命trong省下美元（相对全按非bộ đệmnhập价计费）
	BudgetLimitUSD        float64 // 预算上限（config budget.book_usd）;0 = chưa启用

	// bộ đệm诊断
	OverallCacheCapable    bool // 至少一个 role 跑过支持 prompt cache model（区分"chưa启用"和"0% 命trong"）
	OverallRecentCacheRead int  // 滑动窗最近 N 次 cacheRead 总和
	OverallRecentInput     int  // 滑动窗最近 N 次 input 总和
	OverallRecentSamples   int  // 滑动窗内样本数（≤ recentSampleCap）

	// MissingAssistantUsage > 0 通常意味着上游 streaming 没按 OpenAI
	// stream_options.include_usage 协议发 final usage chunk（自建 proxy 常见），
	// 导致 UsageTracker 收không到任何累计dữ liệu.UI 据此明示用户排查 backend，
	// không要让用户误以为是bộ đệm模块本身坏了.
	MissingAssistantUsage int

	// bộ đệm per-role 维度，按 CacheRead 降序，đãlọcchưa消费 token  role
	CachePerAgent []AgentCacheStat
	CachePerModel []AgentCacheStat

	// cơ bản设定
	Premise          string
	Outline          []OutlineSnapshot
	Characters       []string
	SupportingCount  int      // 配角名册trong次要nhân vật总数
	RecentSupporting []string // 最近hoạt động次要nhân vật（最多 5 个，按 LastSeenChapter 倒序）
	Layered          bool
	CurrentVolumeArc string
	NextVolumeTitle  string
	CompassDirection string
	CompassScale     string

	// 详情
	LastCommitSummary  string
	LastReviewSummary  string
	LastCheckpointName string
	RecentSummaries    []string
}

// OutlineSnapshot 是đại cương条目展示tóm tắt.
type OutlineSnapshot struct {
	Chapter   int
	Title     string
	CoreEvent string
}

// AgentSnapshot 是 Agent trạng thái展示投影.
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

// AgentCacheStat 是单个 agent bộ đệm命trong累计（投影到左栏）.
// HitRate = CacheRead / Input;Input 在 litellm 层đã统一为"含 CacheRead"语义.
//
// CacheCapable 用来区分两种 0% 命trong:
//   - true  → model支持 prompt cache，0% 是 prompt 设计差或trước缀không稳定，cần优化
//   - false → model/provider không支持 prompt cache，0% 是预期，không必排查
//
// Recent* 是滑动窗（最近 N 次调用）命trongdữ liệu，对比累计可识别"trước期拖累"vs"稳态低命trong".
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

// AgentContextSnapshot 是 Agent 上下文使用情况.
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

// CoCreateMessage 是共创hội thoại消息.
type CoCreateMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// CoCreateReply 是共创hội thoại LLM 回复.Raw 保留model完整四段原文，
// 用于写回 history 让下一轮model看到自己上一轮 [DRAFT]，từ而真正在
// đã有草稿上累积cập nhật（仅 Message không含 [DRAFT]，会导致model每轮凭hội thoại重新归纳）.
// Suggestions 是 AI 主动给"接下来你可能想说"，用户卡壳时按数字键一键填入nhập框.
type CoCreateReply struct {
	Message     string
	Prompt      string
	Ready       bool
	Suggestions []string
	Raw         string
}

// ReplayDeltaText từ运行时hàng đợi项trong提取可回放流式văn bản.
func ReplayDeltaText(item domain.RuntimeQueueItem) string {
	if payload, ok := item.Payload.(map[string]any); ok {
		if text, ok := payload["delta"].(string); ok {
			return text
		}
	}
	return ""
}

// BuildStartPrompt sẽ用户需求包装为 Coordinator khởi động prompt.
func BuildStartPrompt(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	return "请根据以下创作要求bắt đầu创作一部小说.进入规划sau，Premise 第一行phảixuất `# 书名`.chương数量由你根据nên事cần自行决定;若题材với冲突天然适合长篇连载，请优先规划为分层长篇cấu trúc，而không是压缩成短篇式梗概.\n\n[创作要求]\n" +
		prompt +
		"\n\n若某些细节chưa明确，请在không违背用户方向trước提下自行bổ sung."
}
