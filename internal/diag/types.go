package diag

// Severity biểu thị mức độ nghiêm trọng của phát hiện.
type Severity string

const (
	SevCritical Severity = "critical" // Chặn tiến độ hoặc hỏng dữ liệu
	SevWarning  Severity = "warning"  // Có thể giảm chất lượng hoặc lãng phí token
	SevInfo     Severity = "info"     // Mục có thể tối ưu
)

// Category nhóm phát hiện theo chiều.
type Category string

const (
	CatFlow     Category = "flow"     // Kẹt quy trình, trạng thái bất thường, vấn đề khôi phục
	CatQuality  Category = "quality"  // Điểm đánh giá, thực hiện hợp đồng, nhất quán
	CatPlanning Category = "planning" // Khoảng trống dàn ý, trôi tiền oán, la bàn lỗi thời
	CatContext  Category = "context"  // Bất thường nhân vật/dòng thời gian/quan hệ
)

// Confidence biểu thị độ tin cậy của phán định quy tắc.
type Confidence string

const (
	ConfHigh   Confidence = "high"   // Tính xác định cao, có thể tin cậy
	ConfMedium Confidence = "medium" // Phán định heuristic, có thể phán nhầm
	ConfLow    Confidence = "low"    // Tín hiệu thô, chỉ để tham khảo
)

// AutoLevel biểu thị Finding có thể chuyển thành hành động tự động hay không.
type AutoLevel string

const (
	AutoNone    AutoLevel = "none"    // Chỉ báo cáo, không tự động
	AutoSuggest AutoLevel = "suggest" // Gợi ý hành động nhưng cần xác nhận thủ công
	AutoSafe    AutoLevel = "safe"    // Có thể tự động an toàn
)

// Finding là một kết quả chẩn đoán có thể thực thi.
type Finding struct {
	Rule       string     // Tên quy tắc, ví dụ "StaleForeshadow"
	Category   Category   // Phân loại
	Severity   Severity   // Mức độ nghiêm trọng
	Confidence Confidence // Độ tin cậy phán định
	AutoLevel  AutoLevel  // Cấp tự động hóa
	Target     string     // Bề mặt tác dụng đề xuất, ví dụ "runtime.flow"
	Title      string     // Tóm tắt một dòng
	Evidence   string     // Bằng chứng dữ liệu cụ thể
	Suggestion string     // Gợi ý cải thiện (chỉ đến prompt/flow/config)
}

// RuleFunc là chữ ký thống nhất của quy tắc chẩn đoán.
type RuleFunc func(snap *Snapshot) []Finding

// ActionKind biểu thị loại hành động chẩn đoán.
type ActionKind string

const (
	ActionEmitNotice      ActionKind = "emit_notice"       // Phát thông báo hệ thống
	ActionEnqueueFollowUp ActionKind = "enqueue_follow_up" // Tiêm follow-up coordinator
)

// Action là hành động có thể thực thi do Planner sinh ra từ Finding độ tin cậy cao.
type Action struct {
	SourceRule  string     // Tên quy tắc nguồn
	Kind        ActionKind // Loại hành động
	Severity    Severity   // Kế thừa từ Finding
	Summary     string     // Mô tả ngắn gọn
	Message     string     // Thông điệp truyền cho dòng điều khiển
	Fingerprint string     // Dấu vân ổn định của Finding nguồn, dùng để trùng lặp khi chạy
}

// Stats là chỉ số tổng quan hiển thị song song với phát hiện.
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

// Report là đầu ra hoàn chỉnh của một lần chạy chẩn đoán.
type Report struct {
	Stats    Stats
	Findings []Finding
	Actions  []Action
}
