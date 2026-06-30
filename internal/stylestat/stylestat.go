// Package stylestat 对đã写nội dung chính做全书级风格đếm，sản phẩm纯事实.
//
// 动机:chuỗi内评审窗口(~10 章)对全书级mô hình固化天然失明 — — 句式 tic 章均几十次,
// 章末形态同构,跨章复读，单章看每处都"正常"，只有全书đếm能暴露.đếm归代码
//(确定性,零幻觉)，裁定归 LLM(editor 按数字判维度分，writer 据此自避免).
package stylestat

import (
	"regexp"
	"sort"
	"strings"
)

// minChapters 少于此章数không出đếm — — 样本太小，tần số没有ý nghĩa.
const minChapters = 5

// phraseWindow động短语挖掘只看最近 N 章:writer cần避免是"现在口头禅".
const phraseWindow = 20

// Input đếmnhập.Chapters 按章号升序;Stopwords 为nhân vật名等专有名词，
// động短语挖掘时bỏ qua(xuất hiện人名天然高频，không是文风问题).
type Input struct {
	Chapters []string
	Titles []string
	Stopwords []string
}

// Stats 全书风格đếmkết quả.所有trường都是事实số，không含任何裁定或指令.
type Stats struct {
	Chapters int `json:"chapters"`
	Patterns []PatternStat `json:"patterns,omitempty"`
	TopPhrases []PhraseStat `json:"top_phrases,omitempty"`
	RepeatedSentences []SentenceStat `json:"repeated_sentences,omitempty"`
	Ending EndingStat `json:"ending"`
	OpeningTimeRate float64 `json:"opening_time_rate"`
	TitleFormats *TitleStat `json:"title_formats,omitempty"`
}

// PatternStat 固定句式mô hình类全书số(thông dụng AI 文风 tic).
type PatternStat struct {
	Name string `json:"name"`
	Total int `json:"total"`
	PerChapter float64 `json:"per_chapter"`
}

// PhraseStat 最近 phraseWindow 章内挖掘出高频短语.
type PhraseStat struct {
	Text string `json:"text"`
	Count int `json:"count"`
}

// SentenceStat 跨章逐字lặp lại长句(复读交代trực tiếp证据).
type SentenceStat struct {
	Text string `json:"text"`
	Chapters int `json:"chapters"`
	Count int `json:"count"`
}

// EndingStat 章末行形态phân bố.短结尾本身hợp pháp，全书同构才是问题.
type EndingStat struct {
	ShortRatio float64 `json:"short_ratio"`
	MedianRunes int `json:"median_runes"`
}

// TitleStat chương标题「第N章」trước缀hỗn dụngsố(hỗn dụng=机制痕迹暴露在产物里).
type TitleStat struct {
	WithPrefix int `json:"with_prefix"`
	WithoutPrefix int `json:"without_prefix"`
}

// patternDefs thông dụng AI 文风句式mô hình.số是近似(正则không做语法phân tích)，
// 用途是本书自身纵向基线so sánh，绝对精度khôngquan trọng.
var patternDefs = []struct {
	name string
	re *regexp.Regexp
}{
	{"矫正句『không是…(而)是…』", regexp.MustCompile(`不是[^.!?\n]{1,24}?[，,]?(?:而)?是`)},
	{"计时量词『X息/X瞬』", regexp.MustCompile(`[一两二三四五六七八九十几数半][息瞬]`)},
	{"明喻『像一/仿佛/如同/宛如』", regexp.MustCompile(`像一|仿佛|如同|宛如`)},
	{"沉默节拍『沉默了/没有说话/没有回头』", regexp.MustCompile(`沉默了|没有说话|没有回头`)},
}

var (
	sentenceSplit = regexp.MustCompile(`[.!?\n]+`)
	openingTimeRe = regexp.MustCompile(`夜|清晨|黎明|天亮|醒来|晨光|一整夜`)
	titlePrefixRe = regexp.MustCompile(`^#{0,2}\s*第[零〇一二三四五六七八九十百千万\d]+章`)
)

// shortEndingRunes 末行không超过此字数计为"短结尾".
const shortEndingRunes = 30

// Compute 计算全书风格đếm;章数không足时trả về nil.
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
			Name: def.name,
			Total: total,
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

// minePhrases 在窗口内挖掘 3-6 字高频短语.
// lọc:含标点/空白,首尾虚词,命trong专有名词;loại trùng lặp:vớiđã选短语互为子串丢弃.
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
		text string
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
		// 同频取更长(信息量更大)，再按字典序ổn địnhsắp xếp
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

// gramEdgeStop 首尾为这些虚词/代词 n-gram không是文风短语，bỏ qua.
const gramEdgeStop = "了着是在和với就也都还又把được他她它我你这那"

func validGram(gram []rune) bool {
	for _, r := range gram {
		if r < 0x4E00 || r > 0x9FFF { // 仅纯汉字片đoạn
			return false
		}
	}
	if strings.ContainsRune(gramEdgeStop, gram[0]) || strings.ContainsRune(gramEdgeStop, gram[len(gram)-1]) {
		return false
	}
	return true
}

// stopwordBigrams 把专有名词拆成 2 字片đoạn:人名常以phần形式入文
//("九渊负手"含"九渊")，按整名khớp会漏网.宁可lọc偏严 — — 短语事实少一条
// không có碍，人名混进口头禅清单才是噪声.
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

// repeatedSentences 找跨 ≥3 章逐字lặp lại ≥12 字句子，按次数取 top 5.
func repeatedSentences(chapters []string) []SentenceStat {
	type rec struct {
		count int
		chapters map[int]struct{}
	}
	seen := make(map[string]*rec)
	for ci, text := range chapters {
		for _, sent := range sentenceSplit.Split(text, -1) {
			// 剥掉包裹引号再归并:同一句lời thoại带/không带trước引号không应算成两条
			sent = strings.Trim(strings.TrimSpace(sent), `"“”‘’「」『』`)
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
		ShortRatio: round2(float64(short) / float64(len(lengths))),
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
	// 只有hỗn dụng才值得上报;thống nhấtđịnh dạngkhông是事实ý nghĩa上问题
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

// firstParagraph 取第一个非空且非 Markdown 标题行(章tệp首行常是 # 标题).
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
