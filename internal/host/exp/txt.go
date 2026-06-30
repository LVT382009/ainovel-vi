package exp

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// chapterTitleIndex tìm tiêu đề theo chương số, thiếu trả về chuỗi rỗng.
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

// chapterLocation là chương đó trong đại cương phân tầng thuộc về. Chỉ giữ thông tin tập cho định dạng xuất — 
// chuỗi không đưa vào xuất (dưới góc nhìn độc giả chuỗi là quá chi tiết nội bộ cấu trúc).
type chapterLocation struct {
	VolumeIdx int
	VolumeTitle string
	IsFirstOfVolume bool
}

// buildLocations theo thứ tự đại cương phân tầng toàn bộ chương xây dựng {chương -> location}.
// Số chương được xây lại theo cùng quy tắc FlattenOutline (tập trong chuỗi trong thứ tự tăng dần),
// để giữ nhất quán với số chương Progress.CompletedChapters. Chuỗi vẫn cần duyệt qua (bắt buộc để tính số chương toàn cục),
// nhưng không đưa vào location — xuất chỉ chèn phân cách ở đầu tập.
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
					VolumeIdx: v.Index,
					VolumeTitle: v.Title,
					IsFirstOfVolume: firstOfVol,
				}
				firstOfVol = false
			}
		}
	}
	return locs
}

// chapterHeaderRe khớp dòng đầu tiêu đề Markdown có số chương (# Chương N / ## Chương 12 ...).
var chapterHeaderRe = regexp.MustCompile(`^#+\s+第.+?章`)

// atxTitleRe trích xuất phần văn bản tiêu đề ATX (# tiêu đề).
var atxTitleRe = regexp.MustCompile(`^#{1,6}\s+(.+?)\s*$`)

// stripChapterTitleHeader nếu dòng đầu là sẽ với bộ xuất nhất tiêu đề lặp lại chương tiêu đề thì loại bỏ.
// Hai trường hợp: ① "# Chương N ..." (có số chương); ② tiêu đề markdown mà văn bản đúng là tiêu đề chương
// (writer thường viết tên chương thuần dưới dạng dòng đầu văn bản, như "# Biên thôn phù sinh", với bộ xuất tạo
// "Chương N Biên thôn phù sinh" lặp lại). Các h1 khác (như "# Tự chương") xem là một phần văn bản, giữ lại.
// Bên gọi chịu trách trimSpace trước, nên dòng trống trước xuất không nằm trong phạm vi xem xét.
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

// renderTXT nối văn bản cuối cùng.
//
// thứ tự chương do chapters quyết định (bên gọi đã sắp xếp theo số chương tăng dần và loại trùng lặp). bodies/titleIdx/locations
// đều xử lý theo "thiếu thì hạ cấp": thiếu tiêu đề chỉ xuất "Chương N"; thiếu phân tầng định vị thì xem như đại cương phẳng.
func renderTXT(
	novelName string,
	chapters []int,
	titleIdx chapterTitleIndex,
	locations map[int]chapterLocation,
	bodies map[int]string,
) string {
	var b strings.Builder

	if name := strings.TrimSpace(novelName); name != "" {
		b.WriteString("")
		b.WriteString(name)
		b.WriteString("\n\n")
	}

	useLayered := len(locations) > 0

	for i, ch := range chapters {
		if useLayered {
			if loc, ok := locations[ch]; ok && loc.IsFirstOfVolume {
				b.WriteString("\n═══════════════════════════════════════════\n")
				fmt.Fprintf(&b, " Tập %d %s\n", loc.VolumeIdx, strings.TrimSpace(loc.VolumeTitle))
				b.WriteString("═══════════════════════════════════════════\n\n")
			}
		}

		title := strings.TrimSpace(titleIdx[ch])
		if title != "" {
			fmt.Fprintf(&b, "Chương %d %s\n\n", ch, title)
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
