package exp

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

// chapterTitleIndex: cho số chương, tra tiêu đề; thiếu trả xâu rỗng.
type chapterTitleIndex map[int]string

func buildTitleIndex(outline []domain.OutlineEntry) chapterTitleIndex {
	idx := make(chapterTitleIndex, len(outline))
	for _, e := range outline {
		if e.Title != "" {
			idx[e.Chapter] = e.Title
		}
	}
	return idx
}

// chapterLocation là thuộc của một chương trong đại cương phân tầng. Chỉ giữ
// thông tin tập cần cho định dạng xuất — chuỗi không đưa vào xuất (góc nhìn
// độc giả, chuỗi là cấu trúc nội bộ quá chi tiết).
type chapterLocation struct {
	VolumeIdx       int
	VolumeTitle     string
	IsFirstOfVolume bool
}

// buildLocations xây {số chương -> location} theo thứ tự chương toàn cục
// của đại cương phân tầng. Số chương được dựng lại theo quy tắc tương tự
// FlattenOutline (tích lũy tuần tự trong tập-trong-chuỗi), để khớp với
// Progress.CompletedChapters. Lớp chuỗi vẫn phải duyệt (bắt buộc để tính
// số chương toàn cục), nhưng không đưa vào location — xuất chỉ chèn phân
// cách ở đầu tập.
func buildLocations(volumes []domain.VolumeOutline) map[int]chapterLocation {
	if len(volumes) == 0 {
		return nil
	}
	locs := make(map[int]chapterLocation)
	ch := 0
	for _, v := range volumes {
		firstOfVol := true
		for _, a := range v.Arcs {
			for range a.Chapters {
				ch++
				locs[ch] = chapterLocation{
					VolumeIdx:       v.Index,
					VolumeTitle:     v.Title,
					IsFirstOfVolume: firstOfVol,
				}
				firstOfVol = false
			}
		}
	}
	return locs
}

// chapterHeaderRe khớp dòng tiêu đề Markdown có số chương (# Chương N / ## Chương 12 ...).
var chapterHeaderRe = regexp.MustCompile(`^#+\s+Chương.+?`)

// atxTitleRe trích phần văn bản của tiêu đề ATX (# tiêu đề).
var atxTitleRe = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*$`)

// stripChapterTitleHeader nếu dòng đầu trùng với tiêu đề thống nhất do bộ xuất
// sinh thì lược bỏ. Hai trường hợp: ① "# Chương N …" (có số chương); ② tiêu đề
// markdown mà văn bản trùng đúng tiêu đề chương (writer hay viết tên chương thuần
// lên dòng đầu nội dung, ví dụ "# Thôn làng nổi", trùng lặp với "Chương N  Thôn làng
// nổi" do bộ xuất sinh). Các h1 khác (như "# Bản tự") xem là phần nội dung, giữ lại.
// Caller chịu TrimSpace trước, nên dòng trống đầu không nằm trong phạm vi xem xét.
func stripChapterTitleHeader(content, title string) string {
	first, rest, hasNewline := strings.Cut(content, "\n")
	if !isChapterTitleLine(first, title) {
		return content
	}
	if !hasNewline {
		return ""
	}
	return strings.TrimLeft(rest, "\n")
}

func isChapterTitleLine(line, title string) bool {
	if chapterHeaderRe.MatchString(line) {
		return true
	}
	if title = strings.TrimSpace(title); title == "" {
		return false
	}
	m := atxTitleRe.FindStringSubmatch(line)
	return len(m) == 2 && strings.TrimSpace(m[1]) == title
}

// renderTXT ghép nối văn bản cuối cùng.
//
// Thứ tự chương do chapters quyết định (caller đã sắp tăng dần, loại trùng).
// bodies/titleIdx/locations đều xử lý "thiếu thì hạ cấp": thiếu tiêu đề chỉ
// xuất "Chương N"; thiếu location phân tầng thì coi như đại cương phẳng.
func renderTXT(
	novelName string,
	chapters []int,
	titleIdx chapterTitleIndex,
	locations map[int]chapterLocation,
	bodies map[int]string,
) string {
	var b strings.Builder

	if name := strings.TrimSpace(novelName); name != "" {
		b.WriteString("«")
		b.WriteString(name)
		b.WriteString("»\n\n")
	}

	useLayered := len(locations) > 0

	for i, ch := range chapters {
		if useLayered {
			if loc, ok := locations[ch]; ok && loc.IsFirstOfVolume {
				b.WriteString("\n═══════════════════════════════════════════\n")
				fmt.Fprintf(&b, "           Tập %d  %s\n", loc.VolumeIdx, strings.TrimSpace(loc.VolumeTitle))
				b.WriteString("═══════════════════════════════════════════\n\n")
			}
		}

		title := strings.TrimSpace(titleIdx[ch])
		if title != "" {
			fmt.Fprintf(&b, "Chương %d  %s\n\n", ch, title)
		} else {
			fmt.Fprintf(&b, "Chương %d\n\n", ch)
		}

		body := stripChapterTitleHeader(strings.TrimSpace(bodies[ch]), title)
		b.WriteString(body)
		b.WriteString("\n")
		if i < len(chapters)-1 {
			b.WriteString("\n\n")
		}
	}
	return b.String()
}
