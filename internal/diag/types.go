package diag

// Severity 表示khám phá严重程度.
type Severity string

const (
	SevCritical Severity = "critical" // chặntiến độ或dữ liệu损坏
	SevWarning Severity = "warning" // 可能降低chất lượng或lãng phí token
	SevInfo Severity = "info" // 可tối ưu hóa项
)

// Category sẽkhám phá按维度nhóm.
type Category string

const (
	CatFlow Category = "flow" // quy trình卡顿,trạng tháibất thường,khôi phục问题
	CatQuality Category = "quality" // 评审chấm điểm,hợp đồng履约,nhất quán
	CatPlanning Category = "planning" // đại cương缺口,tiềm ẩntrôi dạt,hướng dẫn针过时
	CatContext Category = "context" // nhân vật/dòng thời gian/quan hệbất thường
)

// Confidence 表示quy tắc判定置信度.
type Confidence string

const (
	ConfHigh Confidence = "high" // 确定性强，可信赖
	ConfMedium Confidence = "medium" // 启发式判断，可能有误判
	ConfLow Confidence = "low" // 粗略tín hiệu，仅供tham khảo
)

// AutoLevel 表示 Finding 是否可以转为tự động化动作.
type AutoLevel string

const (
	AutoNone AutoLevel = "none" // 仅báo cáo，khôngtự động
	AutoSuggest AutoLevel = "suggest" // đề nghị动作但需nhân tạođồng ý
	AutoSafe AutoLevel = "safe" // 可an toàntự độngthực thi
)

// Finding 是一条可thực thi诊断kết quả.
type Finding struct {
	Rule string // quy tắc名，如 "StaleForeshadow"
	Category Category // phân loại
	Severity Severity // 严重程度
	Confidence Confidence // 判定置信度
	AutoLevel AutoLevel // tự động化cấp
	Target string // đề nghịvai trò面，如 "runtime.flow"
	Title string // 一行tóm tắt
	Evidence string // cụ thểdữ liệu证据
	Suggestion string // cải tiếnđề nghị(指向 prompt/flow/config)
}

// RuleFunc 是诊断quy tắcthống nhấtký.
type RuleFunc func(snap *Snapshot) []Finding

// ActionKind 表示诊断动作kiểu.
type ActionKind string

const (
	ActionEmitNotice ActionKind = "emit_notice" // 发系统gợi ý
	ActionEnqueueFollowUp ActionKind = "enqueue_follow_up" // 注入 coordinator follow-up
)

// Action 是 Planner 根据高置信 Finding tạo可thực thi动作.
type Action struct {
	SourceRule string // 来源quy tắc名
	Kind ActionKind // 动作kiểu
	Severity Severity // kế thừa自 Finding
	Summary string // 简短mô tả
	Message string // 传递给控制流消息
	Fingerprint string // 来源 Finding ổn định指纹，用于đang chạy时loại trùng lặp
}

// Stats 是vớikhám phá并列展示概览chỉ số.
type Stats struct {
	CompletedChapters int
	TotalChapters int
	TotalWords int
	AvgWordsPerCh int
	Phase string
	Flow string
	PlanningTier string
	ReviewCount int
	RewriteCount int
	AvgReviewScore float64
	ForeshadowOpen int
	ForeshadowStale int
}

// Report 是一次诊断đang chạyđầy đủxuất.
type Report struct {
	Stats Stats
	Findings []Finding
	Actions []Action
}
