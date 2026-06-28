package host

import (
	"strings"
	"unicode/utf8"
)

// toolDisplays cấu hình chiến lược hiển thị của mỗi công cụ trên bảng dòng.
// Công cụ không có trong bảng này không tham gia render
// dòng (observer trực tiếp loại bỏ DeltaToolCall).
//
// Chế độ chung (nakedKey rỗng): tokenizer render args JSON đầu ra của LLM thành dạng thụt lề
// văn bản "key: value", đối tượng/mảng lồng nhau thụt lề theo cấp, string/number/bool xuất dòng.
// Hoàn toàn tách biệt với schema — LLM xuất thêm trường nào thì trên bảng thêm dòng đó, không cần đổi code.
//
// Chế độ dòng thô (nakedKey không rỗng): chỉ xuất nguyên bản giá trị string của trường
// đích ở tầng cao nhất, các trường khác bỏ qua hết. Dùng cho draft_chapter,
// để markdown cả chương không bị trang trí thành "content: # …".
// header luôn bắt đầu bằng "✻": đây là tiền tố quy ước của TUI renderStreamContent
// đi đường dẫn highlight renderAgentBlock (✻ vàng + label nền xanh nhạt gạch dưới xanh
// + dim gạch ngang), nhất quán với fallback header (streamHeaderFallback); đổi thành
// văn bản thường sẽ rơi vào đường dẫn nội dung dùng màu mặc định terminal, title không còn nổi bật.
var toolDisplays = map[string]toolDisplay{
	"draft_chapter": {nakedKey: "content"},

	"plan_chapter":        {header: "✻ Lên kế hoạch"},
	"edit_chapter":        {header: "✻ Tra chuốt"},
	"commit_chapter":      {header: "✻ Gửi chương"},
	"save_review":         {header: "✻ Xem xet"},
	"save_arc_summary":    {header: "✻ Tóm tắt chuỗi"},
	"save_volume_summary": {header: "✻ Tóm tắt tập"},
	"save_foundation":     {header: "✻ Thiết lập"},
	"read_chapter":        {header: "✻ Đọc chương"},
	"check_consistency":   {header: "✻ Kiểm tra nhất quán"},
	"novel_context":       {header: "✻ Truy vấn ngữ cảnh"},
}

type toolDisplay struct {
	header   string
	nakedKey string
}

// jsonFieldExtractor là tokenizer JSON dòng. Quét từng byte điều khiển trạng thái,
// chuyển args công cụ của LLM thành văn bản đọc được. Một phiên bản chỉ phục vụ
// một lần gọi công cụ; sau khi container tầng cao nhất đóng, Done()=true.
type jsonFieldExtractor struct {
	cfg toolDisplay

	state pState
	stack []byte // Ngăn xếp container: 'O' obj / 'A' arr

	keyBuf strings.Builder

	escape bool
	uHex   []byte

	started bool // Đã emit bất kỳ ký tự nào chưa (dùng cho xuống dòng giữa header và key đầu tiên)

	done bool
}

type pState int

const (
	psRoot         pState = iota
	psBeforeKey           // Trong obj: chờ key tiếp theo hoặc }
	psInKey               // Trong obj: parse key
	psAfterKey            // Trong obj: chờ :
	psBeforeValue         // Chờ ký tự bắt đầu value
	psStringStream        // Giá trị string, emit cooked ký tự dòng
	psStringSkip          // Giá trị string, bỏ qua (chế độ dòng thô, trường không phải đích)
	psNumberStream        // Số, emit dòng
	psNumberSkip          // Số, bỏ qua
	psPrimStream          // true/false/null, emit dòng
	psPrimSkip            // true/false/null, bỏ qua
	psDone                // Container tầng cao nhất đã đóng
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

// ── Ngăn xếp container / Thụt lề ──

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

// writeIndent viết thụt lề hiện tại. Độ sâu = số tầng lồng = len(stack)-1
// (bên trong container root không thụt lề).
func (e *jsonFieldExtractor) writeIndent(out *strings.Builder) {
	depth := len(e.stack) - 1
	for range depth {
		out.WriteString("  ")
	}
}

// ── Máy trạng thái ──

func (e *jsonFieldExtractor) step(c byte, out *strings.Builder) {
	switch e.state {
	case psRoot:
		switch c {
		case '{':
			e.push('O')
			e.state = psBeforeKey
		case '[':
			// Thực tế không xảy ra (tool args luôn là obj); dung thai: khi root là arr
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

// ── Render dòng ──

// emitKeyLine được gọi khi key trong obj parse xong, viết tiền tố "<lf><indent>key:".
// Chế độ dòng thô không viết tiền tố key (key được ghi trong keyBuf để beginString kiểm tra).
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

// emitArrayItem được gọi khi mỗi phần tử trong arr bắt đầu, viết "<lf><indent>-".
// Phần tử primitive theo sau khoảng trắng rồi emit giá trị; phần tử struct
// do lồng nhau tiếp theo tự động xuống dòng xử lý.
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

// ── Bắt đầu value ──

func (e *jsonFieldExtractor) beginString(out *strings.Builder) {
	if e.cfg.nakedKey != "" {
		// Dòng thô: chỉ xuất giá trị string của key đích trong obj tầng cao nhất
		if e.cfg.nakedKey == e.keyBuf.String() && len(e.stack) == 1 && e.stack[0] == 'O' {
			e.state = psStringStream
		} else {
			e.state = psStringSkip
		}
		e.escape = false
		e.uHex = nil
		return
	}
	// Chung: trường obj theo sau "key: " (đã emit "key:", thêm khoảng trắng); phần tử arr theo sau "- "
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
		// Chế độ dòng thô không mở rộng lồng nhau; dùng chiều sâu ngăn xếp
		// theo dõi đến } / ] tương ứng
		e.push(kind)
		if kind == 'O' {
			e.state = psBeforeKey
		} else {
			e.state = psBeforeValue
		}
		return
	}
	// Chế độ chung: khi phần tử arr là struct lồng nhau, emit dòng riêng "<indent>-"
	// (sau ":" của key obj không có khoảng trắng, để sub-key lồng nhau tự xuống dòng tiếp)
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

// closeContainer xử lý } hoặc ].
func (e *jsonFieldExtractor) closeContainer(out *strings.Builder) {
	e.pop()
	if len(e.stack) == 0 {
		// Args rỗng (như novel_context không truyền tham số) dự phòng: emitKeyLine
		// không có cơ hội xuất header, bổ sung ở đây để không rơi vào
		// "vừa không có tiêu đề vừa không có nội dung".
		if !e.started && e.cfg.nakedKey == "" && e.cfg.header != "" {
			out.WriteString(e.cfg.header)
			out.WriteByte('\n')
			e.started = true
		}
		// Xuống dòng kết thúc để ranh giới giữa bảng và đoạn xuất tiếp theo rõ ràng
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

// ── String dòng ──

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
		// Xóa lùi / Nạp trang: bỏ qua
	case 'u':
		// Bên gọi tạo bộ đệm uHex; ở đây không xuất
	default:
		out.WriteByte('\\')
		out.WriteByte(c)
	}
}

// ── Kết thúc ──

// afterValueDone chuyển sang trạng thái tiếp sau khi string đóng (đọc đến `"` kết thúc).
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

// afterValueChar khi "ký tự kết thúc" của number / primitive đã được đọc,
// quyết định trạng thái tiếp theo theo ký tự đó.
// Ký tự này có thể là , / } / ] / khoảng trắng, do hàm này phân phối chuyển tiếp.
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

// ── Tiện ích ──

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
