package imp

import (
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/utils"
)

// Mặc định regex tiêu đề chương. Phủ qua các mẫu tiếng Trung phổ biến (Chương N/hồi/thoại/tập/tiết/màn、Tập N、tự chương/nhập đề/vĩ thanh/phiên ngoại/ngoại truyện v.v.)
// và tiếng Anh (Chapter N、Prologue、Epilogue), tương thích tiền tố tiêu đề Markdown (# / ##),
// tiền tố kiểu txt Qidian 「Chính văn Chương N」, và các tiêu đề bọc trong【】〖〗.
//
// Các nhóm đặt tên: nhóm phụ đề ưu tiên trước nhóm từ khóa (khi trích xuất, quay lui theo thứ tự priority):
//   - cn    phụ đề chương đánh số (văn bản sau Chương X/hồi/thoại/tập/tiết/màn)
//   - vol   phụ đề tập độc lập (văn bản sau Quyển X)
//   - sp    phụ đề đơn nguyên đặc biệt (văn bản sau tự chương/nhập đề/vĩ thanh/phiên ngoại)
//   - en    phụ đề chương tiếng Anh (văn bản sau Chapter X / Prologue / Epilogue)
//   - spkw  từ khóa đơn nguyên đặc biệt (dùng làm tiêu đề khi không có phụ đề, như「nhập đề」「phiên ngoại」)
//   - enkw  từ khóa đơn nguyên đặc biệt tiếng Anh (dùng làm tiêu đề khi không có phụ đề, như「Prologue」)

// ws là nội dung lớp ký tự: khoảng trắng ASCII + khoảng trắng toàn giác. \s của Go RE2 chỉ chứa khoảng trắng ASCII,
// nhưng văn bản tiếng Trung thường dùng U+3000 để phân cách tiêu đề (ví dụ「Chương nhất Phong khởi」).
const ws = `\s\x{3000}`

// cnNum là các ký tự số có thể dùng cho số chương: Ả Rập / toàn giác / viết thường tiếng Trung / viết hoa tiếng Trung phồn thể (nhất nhị tam…vạn cá).
const cnNum = `零〇○０１２３４５６７８９十百千万兩壹贰叁参肆伍陆陆柒捌玖拾佰仟萬两\d`

// sub là bắt phụ đề: lấy đến cuối dòng, nhưng không nuốt ký tự bọc phải（】』）, để cho đóng ngoặc tùy chọn ở cuối.
const sub = `[^\]】』\n]*`

var defaultChapterRegex = regexp.MustCompile(
	`(?im)^#{0,2}[`+ws+`]*(?:正文[`+ws+`]*)?[【〖]?[`+ws+`]*(?:`+
		`第\s*(?:[`+cnNum+`]+)\s*(?:章|回|话|卷|节|幕)`+
		`(?:[：:：\.\．`+ws+`]+(?P<cn>`+sub+`))?`+
		`|`+
		`卷\s*(?:[`+cnNum+`]+)`+
		`(?:[：:：\.\．`+ws+`]+(?P<vol>`+sub+`))?`+
		`|`+
		`(?P<spkw>序章|序幕|楔子|引子|前言|序言|尾声|终章|后记|番外|外传)`+
		`(?:[：:：\.\．`+ws+`]+(?P<sp>`+sub+`))?`+
		`|`+
		`(?:Chapter\s+(?:\d+|[IVXLCDM]+)|(?P<enkw>Prologue|Epilogue))`+
		`(?:[：:：\.\．`+ws+`]+(?P<en>`+sub+`))?`+
		`)[`+ws+`]*[】』]?[`+ws+`]*$`,
)

// SplitFile cắt một tệp văn bản thành danh sách chương.
func SplitFile(path string) ([]Chapter, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read source: %w", err)
	}
	text := utils.DecodeText(data)
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("source file is empty: %s", path)
	}
	return splitText(text, defaultChapterRegex), nil
}

// splitText là phiên bản hàm thuần để cắt, tiện cho unit test.
func splitText(text string, pattern *regexp.Regexp) []Chapter {
	lines := strings.Split(text, "\n")
	type marker struct {
		line  int
		title string
	}
	var marks []marker
	for i, ln := range lines {
		if loc := pattern.FindStringSubmatchIndex(ln); loc != nil {
			marks = append(marks, marker{line: i, title: extractTitle(ln, pattern, loc, len(marks)+1)})
		}
	}
	if len(marks) == 0 {
		return nil
	}

	chapters := make([]Chapter, 0, len(marks))
	for i, m := range marks {
		end := len(lines)
		if i+1 < len(marks) {
			end = marks[i+1].line
		}
		body := strings.Join(lines[m.line+1:end], "\n")
		body = stripTrailingNoise(body)
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		chapters = append(chapters, Chapter{Title: m.title, Content: body})
	}
	return chapters
}

// extractTitle trích xuất tiêu đề chương từ dòng khớp; ưu tiên lấy nhóm bắt theo tên, nếu không thì quay lui sang số chương giữ chỗ.
func extractTitle(line string, pattern *regexp.Regexp, loc []int, fallbackNum int) string {
	subnames := pattern.SubexpNames()
	priority := []string{"cn", "vol", "sp", "en", "spkw", "enkw"}
	for _, name := range priority {
		idx := pattern.SubexpIndex(name)
		if idx <= 0 {
			continue
		}
		if loc[2*idx] < 0 {
			continue
		}
		if t := strings.TrimSpace(line[loc[2*idx]:loc[2*idx+1]]); t != "" {
			return t
		}
	}
	// Dự phòng: lấy nhóm bắt đầu tiên không rỗng (phòng vệ, nhóm đặt tên của regex mặc định đã phủ các nhánh)
	for i := 1; i < len(subnames); i++ {
		if loc[2*i] < 0 {
			continue
		}
		if t := strings.TrimSpace(line[loc[2*i]:loc[2*i+1]]); t != "" {
			return t
		}
	}
	return fmt.Sprintf("Chương %d", fallbackNum)
}

// stripTrailingNoise loại bỏ nhiễu cuối tệp phổ biến (như trailer giấy phép Project Gutenberg).
var trailerRe = regexp.MustCompile(`(?im)^\s*Project Gutenberg(?:\(TM\)|™)?[\s\S]*$`)

func stripTrailingNoise(content string) string {
	if loc := trailerRe.FindStringIndex(content); loc != nil {
		return strings.TrimRight(content[:loc[0]], " \t\n")
	}
	return content
}
