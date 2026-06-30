package diag

import (
	"fmt"
	"sort"

	"github.com/voocel/ainovel-cli/internal/store"
)

// ── 诊断ngưỡng ─────────────────────────────────────────────

const (
	ThresholdDimScoreLow = 70 // ChronicLowDimension: 维度均分低于此值cảnh báo
	ThresholdContractMissRate = 0.3 // ContractMissPattern: hợp đồngchưa达成率giới hạn trên
	ThresholdRewriteRate = 0.5 // ExcessiveRewrites: viết lại率giới hạn trên
	ThresholdWordShortRatio = 0.4 // WordCountAnomaly: 字数低于均值此tỷ lệ视为bất thường
	ThresholdWordLongRatio = 2.5 // WordCountAnomaly: 字数高于均值此tỷ lệ视为bất thường
	ThresholdHookWeakScore = 75 // HookWeakChain: hook 低于此分视为偏弱
	ThresholdHookWeakChain = 3 // HookWeakChain: liên tục偏弱章数ngưỡng
	ThresholdPayoffMissRate = 0.4 // PayoffMissPattern: payoff chưa兑现率giới hạn trên
	ThresholdCompassDrift = 15 // CompassDrift: hướng dẫn针chưacập nhật章数giới hạn trên
	ThresholdTimelineGapRate = 0.3 // TimelineGaps: mất率容忍giới hạn trên
	ThresholdForeshadowMin = 8 // StaleForeshadow: tiềm ẩn停滞最小章数
)

// allRules 按 flow → quality → planning → context sắp xếp.
var allRules = []RuleFunc{
	// Flow
	InvalidPendingRewrites,
	RewritePendingPressure,
	OrphanedSteer,
	PhaseFlowMismatch,
	ChapterGaps,
	// Quality
	ChronicLowDimension,
	ContractMissPattern,
	HookWeakChain,
	PayoffMissPattern,
	ExcessiveRewrites,
	WordCountAnomaly,
	// Planning
	StaleForeshadow,
	CompassDrift,
	OutlineExhausted,
	MissingSummaries,
	// Context
	GhostCharacter,
	TimelineGaps,
	RelationshipStagnation,
}

// Analyze 是诊断系统唯一入口.
func Analyze(s *store.Store) Report {
	snap := Load(s)

	var findings []Finding
	for _, e := range snap.LoadErrors {
		findings = append(findings, Finding{
			Rule: "LoadError",
			Category: CatFlow,
			Severity: SevWarning,
			Confidence: ConfHigh,
			AutoLevel: AutoNone,
			Target: "runtime.flow",
			Title: fmt.Sprintf("工件tảithất bại: %s", e),
			Suggestion: "tệp可能损坏或quyềnkhông足，相关诊断quy tắckết quả可能khôngđầy đủ.",
		})
	}
	for _, rule := range allRules {
		findings = append(findings, rule(&snap)...)
	}
	sortFindings(findings)

	return Report{
		Stats: buildStats(&snap),
		Findings: findings,
		Actions: PlanActions(findings),
	}
}

func buildStats(snap *Snapshot) Stats {
	st := Stats{}
	if snap.Progress == nil {
		return st
	}
	p := snap.Progress
	st.CompletedChapters = len(p.CompletedChapters)
	st.TotalChapters = p.TotalChapters
	st.TotalWords = p.TotalWordCount
	st.Phase = string(p.Phase)
	st.Flow = string(p.Flow)

	if st.CompletedChapters > 0 {
		st.AvgWordsPerCh = st.TotalWords / st.CompletedChapters
	}

	if snap.RunMeta != nil {
		st.PlanningTier = string(snap.RunMeta.PlanningTier)
	}

	// 评审đếm
	st.ReviewCount = len(snap.Reviews)
	var totalScore float64
	var dimCount int
	for _, r := range snap.Reviews {
		if r.Verdict == "rewrite" {
			st.RewriteCount++
		}
		for _, d := range r.Dimensions {
			totalScore += float64(d.Score)
			dimCount++
		}
	}
	if dimCount > 0 {
		st.AvgReviewScore = totalScore / float64(dimCount)
	}

	// tiềm ẩnđếm
	latest := snap.LatestCompleted()
	for _, f := range snap.Foreshadow {
		if f.Status == "planted" || f.Status == "advanced" {
			st.ForeshadowOpen++
			if f.Status == "planted" && latest-f.PlantedAt > staleForeshadowThreshold(st.CompletedChapters) {
				st.ForeshadowStale++
			}
		}
	}
	return st
}

// sortFindings 按严重程度sắp xếp:critical > warning > info.
func sortFindings(findings []Finding) {
	order := map[Severity]int{SevCritical: 0, SevWarning: 1, SevInfo: 2}
	sort.SliceStable(findings, func(i, j int) bool {
		return order[findings[i].Severity] < order[findings[j].Severity]
	})
}

// staleForeshadowThreshold 根据总chương数计算tiềm ẩn停滞ngưỡng.
func staleForeshadowThreshold(completedChapters int) int {
	t := completedChapters / 3
	if t < ThresholdForeshadowMin {
		return ThresholdForeshadowMin
	}
	return t
}
