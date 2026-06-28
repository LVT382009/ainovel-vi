package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/voocel/agentcore/schema"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// PlanChapterTool lưu ý tưởng chuong, Agent tự quyết định mức độ chi tiết khi quy hoạch.
type PlanChapterTool struct {
	store *store.Store
}

func NewPlanChapterTool(store *store.Store) *PlanChapterTool {
	return &PlanChapterTool{store: store}
}

func (t *PlanChapterTool) Name() string { return "plan_chapter" }
func (t *PlanChapterTool) Description() string {
	return "Lưu ý tưởng viết chuong. Agent tự quyết định mức độ chi tiết khi quy hoạch, khong ép phân chia cảnh"
}
func (t *PlanChapterTool) Label() string { return "quy hoach chuong" }

// Cong cu viet, cam bo sung.
func (t *PlanChapterTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *PlanChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *PlanChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("so chuong")).Required(),
		schema.Property("title", schema.String("tieu de chuong")).Required(),
		schema.Property("goal", schema.String("muc tieu chuong nay")).Required(),
		schema.Property("conflict", schema.String("xung dot cot loi")).Required(),
		schema.Property("hook", schema.String("moc cuoi chuong")).Required(),
		schema.Property("emotion_arc", schema.String("cong xuc cam")),
		schema.Property("notes", schema.String("ghi chu tu do (bat ky dieu gi ban can nho khi viet)")),
		schema.Property("required_beats", schema.Array("muc day chuyen can hoan tat trong chuong nay", schema.String(""))),
		schema.Property("forbidden_moves", schema.Array("nhung day chuyen khong duoc xay ra trong chuong nay", schema.String(""))),
		schema.Property("continuity_checks", schema.Array("diem lien tuc can dac biet kiem tra trong chuong nay", schema.String(""))),
		schema.Property("evaluation_focus", schema.Array("Editor muc kiem tra trong tam", schema.String(""))),
		schema.Property("emotion_target", schema.String("tuy chon: cam xuc ban muon doc chu yeo cam nhan trong chuong nay")),
		schema.Property("payoff_points", schema.Array("tuy chon: diem cot truyen hoac diem thanh toan ma chuong-chu-yeu muon dap ung", schema.String(""))),
		schema.Property("hook_goal", schema.String("tuy chon: mong muon doc hoac tiem an muc tieu o cuoi chuong")),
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
			"chapter":   plan.Chapter,
			"skipped":   true,
			"completed": true,
			"reason":    fmt.Sprintf("Chuong %d da nop hoan thanh, khong the quy hoach lai", plan.Chapter),
		})
	}
	if err := t.store.Progress.ValidateChapterWork(plan.Chapter); err != nil {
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
		"planned":   true,
		"chapter":   plan.Chapter,
		"next_step": "Lap tuc goi draft_chapter(chapter=so chuong nay, content=chuoi van ban day du) de viet noi dung, khong quy hoach lai cung chuong",
	})
}

func decodeChapterPlanArgs(args json.RawMessage) (domain.ChapterPlan, error) {
	var a struct {
		Chapter          int      `json:"chapter"`
		Title            string   `json:"title"`
		Goal             string   `json:"goal"`
		Conflict         string   `json:"conflict"`
		Hook             string   `json:"hook"`
		EmotionArc       string   `json:"emotion_arc"`
		Notes            string   `json:"notes"`
		RequiredBeats    []string `json:"required_beats"`
		ForbiddenMoves   []string `json:"forbidden_moves"`
		ContinuityChecks []string `json:"continuity_checks"`
		EvaluationFocus  []string `json:"evaluation_focus"`
		EmotionTarget    string   `json:"emotion_target"`
		PayoffPoints     []string `json:"payoff_points"`
		HookGoal         string   `json:"hook_goal"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return domain.ChapterPlan{}, err
	}

	return domain.ChapterPlan{
		Chapter:    a.Chapter,
		Title:      a.Title,
		Goal:       a.Goal,
		Conflict:   a.Conflict,
		Hook:       a.Hook,
		EmotionArc: a.EmotionArc,
		Notes:      a.Notes,
		Contract: domain.ChapterContract{
			RequiredBeats:    a.RequiredBeats,
			ForbiddenMoves:   a.ForbiddenMoves,
			ContinuityChecks: a.ContinuityChecks,
			EvaluationFocus:  a.EvaluationFocus,
			EmotionTarget:    a.EmotionTarget,
			PayoffPoints:     a.PayoffPoints,
			HookGoal:         a.HookGoal,
		},
	}, nil
}
