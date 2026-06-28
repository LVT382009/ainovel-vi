package utils

import "strings"

// JSONFieldExtractor từ流式 JSON 碎片trong提取指定字段字符串值.
//
// LLM 流式生成 tool call 时，tham số是逐片段到达（OpenAI/Anthropic）
// 或一次性到达（Gemini）.本提取器用trạng thái机逐字符扫描，
// 检测到目标 key sau提取其字符串值，xử lý JSON 转义.
type JSONFieldExtractor struct {
	key      string // khớp目标，如 `"content"` 或 `"task"`
	state    extractState
	matchPos int
	escape   bool
	buf      strings.Builder
}

type extractState int

const (
	stateScan    extractState = iota // 扫描，寻找目标 key
	stateColon                       // đãkhớp key，等冒号和开头引号
	stateExtract                     // 提取字符串值trong
)

func NewFieldExtractor(fieldName string) *JSONFieldExtractor {
	return &JSONFieldExtractor{key: `"` + fieldName + `"`}
}

// Feed xử lý一段 delta，trả về提取到văn bản（可能为空）.
func (e *JSONFieldExtractor) Feed(delta string) string {
	e.buf.Reset()
	for _, r := range delta {
		switch e.state {
		case stateScan:
			e.feedScan(r)
		case stateColon:
			e.feedColon(r)
		case stateExtract:
			e.feedExtract(r)
		}
	}
	return e.buf.String()
}

func (e *JSONFieldExtractor) feedScan(r rune) {
	if e.matchPos < len(e.key) && byte(r) == e.key[e.matchPos] {
		e.matchPos++
		if e.matchPos == len(e.key) {
			e.state = stateColon
			e.matchPos = 0
		}
		return
	}
	e.matchPos = 0
	if byte(r) == e.key[0] {
		e.matchPos = 1
	}
}

func (e *JSONFieldExtractor) feedColon(r rune) {
	switch r {
	case ':', ' ', '\t':
		// 跳过
	case '"':
		e.state = stateExtract
		e.escape = false
	default:
		e.state = stateScan
		e.matchPos = 0
		if byte(r) == e.key[0] {
			e.matchPos = 1
		}
	}
}

func (e *JSONFieldExtractor) feedExtract(r rune) {
	if e.escape {
		e.escape = false
		switch r {
		case 'n':
			e.buf.WriteByte('\n')
		case 't':
			e.buf.WriteByte('\t')
		case 'r':
			e.buf.WriteByte('\r')
		case '"', '\\', '/':
			e.buf.WriteRune(r)
		default:
			e.buf.WriteByte('\\')
			e.buf.WriteRune(r)
		}
		return
	}
	switch r {
	case '\\':
		e.escape = true
	case '"':
		e.state = stateScan
		e.matchPos = 0
	default:
		e.buf.WriteRune(r)
	}
}

// Reset 重置trạng thái（新 LLM 消息轮次时调用）.
func (e *JSONFieldExtractor) Reset() {
	e.state = stateScan
	e.matchPos = 0
	e.escape = false
}

// ThinkingSep 是思考văn bảnvới正文之间分隔标记.
// StreamFilter 在思考văn bản段trước插入此标记，TUI 据此切换渲染样式.
const ThinkingSep = "\x02"

// StreamFilter 区分 SubAgent văn bản回复和 JSON công cụ调用.
// văn bản回复标记为思考内容（trước缀 ThinkingSep）;JSON công cụ调用只提取指定字段.
//
// 判断依据:遇到 { 进入 JSON 模式（追踪大括号深度），
// 深度归零sau回到văn bản模式.
type StreamFilter struct {
	fieldExt   *JSONFieldExtractor
	mode       filterMode
	braceDepth int
	inString   bool // 在 JSON 字符串内（大括号không计数）
	escJSON    bool // JSON 字符串内转义
	thinking   bool // hiện tại处于思考văn bản段
	buf        strings.Builder
}

type filterMode int

const (
	filterText filterMode = iota // văn bản回复，直接透传
	filterJSON                   // JSON công cụ调用，提取目标字段
)

func NewStreamFilter(fieldName string) *StreamFilter {
	return &StreamFilter{fieldExt: NewFieldExtractor(fieldName)}
}

// Feed xử lý一段 delta，trả về可展示văn bản.
// văn bản回复直接xuất;JSON trong目标字段值được提取xuất;còn lại JSON cấu trúc丢弃.
func (f *StreamFilter) Feed(delta string) string {
	f.buf.Reset()
	for _, r := range delta {
		switch f.mode {
		case filterText:
			if r == '{' {
				f.thinking = false
				f.mode = filterJSON
				f.braceDepth = 1
				f.inString = false
				f.escJSON = false
				f.fieldExt.Reset()
				f.feedExtractor(r)
			} else {
				if !f.thinking {
					f.thinking = true
					f.buf.WriteString(ThinkingSep)
				}
				f.buf.WriteRune(r)
			}
		case filterJSON:
			f.feedExtractor(r)
			f.trackBraces(r)
		}
	}
	return f.buf.String()
}

// feedExtractor sẽ单个字符喂给 fieldExt，提取kết quảghi buf.
func (f *StreamFilter) feedExtractor(r rune) {
	if text := f.fieldExt.Feed(string(r)); text != "" {
		f.buf.WriteString(text)
	}
}

// trackBraces 追踪 JSON 大括号深度，深度归零时切回văn bản模式.
func (f *StreamFilter) trackBraces(r rune) {
	if f.escJSON {
		f.escJSON = false
		return
	}
	if f.inString {
		switch r {
		case '\\':
			f.escJSON = true
		case '"':
			f.inString = false
		}
		return
	}
	switch r {
	case '"':
		f.inString = true
	case '{':
		f.braceDepth++
	case '}':
		f.braceDepth--
		if f.braceDepth <= 0 {
			f.mode = filterText
		}
	}
}

// Reset 重置trạng thái.
func (f *StreamFilter) Reset() {
	f.mode = filterText
	f.braceDepth = 0
	f.inString = false
	f.escJSON = false
	f.thinking = false
	f.fieldExt.Reset()
}
