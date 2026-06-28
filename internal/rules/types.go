// Package rules thực hiện lớp đầu vào bền vững cho sở thích người dùng (Policy).
//
// Rule là loại sự kiện thứ tư, đứng cùng với Progress / Checkpoint / Artifact,
// nhưng tính chất ngược lại:
// ba loại trước là đầu ra hệ thống, Rule là đầu vào bền vững thể hiện ý định người dùng.
//
// Ràng buộc thiết kế (không thể thỏa hiệp):
//   - Công cụ chỉ trả về sự kiện, không trả về chỉ lệnh (Violation là sự kiện, editor quyết định có kích hoạt viết lại hay không)
//   - Không đưa vào verdict đường dẫn mới (tái sử dụng PendingRewrites)
//   - Không đưa vào trường mức độ nghiêm ngặt (severity do loại quy tắc ánh xạ cố định, editor tự chủ án định ngữ nghĩa)
//   - Không im lặng nuốt xung đột (tất cả bất thường vào Bundle.Conflicts, cho LLM và /diag thấy được)
//   - Không động đến Router (rule không tham gia định tuyến)
package rules

// SourceKind đánh dấu nguồn quy tắc, dùng cho sắp xếp ưu tiên gần nhất khi hợp nhất.
// Giá trị càng lớn càng gần: Project > Global > Default.
//
// Từ Phase 1.1 chỉ hỗ trợ ba tầng. Tầng Genre / Learned không mở lỗ
// trước khi thư viện thể loại thực tế / save_rule triển khai——
// khi cần mở rộng thì thêm hằng số và bổ sung loader, không để khung rỗng.
type SourceKind int

const (
	// SourceDefault — quy tắc mặc định tích hợp sẵn của dự án (assets/rules/default.md), ưu tiên thấp nhất.
	SourceDefault SourceKind = iota
	// SourceGlobal — sở thích toàn cục của người dùng (~/.ainovel/rules/ tất cả .md, hợp nhất theo thứ tự từ điển tên tệp), tái sử dụng xuyên sách.
	SourceGlobal
	// SourceProject — quy tắc của sách này (./.ainovel/rules/ tất cả .md, hợp nhất theo thứ tự từ điển tên tệp), ưu tiên cao nhất.
	SourceProject
)

// String trả về tên có thể đọc được của nguồn, dùng cho tiêu đề nguồn
// khi ghép markdown và conflicts.detail.
func (k SourceKind) String() string {
	switch k {
	case SourceDefault:
		return "default"
	case SourceGlobal:
		return "global"
	case SourceProject:
		return "project"
	default:
		return "unknown"
	}
}

// WordRange biểu diễn phạm vi số từ chương cho phép; nil biểu diễn chưa khai báo.
type WordRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Structured nạp các trường có cấu trúc của front matter.
//
// Khi phân tích tệp đơn, Parsed.Structured chỉ điền các trường được khai báo trong tệp đó, phần còn lại giữ nguyên giá trị 0.
// Sau khi hợp nhất, Bundle.Structured là kết quả tổng thể sau ưu tiên gần nhất từ các nguồn.
type Structured struct {
	Genre            string         `json:"genre,omitempty"`
	ChapterWords     *WordRange     `json:"chapter_words,omitempty"`
	ForbiddenChars   []string       `json:"forbidden_chars,omitempty"`
	ForbiddenPhrases []string       `json:"forbidden_phrases,omitempty"`
	FatigueWords     map[string]int `json:"fatigue_words,omitempty"`
}

// IsEmpty dùng để xác định có hoàn toàn không có quy tắc có cấu trúc hay không; checker có thể bỏ qua dựa vào đây.
func (s Structured) IsEmpty() bool {
	return s.Genre == "" &&
		s.ChapterWords == nil &&
		len(s.ForbiddenChars) == 0 &&
		len(s.ForbiddenPhrases) == 0 &&
		len(s.FatigueWords) == 0
}

// ConflictKind đánh dấu loại xung đột hoặc bất thường, tiện cho LLM và bảng chẩn đoán phân loại xử lý.
type ConflictKind string

const (
	// ConflictParseError — phân tích toàn bộ front matter thất bại; phần văn bản chính vẫn được tiêm vào làm sở thích.
	ConflictParseError ConflictKind = "parse_error"
	// ConflictUnknownField — người dùng đã viết trường mà Phase 1 chưa hỗ trợ (forward-compatible).
	ConflictUnknownField ConflictKind = "unknown_field"
	// ConflictTypeError — loại trường sai (ví dụ forbidden_chars viết thành chuỗi); trường đó bị loại bỏ.
	ConflictTypeError ConflictKind = "type_error"
	// ConflictFieldConflict — giá trị trường có cấu trúc nhất quán không đồng nhất từ nhiều nguồn; ưu tiên gần nhất có hiệu lực.
	ConflictFieldConflict ConflictKind = "field_conflict"
	// ConflictInvalidValue — định dạng giá trị trường không hợp lệ (ví dụ chapter_words: "abc"); trường đó bị loại bỏ.
	ConflictInvalidValue ConflictKind = "invalid_value"
)

// Conflict là một bản ghi xung đột hoặc bất thường.
//
// Không bao giờ chặn việc tải——tất cả bất thường đều được bộc lộ ở đây cho LLM và /diag, không xử lý im lặng.
type Conflict struct {
	Source string       `json:"source"`          // đường dẫn tệp (tuyệt đối hoặc tương đối, ghi theo nguồn)
	Kind   ConflictKind `json:"kind"`            // loại xung đột
	Field  string       `json:"field,omitempty"` // tên trường bị ảnh hưởng (ví dụ forbidden_chars); rỗng khi parse_error
	Detail string       `json:"detail"`          // chi tiết mà người có thể đọc được (chứa danh sách nguồn / thông tin lỗi)
}

// Parsed là kết quả sau khi phân tích một tệp rules.md.
type Parsed struct {
	Source     string     // đường dẫn tệp
	Kind       SourceKind // loại nguồn, dùng cho ưu tiên hợp nhất
	Structured Structured // các trường front matter được khai báo trong tệp này
	Preference string     // phần văn bản chính Markdown của tệp này (phần ngoài front matter)
	Conflicts  []Conflict // các conflicts phát sinh trong quá trình phân tích tệp (trường chưa biết / sai loại)
}

// Bundle là hình thái cuối cùng sau khi hợp nhất, được tiêm vào working_memory.user_rules.
//
// Các trường ánh xạ đến đầu ra JSON:
//
//	{
//	  "structured": {...},
//	  "preferences": "...markdown đã hợp nhất...",
//	  "sources": ["..."],
//	  "conflicts": [...]
//	}
type Bundle struct {
	Structured  Structured `json:"structured"`
	Preferences string     `json:"preferences"`
	Sources     []string   `json:"sources"`
	Conflicts   []Conflict `json:"conflicts"`
}

// IsEmpty biểu diễn Bundle hoàn toàn không có nội dung (trường có cấu trúc rỗng + sở thích văn bản chính rỗng).
// Khi tiêm vào user_rules vẫn nên giữ Bundle rỗng, tránh LLM phải xử lý nil.
func (b Bundle) IsEmpty() bool {
	return b.Structured.IsEmpty() && b.Preferences == ""
}

// Severity đánh dấu mức độ nghiêm trọng của Violation.
// Ánh xạ cố định (người dùng không thể cấu hình):
//
//	forbidden_chars xuất hiện             -> Error
//	forbidden_phrases xuất hiện           -> Error
//	fatigue_words vượt ngưỡng             -> Warning
//	chapter_words độ lệch < 20%         -> Warning
//	chapter_words độ lệch >= 20%        -> Error
type Severity string

const (
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// ChapterWordsDeviationThreshold định nghĩa giá trị ngưỡng mà độ lệch chapter_words nâng cấp thành error (20%).
const ChapterWordsDeviationThreshold = 0.20

// Violation là đầu ra của checker: lời trình bày sự kiện rằng chương này đã vi phạm một quy tắc cơ học nào đó.
//
// Lưu ý: commit_chapter truyền violations xuyên suốt đến JSON trả về, không chặn commit;
// editor khi xem xet ánh xạ các sự kiện này đến bảy chiều hiện có (aesthetic/pacing/character/consistency),
// do LLM tự chủ quyết định có nâng cấp verdict kích hoạt polish/rewrite hay không.
type Violation struct {
	Rule      string   `json:"rule"`                // forbidden_chars / forbidden_phrases / fatigue_words / chapter_words
	Target    string   `json:"target,omitempty"`    // đối tượng vi phạm cụ thể (từ/ký tự nào); chapter_words để trống
	Limit     any      `json:"limit,omitempty"`     // ngưỡng; fatigue_words=int / chapter_words="3000-6000" / forbidden_*=rỗng
	Actual    any      `json:"actual"`              // giá trị thực tế; fatigue_words/forbidden_*=số lần xuất hiện / chapter_words=số từ chương
	Deviation float64  `json:"deviation,omitempty"` // tỷ lệ độ lệch chapter_words (0~1), quy tắc khác để trống
	Severity  Severity `json:"severity"`            // error / warning
}
