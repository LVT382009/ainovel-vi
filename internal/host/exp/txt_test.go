package exp

import (
	"strings"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

func TestStripChapterTitleHeader(t *testing.T) {
	cases := []struct {
		name  string
		in    string
		title string
		want  string
	}{
		{"plain body untouched", "Hắn nhìn ra ngoài cửa sổ.", "Người về đêm mưa", "Hắn nhìn ra ngoài cửa sổ."},
		{"strip h1 vietnamese title", "# Chương 1  Người về đêm mưa\n\nHắn nhìn ra ngoài cửa sổ.", "Người về đêm mưa", "Hắn nhìn ra ngoài cửa sổ."},
		{"strip h2 with chapter token", "## Chương 2\n\nHắn nhìn ra ngoài cửa sổ.", "", "Hắn nhìn ra ngoài cửa sổ."},
		{"keep body even if no header", "Văn bản câu đầu tiên.\nCâu thứ hai.", "", "Văn bản câu đầu tiên.\nCâu thứ hai."},
		{"do not strip non-chapter heading", "# Tự chương\nHắn nhìn ra ngoài cửa sổ.", "Làng ven biên", "# Tự chương\nHắn nhìn ra ngoài cửa sổ."},
		{"single line header only", "# Chương 1", "", ""},
		// writer coi tên chương thuần túy là tiêu đề ghi vào dòng đầu → trùng với tiêu đề thống nhất của bộ xuất, cần lược bỏ
		{"strip h1 matching chapter title", "# Làng ven biên\n\nTrời chưa sáng.", "Làng ven biên", "Trời chưa sáng."},
		// dòng đầu h1 nhưng nội dung không bằng tiêu đề chương hiện tại → coi là văn bản, giữ nguyên
		{"keep h1 not matching title", "# Tiêu đề phụ khác\nVăn bản.", "Làng ven biên", "# Tiêu đề phụ khác\nVăn bản."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := stripChapterTitleHeader(c.in, c.title)
			if got != c.want {
				t.Fatalf("stripChapterTitleHeader\nin   = %q\ntitle= %q\nwant = %q\ngot  = %q", c.in, c.title, c.want, got)
			}
		})
	}
}

func TestBuildTitleIndex(t *testing.T) {
	outline := []domain.OutlineEntry{
		{Chapter: 1, Title: "Người về đêm mưa"},
		{Chapter: 2, Title: ""}, // tiêu đề trống cần lọc
		{Chapter: 3, Title: "Bình minh"},
	}
	idx := buildTitleIndex(outline)
	if got := idx[1]; got != "Người về đêm mưa" {
		t.Errorf("ch1 title: got %q want Người về đêm mưa", got)
	}
	if _, ok := idx[2]; ok {
		t.Errorf("ch2 should be absent (empty title)")
	}
	if got := idx[3]; got != "Bình minh" {
		t.Errorf("ch3 title: got %q want Bình minh", got)
	}
}

func TestBuildLocations(t *testing.T) {
	volumes := []domain.VolumeOutline{
		{Index: 1, Title: "Khởi nguyên", Arcs: []domain.ArcOutline{
			{Index: 1, Title: "Thiếu niên lần đầu xuất hiện", Chapters: []domain.OutlineEntry{{}, {}}}, // 2 chương
			{Index: 2, Title: "Thử luyện tông môn", Chapters: []domain.OutlineEntry{{}}},               // 1 chương
		}},
		{Index: 2, Title: "Trỗi dậy", Arcs: []domain.ArcOutline{
			{Index: 1, Title: "Trận đầu", Chapters: []domain.OutlineEntry{{}}},
		}},
	}
	locs := buildLocations(volumes)

	// chỉ kiểm tra thuộc volume: chuỗi không vào location, nhưng tầng chuỗi vẫn tham gia cộng dồn số chương toàn cục.
	if loc := locs[1]; !loc.IsFirstOfVolume || loc.VolumeIdx != 1 {
		t.Errorf("ch1 should be first of volume 1: %+v", loc)
	}
	if loc := locs[2]; loc.IsFirstOfVolume || loc.VolumeIdx != 1 {
		t.Errorf("ch2 should be volume 1, not first: %+v", loc)
	}
	// ch3 là chương đầu của chuỗi 2, nhưng vẫn trong volume 1 → không phải đầu volume.
	if loc := locs[3]; loc.IsFirstOfVolume || loc.VolumeIdx != 1 {
		t.Errorf("ch3 (arc 2, same volume) should not be first of volume: %+v", loc)
	}
	if loc := locs[4]; !loc.IsFirstOfVolume || loc.VolumeIdx != 2 {
		t.Errorf("ch4 should start volume 2: %+v", loc)
	}
}

func TestRenderTXT_TitleAndChapter(t *testing.T) {
	got := renderTXT(
		"Vệt sáng",
		[]int{1, 2},
		chapterTitleIndex{1: "Người về đêm mưa", 2: "Bình minh"},
		nil,
		map[int]string{
			1: "# Chương 1 Người về đêm mưa\n\nHắn nhìn ra ngoài cửa sổ.",
			2: "Cô ấy mở cửa.",
		},
	)
	if !strings.HasPrefix(got, "《Vệt sáng》\n\n") {
		t.Errorf("missing book title at start:\n%s", got)
	}
	// premise không vào xuất: sau tên sách phải là chương trực tiếp, không chèn tóm tắt trước đó
	if !strings.Contains(got, "Chương 1  Người về đêm mưa") {
		t.Errorf("missing ch1 header")
	}
	if !strings.Contains(got, "Hắn nhìn ra ngoài cửa sổ.") {
		t.Errorf("missing ch1 body")
	}
	if strings.Contains(got, "# Chương 1") {
		t.Errorf("body markdown header not stripped:\n%s", got)
	}
	if !strings.Contains(got, "Chương 2  Bình minh") {
		t.Errorf("missing ch2 header")
	}
}

func TestRenderTXT_EmptyNovelNameNoTitleLine(t *testing.T) {
	got := renderTXT(
		"",
		[]int{1},
		chapterTitleIndex{1: "Người về đêm mưa"},
		nil,
		map[int]string{1: "Văn bản."},
	)
	if strings.Contains(got, "《") {
		t.Errorf("should not contain book title brackets: %s", got)
	}
	if !strings.HasPrefix(got, "Chương 1  Người về đêm mưa") {
		t.Errorf("expect chapter header at very start: %s", got)
	}
}

// TestRenderTXT_LayeredVolume kiểm tra phân cấp đại cương chỉ chèn phân cách volume ở đầu volume, phân cách chuỗi không bao giờ xuất hiện
// （issue #27: định dạng là "《Tên sách》→phân cách volume→chương văn bản"）.
func TestRenderTXT_LayeredVolume(t *testing.T) {
	locs := map[int]chapterLocation{
		1: {VolumeIdx: 1, VolumeTitle: "Khởi nguyên", IsFirstOfVolume: true},
		2: {VolumeIdx: 1, VolumeTitle: "Khởi nguyên"},
	}
	got := renderTXT(
		"X", []int{1, 2},
		chapterTitleIndex{1: "A", 2: "B"},
		locs,
		map[int]string{1: "Văn bản một.", 2: "Văn bản hai."},
	)
	if !strings.Contains(got, "Tập 1  Khởi nguyên") {
		t.Errorf("missing volume header: %s", got)
	}
	if strings.Contains(got, "chuỗi") {
		t.Errorf("arc divider should never appear: %s", got)
	}
	// tiêu đề volume chỉ xuất hiện một lần trước chương đầu
	if strings.Count(got, "Tập 1") != 1 {
		t.Errorf("volume header should appear exactly once: %s", got)
	}
}

func TestRenderTXT_ChapterWithoutTitleFallsBackToNumberOnly(t *testing.T) {
	got := renderTXT(
		"", []int{5},
		chapterTitleIndex{}, // không có tiêu đề
		nil,
		map[int]string{5: "Văn bản."},
	)
	if !strings.Contains(got, "Chương 5\n\n") {
		t.Errorf("expect 'Chương 5' fallback header: %s", got)
	}
}
