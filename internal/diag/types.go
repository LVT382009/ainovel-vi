package diag

// Severity 表示发现严重程度.
type Severity string

const (
	SevCritical Severity = "critical" // chặn进度或dữ liệu损坏
	SevWarning  Severity = "warning"  // 可能降低质量或浪费 token
	SevInfo     Severity = "info"     // 可优化项
)

// Category sẽ发现按维度分组.
type Category string

const (
	CatFlow     Category = "flow"     // 流程卡顿,trạng thái异常,khôi phục问题
	CatQuality  Category = "quality"  // 评审评分,合同履约,一致性
	CatPlanning Category = "planning" // đại cương缺口,tiềm ẩntrôi dạt,指南针过时
	CatContext  Category = "context"  // nhân vật/时间线/quan hệ异常
)

// Confidence 表示规则判定置信度.
type Confidence string

const (
	ConfHigh   Confidence = "high"   // 确定性强，可信赖
	ConfMedium Confidence = "medium" // 启发式判断，可能有误判
	ConfLow    Confidence = "low"    // 粗略tín hiệu，仅供参考
)

// AutoLevel 表示 Finding 是否可以转为自动化动作.
type AutoLevel string

const (
	AutoNone    AutoLevel = "none"    // 仅报告，không自动
	AutoSuggest AutoLevel = "suggest" // 建议动作但需人工确认
	AutoSafe    AutoLevel = "safe"    // 可an toàn自动thực thi
)

// Finding 是一条可thực thi诊断kết quả.
type Finding struct {
	Rule       string     // 规则名，如 "StaleForeshadow"
	Category   Category   // 分类
	Severity   Severity   // 严重程度
	Confidence Confidence // 判定置信度
	AutoLevel  AutoLevel  // 自动化级别
	Target     string     // 建议作用面，如 "runtime.flow"
	Title      string     // 一行tóm tắt
	Evidence   string     // 具体dữ liệu证据
	Suggestion string     // 改进建议（指向 prompt/flow/config）
}

// RuleFunc 是诊断规则统一签名.
type RuleFunc func(snap *Snapshot) []Finding

// ActionKind 表示诊断动作kiểu.
type ActionKind string

const (
	ActionEmitNotice      ActionKind = "emit_notice"       // 发系统gợi ý
	ActionEnqueueFollowUp ActionKind = "enqueue_follow_up" // 注入 coordinator follow-up
)

// Action 是 Planner 根据高置信 Finding 生成可thực thi动作.
type Action struct {
	SourceRule  string     // 来源规则名
	Kind        ActionKind // 动作kiểu
	Severity    Severity   // 继承自 Finding
	Summary     string     // 简短mô tả
	Message     string     // 传递给控制流消息
	Fingerprint string     // 来源 Finding 稳定指纹，用于运行时loại trùng lặp
}

// Stats 是với发现并列展示概览指标.
type Stats struct {
	CompletedChapters int
	TotalChapters     int
	TotalWords        int
	AvgWordsPerCh     int
	Phase             string
	Flow              string
	PlanningTier      string
	ReviewCount       int
	RewriteCount      int
	AvgReviewScore    float64
	ForeshadowOpen    int
	ForeshadowStale   int
}

// Report 是一次诊断运行完整xuất.
type Report struct {
	Stats    Stats
	Findings []Finding
	Actions  []Action
}
