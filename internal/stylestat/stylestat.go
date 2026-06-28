// Package stylestat thuc hien thong ke phong cach toan cu cho van ban da viet, xuat su thuan tuy.
//
// Dong co: cua so danh gia arc (khoang 10 chuong) tu nhin mu voi viec co dinh loai van phan cung
// toan cu——cau truc tic chuong trung binh hang chuclan lan, cuoi chuong dong cau, truong chuong
// nhac lai, moi chuong nhin moi cho deu "binh thuong", chi co thong ke toan cu moi phoi lo. Thong ke
// thuoc ve code (xac dinh, khong bi mat thong), xem xet thuoc ve LLM (editor cham theo so lieu,
// writer dua vao tu tranh).
package stylestat

import (
	"regexp"
	"sort"
	"strings"
)

// minChapters it hon so chuong nay khong xuat thong ke——mau qua nho, tan so khong co y nghia.
const minChapters = 5

// phraseWindow khai phat dong tu chi nhin toi gan N chuong: writer can tranh la "cau khau hien tai".
const phraseWindow = 20

// Input thong ke dau vao. Chapters theo thu tu chuong tang; Stopwords la ten nhan vat v.v. danh tu rieng,
// khi khai phat dong tu thi bo qua (ten nhan vat xuat hien tu nhien tan cao, khong phai van phong).
type Input struct {
	Chapters  []string
	Titles    []string
	Stopwords []string
}

// Stats ket qua thong ke phong cach toan cu. Tat ca cac truong deu la so lieu su thuc, khong chua bat ky xem xet hay chi dan.
type Stats struct {
	Chapters          int            `json:"chapters"`
	Patterns          []PatternStat  `json:"patterns,omitempty"`
	TopPhrases        []PhraseStat   `json:"top_phrases,omitempty"`
	RepeatedSentences []SentenceStat `json:"repeated_sentences,omitempty"`
	Ending            EndingStat     `json:"ending"`
	OpeningTimeRate   float64        `json:"opening_time_rate"`
	TitleFormats      *TitleStat     `json:"title_formats,omitempty"`
}

// PatternStat so lieu toan cu cua lop mau cau truc co dinh (van phong AI thong thuong tic).
type PatternStat struct {
	Name       string  `json:"name"`
	Total      int     `json:"total"`
	PerChapter float64 `json:"per_chapter"`
}

// PhraseStat cum tu tan cao khai phat trong moi phraseWindow chuong.
type PhraseStat struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// SentenceStat cau dai trung lap giua cac chuong (bang chung truc tiep cua viec nhac lai).
type SentenceStat struct {
	Text     string `json:"text"`
	Chapters int    `json:"chapters"`
	Count    int    `json:"count"`
}

// EndingStat phan bo hinh thai dong cuoi chuong. Cuoi ngan tu hop phap, cau truc dong moi toan cu moi la van de.
type EndingStat struct {
	ShortRatio  float64 `json:"short_ratio"`
	MedianRunes int     `json:"median_runes"`
}

// TitleStat so lieu hon dung tien to "Chuong N" trong tieu de chuong (hon dung = dau vet co che lo ra trong san pham).
type TitleStat struct {
	WithPrefix    int `json:"with_prefix"`
	WithoutPrefix int `json:"without_prefix"`
}

// patternDefs dinh nghia mau cau truc van phong AI thong thuong. Dem la xap xi (chinh quy khong phan tich ngu phap),
// muc dich la so sanh co so doc theo chieu doc cua chinh sach, do chinh xac tuyet doi khong quan trong.
var patternDefs = []struct {
	name string
	re   *regexp.Regexp
}{
	{"Cau hoi chinh 'khong...ma la...'", regexp.MustCompile(`khong phai[^。！？\n]{1,24}?[，、]?(?:ma)?la`)},
	{"Luong tu thoi gian 'Xcho/Xphut'", regexp.MustCompile(`[motainhaibabonnamsaubaytamchinmuoimaydemban][chophut]`)},
	{"Minh du 'nhu mot/nhu la/tuong nhu/giong nhu'", regexp.MustCompile(`nhu mot|nhu la|tuong nhu|giong nhu`)},
	{"Nhip im lang 'im lang/lam mat/ru reo'", regexp.MustCompile(`im lang|lam mat|ru reo`)},
}

var (
	sentenceSplit  = regexp.MustCompile(`[。！？\n]+`)
	openingTimeRe  = regexp.MustCompile(`dem|nah dem|binh minh|bong sang|thuc giac|ang sang|nguyen dem`)
	titlePrefixRe  = regexp.MustCompile(`^#{0,2}\s*Chuong\s*(?:\d+|mot|hai|ba|bon|nam|sau|bay|tam|chin|muoi|nhat|nhi|tu|ngu|luc|that|bat|cuu|thap|bach|thien|van|linh)`)
)

// shortEndingRunes dong cuoi khong vuot qua so tu nay tinh la "cuoi ngan".
const shortEndingRunes = 30

// Compute tinh thong ke phong cach toan cu; chuong khong du thi tra ve nil.
func Compute(in Input) *Stats {
	n := len(in.Chapters)
	if n < minChapters {
		return nil
	}
	all := strings.Join(in.Chapters, "\n")

	s := &Stats{Chapters: n}
	for _, def := range patternDefs {
		total := len(def.re.FindAllStringIndex(all, -1))
		if total == 0 {
			continue
		}
		s.Patterns = append(s.Patterns, PatternStat{
			Name:       def.name,
			Total:      total,
			PerChapter: round1(float64(total) / float64(n)),
		})
	}
	s.TopPhrases = minePhrases(recentWindow(in.Chapters), in.Stopwords)
	s.RepeatedSentences = repeatedSentences(in.Chapters)
	s.Ending = endingShape(in.Chapters)
	s.OpeningTimeRate = openingTimeRate(in.Chapters)
	s.TitleFormats = titleFormats(in.Titles)
	return s
}

func recentWindow(chapters []string) []string {
	if len(chapters) <= phraseWindow {
		return chapters
	}
	return chapters[len(chapters)-phraseWindow:]
}

// minePhrases khai phat cum tu tan cao 3-6 tu trong cua so.
// Loc: chua dau cau/khoang trang, dau cuoi tu don, trung ten rieng; loc trung: cum tu la chuoi con cua cum da chon thi loai.
func minePhrases(chapters []string, stopwords []string) []PhraseStat {
	text := strings.Join(chapters, "\n")
	runes := []rune(text)
	threshold := max(8, len(chapters)/2)

	counts := make(map[string]int)
	for size := 3; size <= 6; size++ {
		for i := 0; i+size <= len(runes); i++ {
			gram := runes[i : i+size]
			if !validGram(gram) {
				continue
			}
			counts[string(gram)]++
		}
	}

	stopGrams := stopwordBigrams(stopwords)
	type cand struct {
		text  string
		count int
	}
	var cands []cand
	for g, c := range counts {
		if c < threshold || hitStopword(g, stopGrams) {
			continue
		}
		cands = append(cands, cand{g, c})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].count != cands[j].count {
			return cands[i].count > cands[j].count
		}
		// Cung tan so lay dai hon (luong thong tin lon hon), roi theo tu dien on dinh thu tu
		if len(cands[i].text) != len(cands[j].text) {
			return len(cands[i].text) > len(cands[j].text)
		}
		return cands[i].text < cands[j].text
	})

	var out []PhraseStat
	for _, c := range cands {
		if len(out) >= 8 {
			break
		}
		dup := false
		for _, picked := range out {
			if strings.Contains(picked.Text, c.text) || strings.Contains(c.text, picked.Text) {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, PhraseStat{Text: c.text, Count: c.count})
		}
	}
	return out
}

// gramEdgeStop n-gram co dau cuoi la nhung tu don/dai tu nay khong phai cum tu van phong, bo qua.
const gramEdgeStop = "cualamonchovoiroilainhayylaicungvavanduoccuadi"

func validGram(gram []rune) bool {
	for _, r := range gram {
		if r < 0x4E00 || r > 0x9FFF { // Chi doan ky tu Han thuan
			return false
		}
	}
	if strings.ContainsRune(gramEdgeStop, gram[0]) || strings.ContainsRune(gramEdgeStop, gram[len(gram)-1]) {
		return false
	}
	return true
}

// stopwordBigrams tach ten rieng thanh doan 2 tu: ten nhan vat thuong duoi dang bo phuc vao van ban
// ("Cuu Uyen lac tay" chua "Cuu Uyen"), khop theo ten day du se bi lo. Tha loc chat chat——thieu
// mot su thuat cum tu khong anh huong, ten nhan vat lan vao danh sach cau khau hien moi la nhieu.
func stopwordBigrams(stopwords []string) []string {
	var grams []string
	for _, w := range stopwords {
		runes := []rune(strings.TrimSpace(w))
		if len(runes) < 2 {
			continue
		}
		for i := 0; i+2 <= len(runes); i++ {
			grams = append(grams, string(runes[i:i+2]))
		}
	}
	return grams
}

func hitStopword(gram string, stopGrams []string) bool {
	for _, g := range stopGrams {
		if strings.Contains(gram, g) {
			return true
		}
	}
	return false
}

// repeatedSentences tim cau dai trung lap giua >=3 chuong, >=12 tu, lay top 5 theo so lan.
func repeatedSentences(chapters []string) []SentenceStat {
	type rec struct {
		count    int
		chapters map[int]struct{}
	}
	seen := make(map[string]*rec)
	for ci, text := range chapters {
		for _, sent := range sentenceSplit.Split(text, -1) {
			// Loai bo ngoac kep boc: cung mot loi thoai co/khong co ngoac kep truoc khong nen tinh thanh hai cau
			sent = strings.Trim(strings.TrimSpace(sent), `"„""''«»''`)
			if len([]rune(sent)) < 12 {
				continue
			}
			r := seen[sent]
			if r == nil {
				r = &rec{chapters: make(map[int]struct{})}
				seen[sent] = r
			}
			r.count++
			r.chapters[ci] = struct{}{}
		}
	}

	var out []SentenceStat
	for sent, r := range seen {
		if len(r.chapters) < 3 {
			continue
		}
		out = append(out, SentenceStat{Text: truncateRunes(sent, 40), Chapters: len(r.chapters), Count: r.count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Text < out[j].Text
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

func endingShape(chapters []string) EndingStat {
	var lengths []int
	short := 0
	for _, text := range chapters {
		line := lastNonEmptyLine(text)
		if line == "" {
			continue
		}
		n := len([]rune(line))
		lengths = append(lengths, n)
		if n <= shortEndingRunes {
			short++
		}
	}
	if len(lengths) == 0 {
		return EndingStat{}
	}
	sort.Ints(lengths)
	return EndingStat{
		ShortRatio:  round2(float64(short) / float64(len(lengths))),
		MedianRunes: lengths[len(lengths)/2],
	}
}

func openingTimeRate(chapters []string) float64 {
	hit := 0
	for _, text := range chapters {
		if openingTimeRe.MatchString(firstParagraph(text)) {
			hit++
		}
	}
	return round2(float64(hit) / float64(len(chapters)))
}

func titleFormats(titles []string) *TitleStat {
	if len(titles) == 0 {
		return nil
	}
	t := &TitleStat{}
	for _, title := range titles {
		if strings.TrimSpace(title) == "" {
			continue
		}
		if titlePrefixRe.MatchString(title) {
			t.WithPrefix++
		} else {
			t.WithoutPrefix++
		}
	}
	// Chi hon dung moi dang bao cao; dinh dang thong nhat khong phai van de theo y nghia su thuc
	if t.WithPrefix == 0 || t.WithoutPrefix == 0 {
		return nil
	}
	return t
}

func lastNonEmptyLine(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if line := strings.TrimSpace(lines[i]); line != "" {
			return line
		}
	}
	return ""
}

// firstParagraph lay dong khong rong dau tien va khong phai tieu de Markdown (dong dau tep chuong thuong la # tieu de).
func firstParagraph(text string) string {
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		return line
	}
	return ""
}

func truncateRunes(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}

func round1(f float64) float64 { return float64(int(f*10+0.5)) / 10 }
func round2(f float64) float64 { return float64(int(f*100+0.5)) / 100 }
