// Package rules triển khai用户sở thíchbền化nhập层(Policy).
//
// Rule 是第四类事实，跟 Progress / Checkpoint / Artifact 并列，但性质相反:
// trước三类是系统xuất，Rule 是用户意图bền化nhập.
//
// thiết kếràng buộc(không可妥协):
// - công cụ只返事实，không返指令(Violation 是事实，由 editor 决定是否kích hoạt重写)
// - không引入新 verdict đường dẫn(复用 PendingRewrites)
// - không引入nghiêm ngặt度trường(severity 由quy tắckiểu固定ánh xạ，editor 自主语义裁定)
// - không静默吞xung đột(所有bất thường进 Bundle.Conflicts，让 LLM với /diag 可见)
// - không动 Flow Router(rule không参vớiđịnh tuyến)
package rules

// SourceKind đánh dấuquy tắc来源，用于hợp nhất时就近ưu tiênsắp xếp.
// 值越大越就近:Project > Global > Default.
//
// Phase 1.1 起只ủng hộ三层.Genre / Learned 层在实际题材库 / save_rule 落地trướckhông开洞 — — 
// 真要mở rộng时再加常量并补 loader 即可，không留空架子.
type SourceKind int

const (
	// SourceDefault — dự án内置mặc địnhquy tắc(assets/rules/default.md)，ưu tiênthấp nhất.
	SourceDefault SourceKind = iota
	// SourceGlobal — 用户toàn cụcsở thích(~/.ainovel/rules/ thư mục下所有 .md，按tệp名字典序hợp nhất)，跨书复用.
	SourceGlobal
	// SourceProject — 本书quy tắc(./.ainovel/rules/ thư mục下所有 .md，按tệp名字典序hợp nhất)，ưu tiêncao nhất.
	SourceProject
)

// String trả về来源可读tên，用于 markdown nối时来源标题với conflicts.detail.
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

// WordRange 表示chương字数cho phépphạm vi;nil 表示chưakhai báo.
type WordRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Structured 装载 front matter cấu trúc化trường.
//
// 单tệpphân tích时，Parsed.Structured 只填该tệpkhai báotrường，còn lại保持零值.
// hợp nhấtsau Bundle.Structured 是各来源就近ưu tiênsautổng thểkết quả.
type Structured struct {
	Genre string `json:"genre,omitempty"`
	ChapterWords *WordRange `json:"chapter_words,omitempty"`
	ForbiddenChars []string `json:"forbidden_chars,omitempty"`
	ForbiddenPhrases []string `json:"forbidden_phrases,omitempty"`
	FatigueWords map[string]int `json:"fatigue_words,omitempty"`
}

// IsEmpty 用于判定是否完全没有cấu trúc化quy tắc;checker 可据此bỏ qua.
func (s Structured) IsEmpty() bool {
	return s.Genre == "" &&
		s.ChapterWords == nil &&
		len(s.ForbiddenChars) == 0 &&
		len(s.ForbiddenPhrases) == 0 &&
		len(s.FatigueWords) == 0
}

// ConflictKind đánh dấuxung đột或bất thườngkiểu，便于 LLM với诊断面板phân loạixử lý.
type ConflictKind string

const (
	// ConflictParseError — front matter tổng thểphân tíchthất bại;nội dung chính仍作为sở thích注入.
	ConflictParseError ConflictKind = "parse_error"
	// ConflictUnknownField — 用户写了 Phase 1 chưaủng hộtrường(forward-compatible).
	ConflictUnknownField ConflictKind = "unknown_field"
	// ConflictTypeError — trườngkiểulỗi(如 forbidden_chars 写成chuỗi ký tự);该trường丢弃.
	ConflictTypeError ConflictKind = "type_error"
	// ConflictFieldConflict — 多来源同一cấu trúc化trường值khôngnhất quán;就近ưu tiên生效.
	ConflictFieldConflict ConflictKind = "field_conflict"
	// ConflictInvalidValue — trường值định dạngbất hợp pháp(如 chapter_words: "abc");该trường丢弃.
	ConflictInvalidValue ConflictKind = "invalid_value"
)

// Conflict 一条xung đột或bất thườngghi chép.
//
// 永远không会阻断tải — — 所有bất thường都在这里暴露给 LLM với /diag，không静默xử lý.
type Conflict struct {
	Source string `json:"source"` // tệpđường dẫn(绝对或相对，按来源ghi chép)
	Kind ConflictKind `json:"kind"` // xung độtkiểu
	Field string `json:"field,omitempty"` // 受tác độngtrường名(如 forbidden_chars);parse_error 时为空
	Detail string `json:"detail"` // 人类可读详情(含来源列表 / lỗi信息)
}

// Parsed 是单份 rules.md phân tíchsaukết quả.
type Parsed struct {
	Source string // tệpđường dẫn
	Kind SourceKind // 来源kiểu，用于hợp nhấtưu tiên
	Structured Structured // 该tệpkhai báo front matter trường
	Preference string // 该tệp Markdown nội dung chính(front matter 之bên ngoài分)
	Conflicts []Conflict // 该tệpphân tích期间产生 conflicts(chưa知trường / kiểulỗi)
}

// Bundle 是hợp nhấtsau注入 working_memory.user_rules cuối cùng形态.
//
// trườngánh xạ到 JSON xuất:
//
//	{
//	 "structured": {...},
//	 "preferences": "...hợp nhất markdown...",
//	 "sources": ["..."],
//	 "conflicts": [...]
//	}
type Bundle struct {
	Structured Structured `json:"structured"`
	Preferences string `json:"preferences"`
	Sources []string `json:"sources"`
	Conflicts []Conflict `json:"conflicts"`
}

// IsEmpty 表示 Bundle 完全không có内容(cấu trúc化trường为空 + sở thíchnội dung chính为空).
// 注入 user_rules 时仍应保留空 Bundle，避免 LLM xử lý nil.
func (b Bundle) IsEmpty() bool {
	return b.Structured.IsEmpty() && b.Preferences == ""
}

// Severity đánh dấu Violation 严重cấp bậc.
// 固定ánh xạ(用户không可cấu hình):
//
//	forbidden_chars 出现 -> Error
//	forbidden_phrases 出现 -> Error
//	fatigue_words 超ngưỡng -> Warning
//	chapter_words 偏差 < 20% -> Warning
//	chapter_words 偏差 >= 20% -> Error
type Severity string

const (
	SeverityWarning Severity = "warning"
	SeverityError Severity = "error"
)

// ChapterWordsDeviationThreshold định nghĩa chapter_words 偏差nâng cấp为 error 临界值(20%).
const ChapterWordsDeviationThreshold = 0.20

// Violation 是 checker xuất:本章vi phạm了某条机械quy tắc事实陈述.
//
// 注意:commit_chapter 把 violations 透传到trả về JSON，không阻断 commit;
// editor 在xem xét时把这些事实ánh xạ到现有七维(aesthetic/pacing/character/consistency)，
// 由 LLM 自主决定是否nâng cấp verdict kích hoạt polish/rewrite.
type Violation struct {
	Rule string `json:"rule"` // forbidden_chars / forbidden_phrases / fatigue_words / chapter_words
	Target string `json:"target,omitempty"` // cụ thểv phạm quyđối tượng(哪个词/ký tự);chapter_words 留空
	Limit any `json:"limit,omitempty"` // ngưỡng;fatigue_words=int / chapter_words="3000-6000" / forbidden_*=空
	Actual any `json:"actual"` // 实际值;fatigue_words/forbidden_*=出现次数 / chapter_words=本章字数
	Deviation float64 `json:"deviation,omitempty"` // chapter_words 偏差率(0~1)，其他quy tắc留空
	Severity Severity `json:"severity"` // error / warning
}
