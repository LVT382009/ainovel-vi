// Package rules 实现用户偏好持久化nhập层（Policy）.
//
// Rule 是第四类事实，跟 Progress / Checkpoint / Artifact 并列，但性质相反:
// trước三类是系统xuất，Rule 是用户意图持久化nhập.
//
// 设计约束（không可妥协）:
//   - công cụ只返事实，không返指令（Violation 是事实，由 editor 决定是否kích hoạt重写）
//   - không引入新 verdict đường dẫn（复用 PendingRewrites）
//   - không引入严格度字段（severity 由规则kiểu固定ánh xạ，editor 自主语义裁定）
//   - không静默吞冲突（所有异常进 Bundle.Conflicts，让 LLM với /diag 可见）
//   - không动 Flow Router（rule không参với路由）
package rules

// SourceKind 标记规则来源，用于合并时就近优先sắp xếp.
// 值越大越就近:Project > Global > Default.
//
// Phase 1.1 起只支持三层.Genre / Learned 层在实际题材库 / save_rule 落地trướckhông开洞——
// 真要扩展时再加常量并补 loader 即可，không留空架子.
type SourceKind int

const (
	// SourceDefault — 项目内置mặc định规则（assets/rules/default.md），ưu tiên最低.
	SourceDefault SourceKind = iota
	// SourceGlobal — 用户全局偏好（~/.ainovel/rules/ thư mục下所有 .md，按tệp名字典序合并），跨书复用.
	SourceGlobal
	// SourceProject — 本书规则（./.ainovel/rules/ thư mục下所有 .md，按tệp名字典序合并），ưu tiên最高.
	SourceProject
)

// String trả về来源可读名称，用于 markdown nối时来源标题với conflicts.detail.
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

// WordRange 表示chương字数允许范围;nil 表示chưa声明.
type WordRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// Structured 装载 front matter cấu trúc化字段.
//
// 单tệp解析时，Parsed.Structured 只填该tệp声明字段，còn lại保持零值.
// 合并sau Bundle.Structured 是各来源就近优先sau整体kết quả.
type Structured struct {
	Genre            string         `json:"genre,omitempty"`
	ChapterWords     *WordRange     `json:"chapter_words,omitempty"`
	ForbiddenChars   []string       `json:"forbidden_chars,omitempty"`
	ForbiddenPhrases []string       `json:"forbidden_phrases,omitempty"`
	FatigueWords     map[string]int `json:"fatigue_words,omitempty"`
}

// IsEmpty 用于判定是否完全没有cấu trúc化规则;checker 可据此跳过.
func (s Structured) IsEmpty() bool {
	return s.Genre == "" &&
		s.ChapterWords == nil &&
		len(s.ForbiddenChars) == 0 &&
		len(s.ForbiddenPhrases) == 0 &&
		len(s.FatigueWords) == 0
}

// ConflictKind 标记冲突或异常kiểu，便于 LLM với诊断面板分类xử lý.
type ConflictKind string

const (
	// ConflictParseError — front matter 整体解析失败;正文仍作为偏好注入.
	ConflictParseError ConflictKind = "parse_error"
	// ConflictUnknownField — 用户写了 Phase 1 chưa支持字段（forward-compatible）.
	ConflictUnknownField ConflictKind = "unknown_field"
	// ConflictTypeError — 字段kiểulỗi（如 forbidden_chars 写成字符串）;该字段丢弃.
	ConflictTypeError ConflictKind = "type_error"
	// ConflictFieldConflict — 多来源同一cấu trúc化字段值không一致;就近优先生效.
	ConflictFieldConflict ConflictKind = "field_conflict"
	// ConflictInvalidValue — 字段值格式非法（如 chapter_words: "abc"）;该字段丢弃.
	ConflictInvalidValue ConflictKind = "invalid_value"
)

// Conflict 一条冲突或异常ghi chép.
//
// 永远không会阻断tải——所有异常都在这里暴露给 LLM với /diag，không静默xử lý.
type Conflict struct {
	Source string       `json:"source"`          // tệpđường dẫn（绝对或相对，按来源ghi chép）
	Kind   ConflictKind `json:"kind"`            // 冲突kiểu
	Field  string       `json:"field,omitempty"` // 受影响字段名（如 forbidden_chars）;parse_error 时为空
	Detail string       `json:"detail"`          // 人类可读详情（含来源列表 / lỗi信息）
}

// Parsed 是单份 rules.md 解析saukết quả.
type Parsed struct {
	Source     string     // tệpđường dẫn
	Kind       SourceKind // 来源kiểu，用于合并ưu tiên
	Structured Structured // 该tệp声明 front matter 字段
	Preference string     // 该tệp Markdown 正文（front matter 之bên ngoài分）
	Conflicts  []Conflict // 该tệp解析期间产生 conflicts（chưa知字段 / kiểulỗi）
}

// Bundle 是合并sau注入 working_memory.user_rules 最终形态.
//
// 字段ánh xạ到 JSON xuất:
//
//	{
//	  "structured": {...},
//	  "preferences": "...合并 markdown...",
//	  "sources": ["..."],
//	  "conflicts": [...]
//	}
type Bundle struct {
	Structured  Structured `json:"structured"`
	Preferences string     `json:"preferences"`
	Sources     []string   `json:"sources"`
	Conflicts   []Conflict `json:"conflicts"`
}

// IsEmpty 表示 Bundle 完全không có内容（cấu trúc化字段为空 + 偏好正文为空）.
// 注入 user_rules 时仍应保留空 Bundle，避免 LLM xử lý nil.
func (b Bundle) IsEmpty() bool {
	return b.Structured.IsEmpty() && b.Preferences == ""
}

// Severity 标记 Violation 严重等级.
// 固定ánh xạ（用户không可cấu hình）:
//
//	forbidden_chars 出现             -> Error
//	forbidden_phrases 出现           -> Error
//	fatigue_words 超阈值             -> Warning
//	chapter_words 偏差 < 20%         -> Warning
//	chapter_words 偏差 >= 20%        -> Error
type Severity string

const (
	SeverityWarning Severity = "warning"
	SeverityError   Severity = "error"
)

// ChapterWordsDeviationThreshold 定义 chapter_words 偏差nâng cấp为 error 临界值（20%）.
const ChapterWordsDeviationThreshold = 0.20

// Violation 是 checker xuất:本章违反了某条机械规则事实陈述.
//
// 注意:commit_chapter 把 violations 透传到trả về JSON，không阻断 commit;
// editor 在xem xét时把这些事实ánh xạ到现有七维（aesthetic/pacing/character/consistency），
// 由 LLM 自主决定是否nâng cấp verdict kích hoạt polish/rewrite.
type Violation struct {
	Rule      string   `json:"rule"`                // forbidden_chars / forbidden_phrases / fatigue_words / chapter_words
	Target    string   `json:"target,omitempty"`    // 具体违规对象（哪个词/字符）;chapter_words 留空
	Limit     any      `json:"limit,omitempty"`     // 阈值;fatigue_words=int / chapter_words="3000-6000" / forbidden_*=空
	Actual    any      `json:"actual"`              // 实际值;fatigue_words/forbidden_*=出现次数 / chapter_words=本章字数
	Deviation float64  `json:"deviation,omitempty"` // chapter_words 偏差率（0~1），其他规则留空
	Severity  Severity `json:"severity"`            // error / warning
}
