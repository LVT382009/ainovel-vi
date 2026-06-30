package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/store"
)

// PlanChapterTool lưu kế hoạch chương, Agent tự chủ quyết định mức độ quy hoạch.
type PlanChapterTool struct {
	store *store.Store
}

func NewPlanChapterTool(store *store.Store) *PlanChapterTool {
	return &PlanChapterTool{store: store}
}

func (t *PlanChapterTool) Name() string { return "plan_chapter" }
func (t *PlanChapterTool) Description() string {
	return "lưu kế hoạch viết chương. Agent tự chủ quyết định mức độ quy hoạch, không ép buộc chia cảnh"
}
func (t *PlanChapterTool) Label() string { return "quy hoạch chương" }

// Công cụ ghi, cấm đồng thời.
func (t *PlanChapterTool) ReadOnly(_ json.RawMessage) bool { return false }
func (t *PlanChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *PlanChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("số chương")).Required(),
		schema.Property("title", schema.String("tiêu đề chương")).Required(),
		schema.Property("goal", schema.String("mục tiêu chương này")).Required(),
		schema.Property("conflict", schema.String("xung đột cốt lõi")).Required(),
		schema.Property("hook", schema.String("móc câu cuối chương")).Required(),
		schema.Property("emotion_arc", schema.String("đường cảm xúc")),
		schema.Property("notes", schema.String("ghi chú tự do (bất kỳ điều gì bạn cần ghi nhớ khi viết)")),
		schema.Property("required_beats", schema.Array("mục đẩy trình mà chương này phải hoàn thành", schema.String(""))),
		schema.Property("forbidden_moves", schema.Array("mục đẩy trình mà chương này rõ ràng không được xảy ra", schema.String(""))),
		schema.Property("continuity_checks", schema.Array("điểm kiểm tra tính liên tục cần chú ý trong chương này", schema.String(""))),
		schema.Property("evaluation_focus", schema.Array("mục trọng tâm kiểm tra của Editor", schema.String(""))),
		schema.Property("emotion_target", schema.String("tùy chọn: cảm xúc chính mà bạn muốn độc giả cảm nhận trong chương này")),
		schema.Property("payoff_points", schema.Array("tùy chọn: điểm tình tiết hoặc điểm trả thưởng mà chương trọng yếu cần hồi ứng", schema.String(""))),
		schema.Property("hook_goal", schema.String("tùy chọn: mục tiêu móc câu hoặc mục tiêu suspender cuối chương để thúc đẩy đọc tiếp")),
	)
}

func (t *PlanChapterTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	plan, err := decodeChapterPlanArgs(args)
	if err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if plan.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if t.store.Progress.IsChapterCompleted(plan.Chapter) {
		return json.Marshal(map[string]any{
			"chapter": plan.Chapter,
			"skipped": true,
			"completed": true,
			"reason": fmt.Sprintf("chương %d đã hoàn thành, không thể quy hoạch lại", plan.Chapter),
		})
	}
	if err := t.store.Progress.ValidateChapterWork(plan.Chapter); err != nil {
		return nil, err
	}
	if err := EnsureChapterExpanded(t.store, plan.Chapter); err != nil {
		return nil, err
	}

	if err := t.store.Drafts.SaveChapterPlan(plan); err != nil {
		return nil, fmt.Errorf("save chapter plan: %w", err)
	}
	if err := t.store.Progress.StartChapter(plan.Chapter); err != nil {
		return nil, fmt.Errorf("mark chapter in progress: %w", err)
	}

	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(plan.Chapter), "plan",
		fmt.Sprintf("drafts/%02d.plan.json", plan.Chapter),
	); err != nil {
		return nil, fmt.Errorf("checkpoint chapter plan: %w", err)
	}

	return json.Marshal(map[string]any{
		"planned": true,
		"chapter": plan.Chapter,
		"next_step": "立即调用 draft_chapter(chapter=本chương号, content=đầy đủnội dung chínhchuỗi ký tự) ghinội dung chính，không要lặp lại规划同一章",
	})
}

func decodeChapterPlanArgs(args json.RawMessage) (domain.ChapterPlan, error) {
	var a struct {
		Chapter int `json:"chapter"`
		Title string `json:"title"`
		Goal string `json:"goal"`
		Conflict string `json:"conflict"`
		Hook string `json:"hook"`
		EmotionArc string `json:"emotion_arc"`
		Notes string `json:"notes"`
		RequiredBeats []string `json:"required_beats"`
		ForbiddenMoves []string `json:"forbidden_moves"`
		ContinuityChecks []string `json:"continuity_checks"`
		EvaluationFocus []string `json:"evaluation_focus"`
		EmotionTarget string `json:"emotion_target"`
		PayoffPoints []string `json:"payoff_points"`
		HookGoal string `json:"hook_goal"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return domain.ChapterPlan{}, err
	}

	return domain.ChapterPlan{
		Chapter: a.Chapter,
		Title: a.Title,
		Goal: a.Goal,
		Conflict: a.Conflict,
		Hook: a.Hook,
		EmotionArc: a.EmotionArc,
		Notes: a.Notes,
		Contract: domain.ChapterContract{
			RequiredBeats: a.RequiredBeats,
			ForbiddenMoves: a.ForbiddenMoves,
			ContinuityChecks: a.ContinuityChecks,
			EvaluationFocus: a.EvaluationFocus,
			EmotionTarget: a.EmotionTarget,
			PayoffPoints: a.PayoffPoints,
			HookGoal: a.HookGoal,
		},
	}, nil
}
