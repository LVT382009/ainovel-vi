package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

func TestSaveReviewPersistsContractAssessment(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(3, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 3,
		"scope":   "chapter",
		"dimensions": []map[string]any{{"dimension": "consistency", "score": 85, "verdict": "pass", "comment": "ve co ban nhat quan"}, {"dimension": "character", "score": 82, "verdict": "pass", "comment": "nhan vat on dinh"}, {"dimension": "pacing", "score": 78, "verdict": "warning", "comment": "hoi cham"}, {"dimension": "continuity", "score": 84, "verdict": "pass", "comment": "lien tuc"}, {"dimension": "foreshadow", "score": 80, "verdict": "pass", "comment": "binh thuong"}, {"dimension": "hook", "score": 76, "verdict": "warning", "comment": "moc cau binh thuong"}, {"dimension": "aesthetic", "score": 81, "verdict": "pass", "comment": "ngon ngu ve co ban on"}},
		"issues":          []map[string]any{},
		"contract_status": "partial",
		"contract_misses": []string{"chua ro nga tiem an loi moi thi nghiem noi mon"},
		"verdict":         "accept",
		"summary":         "ok",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	review, err := s.World.LoadReview(3)
	if err != nil {
		t.Fatalf("LoadReview: %v", err)
	}
	if review == nil {
		t.Fatal("expected review saved, got nil")
	}
	if review.ContractStatus != "partial" {
		t.Fatalf("unexpected contract status: %q", review.ContractStatus)
	}
	if len(review.ContractMisses) != 1 || review.ContractMisses[0] != "chua ro nga tiem an loi moi thi nghiem noi mon" {
		t.Fatalf("unexpected contract misses: %+v", review.ContractMisses)
	}
	if review.Dimension("aesthetic") == nil {
		t.Fatalf("expected aesthetic dimension persisted, got %+v", review.Dimensions)
	}
}

func TestSaveReviewRejectsMissingDimensions(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(3, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter":    3,
		"scope":      "chapter",
		"dimensions": []map[string]any{{"dimension": "consistency", "score": 85, "verdict": "pass", "comment": "ve co ban nhat quan"}},
		"issues":     []map[string]any{},
		"verdict":    "accept",
		"summary":    "ok",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "dimensions must contain exactly") {
		t.Fatalf("expected dimensions validation error, got %v", err)
	}
}

func TestSaveReviewRejectsDimensionWithoutComment(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(3, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 3,
		"scope":   "chapter",
		"dimensions": []map[string]any{
			{"dimension": "consistency", "score": 85, "comment": "ve co ban nhat quan"},
			{"dimension": "character", "score": 82, "comment": "nhan vat on dinh"},
			{"dimension": "pacing", "score": 78},
			{"dimension": "continuity", "score": 84, "comment": "lien tuc"},
			{"dimension": "foreshadow", "score": 80, "comment": "binh thuong"},
			{"dimension": "hook", "score": 76, "comment": "moc cau binh thuong"},
			{"dimension": "aesthetic", "score": 81, "comment": "ngon ngu ve co ban on"},
		},
		"issues":  []map[string]any{},
		"verdict": "accept",
		"summary": "ok",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "dimension comment is required: pacing") {
		t.Fatalf("expected dimension comment validation error, got %v", err)
	}
}

func TestSaveReviewRejectsUnfinishedAffectedChapter(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 80); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	for ch := 1; ch <= 58; ch++ {
		if err := s.Progress.MarkChapterComplete(ch, 3000, "", ""); err != nil {
			t.Fatalf("MarkChapterComplete(%d): %v", ch, err)
		}
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 58,
		"scope":   "chapter",
		"dimensions": []map[string]any{
			{"dimension": "consistency", "score": 85, "comment": "ve co ban nhat quan"},
			{"dimension": "character", "score": 82, "comment": "nhan vat on dinh"},
			{"dimension": "pacing", "score": 58, "comment": "nhiet do can viet lai"},
			{"dimension": "continuity", "score": 84, "comment": "lien tuc"},
			{"dimension": "foreshadow", "score": 80, "comment": "binh thuong"},
			{"dimension": "hook", "score": 76, "comment": "moc cau binh thuong"},
			{"dimension": "aesthetic", "score": 81, "comment": "ngon ngu ve co ban on"},
		},
		"issues":            []map[string]any{},
		"contract_status":   "partial",
		"verdict":           "polish",
		"summary":           "can tru tuong chuong 58, khong the dua chuong chua hoan thanh vao hang doi.",
		"affected_chapters": []int{65},
		"contract_misses":   []string{"nhiet do vuot qua trach nhiem chuong nay"},
		"contract_notes":    "chi nen xu ly chuong da hoan thanh.",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "pending_rewrites chi co the chua chuong da hoan thanh") {
		t.Fatalf("expected unfinished affected chapter rejection, got %v", err)
	}
	review, err := s.World.LoadReview(58)
	if err != nil {
		t.Fatalf("LoadReview: %v", err)
	}
	if review != nil {
		t.Fatalf("review should not be saved when pending rewrite validation fails: %+v", review)
	}
	p, _ := s.Progress.Load()
	if p.Flow != domain.FlowWriting && p.Flow != "" {
		t.Fatalf("flow should not enter rewrite/polish, got %s", p.Flow)
	}
	if len(p.PendingRewrites) != 0 {
		t.Fatalf("pending_rewrites should remain empty, got %v", p.PendingRewrites)
	}
}

// TestSaveReviewDerivesVerdictFromScore xac minh: verdict duoc suy ra xac dinh tu score,
// verdict khong nhat quan tu mo hinh (vi du score=85 nhung dien warning) khong bao loi nua,
// ma duoc ghi de bang gia tri dung (pass).
// Phong chong hoi quy: mo hinh yeu score/verdict xung dot tung lam save_review that bai lap di lap lai.
func TestSaveReviewDerivesVerdictFromScore(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 10); err != nil {
		t.Fatalf("Progress.Init: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(3, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 3,
		"scope":   "chapter",
		"dimensions": []map[string]any{
			{"dimension": "consistency", "score": 85, "verdict": "pass", "comment": "nhat quan"},
			{"dimension": "character", "score": 82, "comment": "on dinh"}, // bo qua verdict
			{"dimension": "pacing", "score": 78, "verdict": "warning", "comment": "hoi cham"},
			{"dimension": "continuity", "score": 84, "verdict": "pass", "comment": "lien tuc"},
			{"dimension": "foreshadow", "score": 80, "verdict": "pass", "comment": "binh thuong"},
			{"dimension": "hook", "score": 76, "verdict": "warning", "comment": "moc cau binh thuong"},
			{"dimension": "aesthetic", "score": 85, "verdict": "warning", "comment": "ngon ngu on dinh"}, // khong nhat quan: 85 nhung dien warning
		},
		"issues":  []map[string]any{},
		"verdict": "accept",
		"summary": "ok",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err != nil {
		t.Fatalf("Execute should succeed (verdict auto-derived), got %v", err)
	}

	review, err := s.World.LoadReview(3)
	if err != nil || review == nil {
		t.Fatalf("LoadReview: %v", err)
	}
	// 85 -> pass (ghi de warning tu mo hinh); 82 bo qua -> pass.
	if d := review.Dimension("aesthetic"); d == nil || d.Verdict != "pass" {
		t.Fatalf("aesthetic verdict should be derived to pass, got %+v", d)
	}
	if d := review.Dimension("character"); d == nil || d.Verdict != "pass" {
		t.Fatalf("character verdict should be derived to pass, got %+v", d)
	}
}

func TestSaveReviewRejectsMissingAffectedChaptersForRewrite(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 3,
		"scope":   "chapter",
		"dimensions": []map[string]any{
			{"dimension": "consistency", "score": 85, "verdict": "pass", "comment": "ve co ban nhat quan"},
			{"dimension": "character", "score": 82, "verdict": "pass", "comment": "nhan vat on dinh"},
			{"dimension": "pacing", "score": 78, "verdict": "warning", "comment": "hoi cham"},
			{"dimension": "continuity", "score": 84, "verdict": "pass", "comment": "lien tuc"},
			{"dimension": "foreshadow", "score": 80, "verdict": "pass", "comment": "binh thuong"},
			{"dimension": "hook", "score": 76, "verdict": "warning", "comment": "moc cau binh thuong"},
			{"dimension": "aesthetic", "score": 81, "verdict": "pass", "comment": "ngon ngu ve co ban on"},
		},
		"issues":  []map[string]any{},
		"verdict": "rewrite",
		"summary": "can viet lai",
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "affected_chapters is required") {
		t.Fatalf("expected affected_chapters validation error, got %v", err)
	}
}

func TestSaveReviewRejectsIssueWithoutEvidence(t *testing.T) {
	s := store.NewStore(t.TempDir())
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	tool := NewSaveReviewTool(s)
	args, err := json.Marshal(map[string]any{
		"chapter": 3,
		"scope":   "chapter",
		"dimensions": []map[string]any{
			{"dimension": "consistency", "score": 85, "verdict": "pass", "comment": "ve co ban nhat quan"},
			{"dimension": "character", "score": 82, "verdict": "pass", "comment": "nhan vat on dinh"},
			{"dimension": "pacing", "score": 78, "verdict": "warning", "comment": "hoi cham"},
			{"dimension": "continuity", "score": 84, "verdict": "pass", "comment": "lien tuc"},
			{"dimension": "foreshadow", "score": 80, "verdict": "pass", "comment": "binh thuong"},
			{"dimension": "hook", "score": 76, "verdict": "warning", "comment": "moc cau binh thuong"},
			{"dimension": "aesthetic", "score": 81, "verdict": "pass", "comment": "ngon ngu ve co ban on"},
		},
		"issues": []map[string]any{
			{"type": "hook", "severity": "warning", "description": "moc cau cuoi chuong yeu"},
		},
		"verdict":           "polish",
		"summary":           "can tang cuong moc cau.",
		"affected_chapters": []int{3},
	})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	if _, err := tool.Execute(context.Background(), args); err == nil || !strings.Contains(err.Error(), "issue evidence is required") {
		t.Fatalf("expected issue evidence validation error, got %v", err)
	}
}
