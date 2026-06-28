package stylestat

import (
	"strings"
	"testing"
)

func chapterWith(body string) string {
	return "# Tieu de\n" + body
}

func TestComputeBelowMinChapters(t *testing.T) {
	in := Input{Chapters: []string{"a", "b", "c", "d"}}
	if Compute(in) != nil {
		t.Fatal("duoi minChapters nen tra ve nil")
	}
}

func TestComputePatterns(t *testing.T) {
	body := "Anh ay khong phai gian du, ma la so hai. Im lang may luc. Nhu mot ngon den.\nVan ban chinh.\n"
	chapters := make([]string, 6)
	for i := range chapters {
		chapters[i] = chapterWith(body)
	}
	s := Compute(Input{Chapters: chapters})
	if s == nil {
		t.Fatal("expected stats")
	}
	want := map[string]int{
		"Cau hoi chinh 'khong...ma la...'": 6,
		"Luong tu thoi gian 'Xcho/Xphut'":  6,
		"Minh du 'nhu mot/nhu la/tuong nhu/giong nhu'": 6,
		"Nhip im lang 'im lang/lam mat/ru reo'": 6,
	}
	for _, p := range s.Patterns {
		if w, ok := want[p.Name]; ok && p.Total != w {
			t.Errorf("%s total: got %d want %d", p.Name, p.Total, w)
		}
		if p.PerChapter != 1.0 {
			t.Errorf("%s per_chapter: got %v want 1.0", p.Name, p.PerChapter)
		}
	}
	if len(s.Patterns) != 4 {
		t.Errorf("want 4 pattern classes, got %d: %+v", len(s.Patterns), s.Patterns)
	}
}

func TestComputeTopPhrasesWithStopwords(t *testing.T) {
	// "dinh nui Thanh Van" xuat hien tan cao; "Luc Cuu Uyen" la ten nhan vat nen bi loc
	line := "Moi nguoi nhin ve dinh nui Thanh Van, Luc Cuu Uyen quay lung dung.\n"
	chapters := make([]string, 10)
	for i := range chapters {
		chapters[i] = chapterWith(strings.Repeat(line, 3))
	}
	s := Compute(Input{Chapters: chapters, Stopwords: []string{"Luc Cuu Uyen"}})
	if s == nil {
		t.Fatal("expected stats")
	}
	var hasMountain, hasName bool
	for _, p := range s.TopPhrases {
		if strings.Contains(p.Text, "dinh nui") || strings.Contains(p.Text, "Thanh Van") {
			hasMountain = true
		}
		if strings.Contains(p.Text, "Cuu Uyen") || strings.Contains(p.Text, "Luc Cuu") {
			hasName = true
		}
	}
	if !hasMountain {
		t.Errorf("expected dinh nui Thanh Van phrase mined, got %+v", s.TopPhrases)
	}
	if hasName {
		t.Errorf("ten nhan vat nen bi loc, got %+v", s.TopPhrases)
	}
}

func TestComputeRepeatedSentences(t *testing.T) {
	motto := "Doi nay chua the di xa, mong thay thay nham xom nui bien phuong xa."
	chapters := make([]string, 6)
	for i := range chapters {
		body := "Van ban binh thuong, khong co gi lap lai.\n"
		if i%2 == 0 {
			body += motto + "\n"
		}
		chapters[i] = chapterWith(body)
	}
	s := Compute(Input{Chapters: chapters})
	if s == nil {
		t.Fatal("expected stats")
	}
	if len(s.RepeatedSentences) == 0 {
		t.Fatalf("expected repeated sentence, got none")
	}
	got := s.RepeatedSentences[0]
	if got.Chapters != 3 || got.Count != 3 {
		t.Errorf("repeated sentence: %+v", got)
	}
	if !strings.HasPrefix(got.Text, "Doi nay chua the di xa") {
		t.Errorf("text: %q", got.Text)
	}
}

func TestComputeEndingAndOpening(t *testing.T) {
	short := chapterWith("Ca dem khong ngu duoc.\nVan ban chinh rat dai rat dai.\nAnh ay di mat.")
	long := chapterWith("Chuyen ngay hom ay.\nVan ban chinh.\nDay la mot cau ket thuuc rat rat rat dai, vuot xa nguong 30 ky tu de kiem tra trung vi.")
	chapters := []string{short, short, short, long, long}
	s := Compute(Input{Chapters: chapters})
	if s == nil {
		t.Fatal("expected stats")
	}
	if s.Ending.ShortRatio != 0.6 {
		t.Errorf("short_ratio: got %v want 0.6", s.Ending.ShortRatio)
	}
	if s.OpeningTimeRate != 0.6 {
		t.Errorf("opening_time_rate: got %v want 0.6", s.OpeningTimeRate)
	}
}

func TestComputeTitleFormats(t *testing.T) {
	chapters := make([]string, 5)
	for i := range chapters {
		chapters[i] = chapterWith("Van ban chinh.")
	}
	// Hon dung tien to -> bao cao
	s := Compute(Input{Chapters: chapters, Titles: []string{"Chuong 1 Gio thoi", "Song day", "Chuong 3 Seth lung"}})
	if s.TitleFormats == nil || s.TitleFormats.WithPrefix != 2 || s.TitleFormats.WithoutPrefix != 1 {
		t.Errorf("title formats: %+v", s.TitleFormats)
	}
	// Thong nhat -> khong bao cao
	s = Compute(Input{Chapters: chapters, Titles: []string{"Gio thoi", "Song day"}})
	if s.TitleFormats != nil {
		t.Errorf("uniform titles should not report: %+v", s.TitleFormats)
	}
}
