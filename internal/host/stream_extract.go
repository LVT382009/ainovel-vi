package host

import (
	"strings"
	"unicode/utf8"
)

// toolDisplays cấu hình每个công cụ在流面板上展示策略.không在此表trongcông cụkhông参với流式
// 渲染（observer 直接丢弃 DeltaToolCall）.
//
// 通用模式（nakedKey 为空）:tokenizer 把 LLM xuất args JSON 渲染成缩进式
// "key: value" văn bản，嵌套对象/数组按层级缩进，string/number/bool 流式xuất.
// với schema 完全解耦——LLM 多xuất一个字段就在面板上多一行，khôngcần任何代码改动.
//
// 裸流模式（nakedKey 非空）:仅把目标顶层字段 string 值原样流出，其它字段
// 全部跳过.给 draft_chapter 用，让整章 markdown khôngđược装饰成 "content: # …".
// header 一律以 "✻ " 开头:这是 TUI renderStreamContent 走 renderAgentBlock
// 高亮đường dẫn（金 ✻ + 青底蓝下划线 label + dim 横线）约定trước缀，跟 fallback
// header（streamHeaderFallback）保持一致;改成普通文字会落到正文đường dẫn用终端
// mặc định色画掉，title không再醒目.
var toolDisplays = map[string]toolDisplay{
	"draft_chapter": {nakedKey: "content"},

	"plan_chapter":        {header: "✻ 规划"},
	"edit_chapter":        {header: "✻ 打磨"},
	"commit_chapter":      {header: "✻ chươngnộp"},
	"save_review":         {header: "✻ xem xét"},
	"save_arc_summary":    {header: "✻ 弧tóm tắt"},
	"save_volume_summary": {header: "✻ 卷tóm tắt"},
	"save_foundation":     {header: "✻ 设定"},
	"read_chapter":        {header: "✻ 读chương"},
	"check_consistency":   {header: "✻ 一致性kiểm tra"},
	"novel_context":       {header: "✻ 查询上下文"},
}

type toolDisplay struct {
	header   string
	nakedKey string
}

// jsonFieldExtractor 是流式 JSON tokenizer.逐字节驱动trạng thái机，把 LLM công cụ
// args 流转成可读văn bản.同一实例只服务一次công cụ调用，顶层容器闭合sau Done()=true.
type jsonFieldExtractor struct {
	cfg toolDisplay

	state pState
	stack []byte // 容器栈:'O' obj / 'A' arr

	keyBuf strings.Builder

	escape bool
	uHex   []byte

	started bool // 是否đã emit 过任何字符（用于 header với 第一个 key 之间换行）

	done bool
}

type pState int

const (
	psRoot         pState = iota
	psBeforeKey           // obj 内:chờ下一个 key 或 }
	psInKey               // obj 内:解析 key
	psAfterKey            // obj 内:chờ :
	psBeforeValue         // chờ value 起始字符
	psStringStream        // string 值，流式 emit cooked 字符
	psStringSkip          // string 值，跳过（裸流模式下非目标字段）
	psNumberStream        // 数字，流式 emit
	psNumberSkip          // 数字，跳过
	psPrimStream          // true/false/null，流式 emit
	psPrimSkip            // true/false/null，跳过
	psDone                // 顶层容器đã闭合
)

func newToolExtractor(tool string) *jsonFieldExtractor {
	cfg, ok := toolDisplays[tool]
	if !ok {
		return nil
	}
	return &jsonFieldExtractor{cfg: cfg}
}

func (e *jsonFieldExtractor) Done() bool { return e.done }

func (e *jsonFieldExtractor) Feed(chunk string) string {
	if e.done || chunk == "" {
		return ""
	}
	var out strings.Builder
	for i := 0; i < len(chunk); i++ {
		e.step(chunk[i], &out)
		if e.done {
			break
		}
	}
	return out.String()
}

// ── 容器栈 / 缩进 ──

func (e *jsonFieldExtractor) push(kind byte) {
	e.stack = append(e.stack, kind)
}

func (e *jsonFieldExtractor) pop() {
	if len(e.stack) == 0 {
		return
	}
	e.stack = e.stack[:len(e.stack)-1]
}

func (e *jsonFieldExtractor) parent() byte {
	if len(e.stack) == 0 {
		return 0
	}
	return e.stack[len(e.stack)-1]
}

// writeIndent 写hiện tại缩进.深度 = 嵌套层数 = len(stack)-1（root 容器nội bộkhông缩进）.
func (e *jsonFieldExtractor) writeIndent(out *strings.Builder) {
	depth := len(e.stack) - 1
	for range depth {
		out.WriteString("  ")
	}
}

// ── trạng thái机 ──

func (e *jsonFieldExtractor) step(c byte, out *strings.Builder) {
	switch e.state {
	case psRoot:
		switch c {
		case '{':
			e.push('O')
			e.state = psBeforeKey
		case '[':
			// 实际không会发生（tool args 总是 obj）;容忍:当 root arr
			e.push('A')
			e.state = psBeforeValue
		}
	case psBeforeKey:
		switch c {
		case '"':
			e.keyBuf.Reset()
			e.escape = false
			e.state = psInKey
		case '}':
			e.closeContainer(out)
		case ' ', '\t', '\n', '\r', ',':
		}
	case psInKey:
		if e.escape {
			e.keyBuf.WriteByte(c)
			e.escape = false
			return
		}
		if c == '\\' {
			e.escape = true
			return
		}
		if c == '"' {
			e.emitKeyLine(out, e.keyBuf.String())
			e.state = psAfterKey
			return
		}
		e.keyBuf.WriteByte(c)
	case psAfterKey:
		if c == ':' {
			e.state = psBeforeValue
		}
	case psBeforeValue:
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ',' {
			return
		}
		switch c {
		case '"':
			e.beginString(out)
		case '{':
			e.beginNested('O', out)
		case '[':
			e.beginNested('A', out)
		case ']', '}':
			e.closeContainer(out)
		case 't', 'f', 'n':
			e.beginPrim(c, out)
		default:
			if c == '-' || (c >= '0' && c <= '9') {
				e.beginNumber(c, out)
			}
		}
	case psStringStream:
		e.handleStringByte(c, out, false)
	case psStringSkip:
		e.handleStringByte(c, out, true)
	case psNumberStream:
		if isNumberByte(c) {
			out.WriteByte(c)
			return
		}
		e.afterValueChar(c, out)
	case psNumberSkip:
		if isNumberByte(c) {
			return
		}
		e.afterValueChar(c, out)
	case psPrimStream:
		if c >= 'a' && c <= 'z' {
			out.WriteByte(c)
			return
		}
		e.afterValueChar(c, out)
	case psPrimSkip:
		if c >= 'a' && c <= 'z' {
			return
		}
		e.afterValueChar(c, out)
	case psDone:
	}
}

// ── 行渲染 ──

// emitKeyLine 在 obj 内 key 解析完毕时调用，写出 "<lf><indent>key:" trước缀.
// 裸流模式下không写 key trước缀（key đượcghi chép在 keyBuf trong供 beginString 判断）.
func (e *jsonFieldExtractor) emitKeyLine(out *strings.Builder, key string) {
	if e.cfg.nakedKey != "" {
		return
	}
	if !e.started {
		if e.cfg.header != "" {
			out.WriteString(e.cfg.header)
			out.WriteByte('\n')
		}
		e.started = true
	} else {
		out.WriteByte('\n')
	}
	e.writeIndent(out)
	out.WriteString(key)
	out.WriteByte(':')
}

// emitArrayItem 在 arr 内每个元素起始时调用，写出 "<lf><indent>-".primitive
// 元素紧跟空格再 emit 值;struct 元素由tiếp theo嵌套自然换行xử lý.
func (e *jsonFieldExtractor) emitArrayItem(out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		return
	}
	if !e.started {
		if e.cfg.header != "" {
			out.WriteString(e.cfg.header)
			out.WriteByte('\n')
		}
		e.started = true
	} else {
		out.WriteByte('\n')
	}
	e.writeIndent(out)
	out.WriteByte('-')
}

// ── value 起始 ──

func (e *jsonFieldExtractor) beginString(out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		// 裸流:仅顶层 obj trong目标 key  string 值才xuất
		if e.cfg.nakedKey == e.keyBuf.String() && len(e.stack) == 1 && e.stack[0] == 'O' {
			e.state = psStringStream
		} else {
			e.state = psStringSkip
		}
		e.escape = false
		e.uHex = nil
		return
	}
	// 通用:obj 字段紧跟 "key: "（đã emit "key:"，再补空格）;arr 元素紧跟 "- "
	if e.parent() == 'A' {
		e.emitArrayItem(out)
		out.WriteByte(' ')
	} else {
		out.WriteByte(' ')
	}
	e.state = psStringStream
	e.escape = false
	e.uHex = nil
}

func (e *jsonFieldExtractor) beginNumber(first byte, out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		e.state = psNumberSkip
		return
	}
	if e.parent() == 'A' {
		e.emitArrayItem(out)
		out.WriteByte(' ')
	} else {
		out.WriteByte(' ')
	}
	out.WriteByte(first)
	e.state = psNumberStream
}

func (e *jsonFieldExtractor) beginPrim(first byte, out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		e.state = psPrimSkip
		return
	}
	if e.parent() == 'A' {
		e.emitArrayItem(out)
		out.WriteByte(' ')
	} else {
		out.WriteByte(' ')
	}
	out.WriteByte(first)
	e.state = psPrimStream
}

func (e *jsonFieldExtractor) beginNested(kind byte, out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		// 裸流模式không展开嵌套;用栈深度跟踪到khớp } / ]
		e.push(kind)
		if kind == 'O' {
			e.state = psBeforeKey
		} else {
			e.state = psBeforeValue
		}
		return
	}
	// 通用模式:arr 元素是嵌套cấu trúc时，先 emit 单独一行 "<indent>-"
	// （obj key  ":" 之saukhông có空格，让嵌套子 key 自然换行到下一行）
	if e.parent() == 'A' {
		e.emitArrayItem(out)
	}
	e.push(kind)
	if kind == 'O' {
		e.state = psBeforeKey
	} else {
		e.state = psBeforeValue
	}
}

// closeContainer xử lý } 或 ].
func (e *jsonFieldExtractor) closeContainer(out *strings.Builder) {
	e.pop()
	if len(e.stack) == 0 {
		// 空 args（如 novel_context không传参）phòng hờ:emitKeyLine 没机会xuất header，
		// 这里补一次，避免落到"既没标题也没内容".
		if !e.started && e.cfg.nakedKey == "" && e.cfg.header != "" {
			out.WriteString(e.cfg.header)
			out.WriteByte('\n')
			e.started = true
		}
		// 收尾换行让面板với下一段xuất之间有清晰边界
		if e.started {
			out.WriteByte('\n')
		}
		e.state = psDone
		e.done = true
		return
	}
	if e.parent() == 'O' {
		e.state = psBeforeKey
	} else {
		e.state = psBeforeValue
	}
}

// ── string 流式 ──

func (e *jsonFieldExtractor) handleStringByte(c byte, out *strings.Builder, skipping bool) {
	if e.uHex != nil {
		e.uHex = append(e.uHex, c)
		if len(e.uHex) == 4 {
			if r, ok := parseHex4(e.uHex); ok && !skipping {
				var buf [4]byte
				n := utf8.EncodeRune(buf[:], r)
				out.Write(buf[:n])
			}
			e.uHex = nil
		}
		return
	}
	if e.escape {
		e.escape = false
		if !skipping {
			writeEscapedByte(out, c)
		}
		if c == 'u' {
			e.uHex = make([]byte, 0, 4)
		}
		return
	}
	if c == '\\' {
		e.escape = true
		return
	}
	if c == '"' {
		e.afterValueDone()
		return
	}
	if !skipping {
		out.WriteByte(c)
	}
}

func writeEscapedByte(out *strings.Builder, c byte) {
	switch c {
	case 'n':
		out.WriteByte('\n')
	case 't':
		out.WriteByte('\t')
	case 'r':
		out.WriteByte('\r')
	case '"':
		out.WriteByte('"')
	case '\\':
		out.WriteByte('\\')
	case '/':
		out.WriteByte('/')
	case 'b', 'f':
		// 退格 / 换页:忽略
	case 'u':
		// 由调用方建立 uHex 缓冲;此处khôngxuất
	default:
		out.WriteByte('\\')
		out.WriteByte(c)
	}
}

// ── 收尾 ──

// afterValueDone string 闭合（读到结尾 `"`）sau转移到下一态.
func (e *jsonFieldExtractor) afterValueDone() {
	e.escape = false
	e.uHex = nil
	if len(e.stack) == 0 {
		e.state = psDone
		e.done = true
		return
	}
	if e.parent() == 'O' {
		e.state = psBeforeKey
	} else {
		e.state = psBeforeValue
	}
}

// afterValueChar number / primitive "kết thúc字符"đãđược读到时按字符决定下一态.
// 这个字符可能是 , / } / ] / 空白，由本hàm转发分发.
func (e *jsonFieldExtractor) afterValueChar(c byte, out *strings.Builder) {
	switch c {
	case '}', ']':
		e.closeContainer(out)
	case ',', ' ', '\t', '\n', '\r':
		if len(e.stack) == 0 {
			e.state = psDone
			e.done = true
			return
		}
		if e.parent() == 'O' {
			e.state = psBeforeKey
		} else {
			e.state = psBeforeValue
		}
	}
}

// ── công cụ ──

func isNumberByte(c byte) bool {
	switch c {
	case '0', '1', '2', '3', '4', '5', '6', '7', '8', '9',
		'-', '+', '.', 'e', 'E':
		return true
	}
	return false
}

func parseHex4(b []byte) (rune, bool) {
	var r rune
	for _, d := range b {
		var v rune
		switch {
		case d >= '0' && d <= '9':
			v = rune(d - '0')
		case d >= 'a' && d <= 'f':
			v = rune(d-'a') + 10
		case d >= 'A' && d <= 'F':
			v = rune(d-'A') + 10
		default:
			return 0, false
		}
		r = r*16 + v
	}
	return r, true
}
