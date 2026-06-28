package utils

import "strings"

// JSONFieldExtractor tu manh JSON luongs trich xuat gia tri chuoi cua truong chi dinh.
//
// Khi LLM luongs sinh tool call, tham so den tung doan (OpenAI/Anthropic)
// hoac mot lan den (Gemini). Trich xuat nay dung may trang thai quet tung ky tu,
// khi phat hien key muc tieu thi trich xuat gia tri chuoi cua no, xu ly ky tu thoat JSON.
type JSONFieldExtractor struct {
	key      string // Khop muc tieu, vi du `"content"` hoac `"task"`
	state    extractState
	matchPos int
	escape   bool
	buf      strings.Builder
}

type extractState int

const (
	stateScan    extractState = iota // Quet, tim key muc tieu
	stateColon                       // Da khop key, cho dau hai cham va ngoac kep bat dau
	stateExtract                     // Dang trich xuat gia tri chuoi
)

func NewFieldExtractor(fieldName string) *JSONFieldExtractor {
	return &JSONFieldExtractor{key: `"` + fieldName + `"`}
}

// Feed xu ly mot doan delta, tra ve van ban da trich xuat (co the rong).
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
		// Bo qua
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

// Reset dat lai trang thai (goi khi bat dau vong tin nhan LLM moi).
func (e *JSONFieldExtractor) Reset() {
	e.state = stateScan
	e.matchPos = 0
	e.escape = false
}

// ThinkingSep la ky tu phan cach giua van ban suy nghi va van ban chinh.
// StreamFilter chen ky tu nay truoc doan van ban suy nghi, TUI dua vao do chuyen kieu render.
const ThinkingSep = "\x02"

// StreamFilter phan biet phan hoi van ban va goi cong cu JSON cua SubAgent.
// Phan hoi van bao duoc danh dau la noi dung suy nghi (tu tien ThinkingSep); goi cong cu JSON chi trich xuat truong chi dinh.
//
// Co so phan doan: gap { vao che do JSON (theo doi do sau ngoac nhon),
// do sau ve 0 thi quay ve che do van ban.
type StreamFilter struct {
	fieldExt   *JSONFieldExtractor
	mode       filterMode
	braceDepth int
	inString   bool // O trong chuoi JSON (ngoac nhon khong tinh)
	escJSON    bool // Ky tu thoat trong chuoi JSON
	thinking   bool // Hien dang o doan van ban suy nghi
	buf        strings.Builder
}

type filterMode int

const (
	filterText filterMode = iota // Phan hoi van ban, truyen thang
	filterJSON                   // Goi cong cu JSON, trich xuat truong muc tieu
)

func NewStreamFilter(fieldName string) *StreamFilter {
	return &StreamFilter{fieldExt: NewFieldExtractor(fieldName)}
}

// Feed xu ly mot doan delta, tra ve van ban co the hien thi.
// Phan hoi van bao xuat truc tiep; gia tri truong muc tieu trong JSON duoc trich xuat xuat; cau truc JSON con lai loai bo.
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

// feedExtractor dua tung ky tu vao fieldExt, ket qua trich xuat ghi vao buf.
func (f *StreamFilter) feedExtractor(r rune) {
	if text := f.fieldExt.Feed(string(r)); text != "" {
		f.buf.WriteString(text)
	}
}

// trackBraces theo doi do sau ngoac nhon JSON, do sau ve 0 thi chuyen lai che do van ban.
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

// Reset dat lai trang thai.
func (f *StreamFilter) Reset() {
	f.mode = filterText
	f.braceDepth = 0
	f.inString = false
	f.escJSON = false
	f.thinking = false
	f.fieldExt.Reset()
}
