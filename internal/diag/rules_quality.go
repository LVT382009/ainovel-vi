package diag

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// ChronicLowDimension phát hiện một chiều đánh giá liên tục điểm thấp qua nhiều chương.
func ChronicLowDimension(snap *Snapshot) []Finding {
	if len(snap.Reviews) < 2 {
		return nil
	}

	dimSums := make(map[string]float64)
	dimCounts := make(map[string]int)
	for _, r := range snap.Reviews {
		for _, d := range r.Dimensions {
			dimSums[d.Dimension] += float64(d.Score)
			dimCounts[d.Dimension]++
		}
	}

	var findings []Finding
	for name, sum := range dimSums {
		count := dimCounts[name]
		if count < 2 {
			continue
		}
		avg := sum / float64(count)
		if avg >= ThresholdDimScoreLow {
			continue
		}
		findings = append(findings, Finding{
			Rule: "ChronicLowDimension",
			Category: CatQuality,
			Severity: SevWarning,
			Confidence: ConfMedium,
			AutoLevel: AutoNone,
			Target: "prompt.writer",
			Title: fmt.Sprintf("Chiều [%s] liên tục điểm thấp (trung bình %.0f)", name, avg),
			Evidence: fmt.Sprintf("Tổng %d lần đánh giá, điểm trung bình %.1f", count, avg),
			Suggestion: fmt.Sprintf("kiểm tra Writer prompt về hướng dẫn %s có rõ ràng không, hoặc Editor prompt tiêu chuẩn chấm điểm %s có hợp lý không.", name, name),
		})
	}
	return findings
}

// ContractMissPattern phát hiện tỷ lệ hoàn thành hợp đồng quá thấp.
func ContractMissPattern(snap *Snapshot) []Finding {
	if len(snap.Reviews) == 0 {
		return nil
	}

	var total, missed int
	var missedChapters []string
	for ch, r := range snap.Reviews {
		total++
		if r.ContractStatus == "partial" || r.ContractStatus == "missed" {
			missed++
			missedChapters = append(missedChapters, fmt.Sprintf("ch%d", ch))
		}
	}
	if total == 0 {
		return nil
	}
	rate := float64(missed) / float64(total)
	if rate <= ThresholdContractMissRate {
		return nil
	}
	return []Finding{{
		Rule: "ContractMissPattern",
		Category: CatQuality,
		Severity: SevWarning,
		Confidence: ConfMedium,
		AutoLevel: AutoNone,
		Target: "prompt.writer",
		Title: fmt.Sprintf("Tỷ lệ hoàn thành hợp đồng thấp (%.0f%% chưa đạt)", rate*100),
		Evidence: fmt.Sprintf("Chưa đạt: [%s], tổng %d/%d", strings.Join(missedChapters, ", "), missed, total),
		Suggestion: "Writer có thể chưa đọc contract, hoặc contract required_beats quá mức. kiểm tra plan_chapter và writer.md phối hợp.",
	}}
}

// HookWeakChain phát hiện điểm hook chương liên tục yếu.
func HookWeakChain(snap *Snapshot) []Finding {
	if len(snap.Reviews) < ThresholdHookWeakChain {
		return nil
	}

	chapters := sortedChapterReviews(snap)
	var weakChain []int
	for _, ch := range chapters {
		review := snap.Reviews[ch]
		if review == nil || review.Scope != "chapter" {
			continue
		}
		hook := review.Dimension("hook")
		if hook == nil || hook.Score >= ThresholdHookWeakScore {
			if len(weakChain) >= ThresholdHookWeakChain {
				break
			}
			weakChain = weakChain[:0]
			continue
		}
		weakChain = append(weakChain, ch)
	}
	if len(weakChain) < ThresholdHookWeakChain {
		return nil
	}

	var parts []string
	for _, ch := range weakChain {
		if hook := snap.Reviews[ch].Dimension("hook"); hook != nil {
			parts = append(parts, fmt.Sprintf("ch%d(%d)", ch, hook.Score))
		}
	}
	return []Finding{{
		Rule: "HookWeakChain",
		Category: CatQuality,
		Severity: SevWarning,
		Confidence: ConfMedium,
		AutoLevel: AutoNone,
		Target: "prompt.writer",
		Title: fmt.Sprintf("Hook cuối chương liên tục yếu (liên tiếp %d chương)", len(weakChain)),
		Evidence: strings.Join(parts, ", "),
		Suggestion: "kiểm tra writer.md trong hook_goal thực thi có rõ ràng không,必要时 trong plan_chapter xác định rõ mong muốn truy đọc của chương, và hiệu chuẩn Editor tiêu chuẩn chứng cứ cho hook.",
	}}
}

// PayoffMissPattern phát hiện chương có payoff_points nhưng dài hạn chưa thực hiện.
func PayoffMissPattern(snap *Snapshot) []Finding {
	var total, missed int
	var details []string
	for ch, plan := range snap.Plans {
		if plan == nil || len(plan.Contract.PayoffPoints) == 0 {
			continue
		}
		review := snap.Reviews[ch]
		if review == nil {
			continue
		}
		total++
		if review.ContractStatus == "partial" || review.ContractStatus == "missed" {
			missed++
			details = append(details, fmt.Sprintf("ch%d(%d项 payoff)", ch, len(plan.Contract.PayoffPoints)))
		}
	}
	if total < 2 {
		return nil
	}
	rate := float64(missed) / float64(total)
	if rate <= ThresholdPayoffMissRate {
		return nil
	}
	sort.Strings(details)
	return []Finding{{
		Rule: "PayoffMissPattern",
		Category: CatQuality,
		Severity: SevWarning,
		Confidence: ConfMedium,
		AutoLevel: AutoNone,
		Target: "prompt.writer",
		Title: fmt.Sprintf("爽点/情nút兑现率偏低 (%.0f%% chưa达成)", rate*100),
		Evidence: fmt.Sprintf("chưa兑现chương: [%s]，共 %d/%d", strings.Join(details, ", "), missed, total),
		Suggestion: "kiểm tra plan_chapter payoff_points 是否过多或过空，确保 Writer 在nội dung chính里minh bạch兑现，而không是只做tiền đề.",
	}}
}

// ExcessiveRewrites phát hiệnviết lại率过高.
func ExcessiveRewrites(snap *Snapshot) []Finding {
	if len(snap.Reviews) < 2 {
		return nil
	}

	var total, rewrites int
	for _, r := range snap.Reviews {
		total++
		if r.Verdict == "rewrite" {
			rewrites++
		}
	}
	if total == 0 {
		return nil
	}
	rate := float64(rewrites) / float64(total)
	if rate <= ThresholdRewriteRate {
		return nil
	}
	return []Finding{{
		Rule: "ExcessiveRewrites",
		Category: CatQuality,
		Severity: SevWarning,
		Confidence: ConfMedium,
		AutoLevel: AutoNone,
		Target: "prompt.editor",
		Title: fmt.Sprintf("viết lại率过高 (%d/%d = %.0f%%)", rewrites, total, rate*100),
		Evidence: fmt.Sprintf("共 %d 次评审，%d 次 rewrite", total, rewrites),
		Suggestion: "Writer liên tụcsản phẩm低于 Editor ngưỡng内容.kiểm tra Writer prompt chất lượngchuẩn mực是否với Editor 评审chuẩn mựccăn.",
	}}
}

// WordCountAnomaly phát hiệnchương字数bất thường.
func WordCountAnomaly(snap *Snapshot) []Finding {
	if snap.Progress == nil || len(snap.Progress.ChapterWordCounts) < 3 {
		return nil
	}
	wc := snap.Progress.ChapterWordCounts

	var sum float64
	for _, w := range wc {
		sum += float64(w)
	}
	avg := sum / float64(len(wc))
	if avg == 0 {
		return nil
	}

	var anomalies []string
	for ch, w := range wc {
		ratio := float64(w) / avg
		if ratio < ThresholdWordShortRatio {
			anomalies = append(anomalies, fmt.Sprintf("ch%d(%d字,%.0f%%)", ch, w, ratio*100))
		} else if ratio > ThresholdWordLongRatio {
			anomalies = append(anomalies, fmt.Sprintf("ch%d(%d字,%.0f%%)", ch, w, ratio*100))
		}
	}
	if len(anomalies) == 0 {
		return nil
	}
	return []Finding{{
		Rule: "WordCountAnomaly",
		Category: CatQuality,
		Severity: SevInfo,
		Confidence: ConfLow,
		AutoLevel: AutoNone,
		Target: "context.window",
		Title: fmt.Sprintf("chương字数bất thường (均值 %d 字)", int(math.Round(avg))),
		Evidence: strings.Join(anomalies, "; "),
		Suggestion: "极短chương可能是xuất截断(token hạn chế)，极长chương可能tiêu thụ过多ngữ cảnh窗口.kiểm tramodel max_tokens cấu hình.",
	}}
}

func sortedChapterReviews(snap *Snapshot) []int {
	chapters := make([]int, 0, len(snap.Reviews))
	for ch := range snap.Reviews {
		chapters = append(chapters, ch)
	}
	sort.Ints(chapters)
	return chapters
}
