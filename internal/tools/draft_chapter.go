package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/voocel/agentcore/schema"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// DraftChapterTool ghi toan chuong ban thoa, thay the cuong trinh write_scene + polish_chapter cu.
// Agent tu chu quyet dinh viet mot lan hay viet tiep theo lo.
type DraftChapterTool struct {
	store *store.Store
}

func NewDraftChapterTool(store *store.Store) *DraftChapterTool {
	return &DraftChapterTool{store: store}
}

func (t *DraftChapterTool) Name() string { return "draft_chapter" }
func (t *DraftChapterTool) Description() string {
	return "ghi noi dung chuong. mode=write ghi de toan chuong, mode=append bo sung vao ban thoa hien co (viet tiep/sua doi)"
}
func (t *DraftChapterTool) Label() string { return "ghi chuong" }

// Cong cu ghi, cam dong thoi (doc-sua-ghi tranh chap).
func (t *DraftChapterTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *DraftChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *DraftChapterTool) Schema() map[string]any {
	// Danh dau mode la required de tuong thich OpenAI strict tool calling -- che do strict
	// yeu cau tat ca properties deu trong danh sach required. Hanh vi "bo qua mode mac dinh write"
	// bay gio can model truyen mode="write" ro rang, nhanh mac dinh cua Execute khong doi.
	return schema.Object(
		schema.Property("chapter", schema.Int("so chuong")).Required(),
		schema.Property("content", schema.String("noi dung chuong")).Required(),
		schema.Property("mode", schema.Enum("che do ghi", "write", "append")).Required(),
	)
}

// StrictSchema bat OpenAI strict tool calling, bat model phai tuan thu nghiem ngat
// schema: tat ca truong required phai dien, arguments khong the "EOT som" xuat hien doi tuong rong.
// litellm truyen tham strict; OpenAI / xAI cac backend ho tro se thuc thi bat buoc, cac backend khac
// bo qua truong an theo thong le HTTP/JSON. Anthropic/Gemini/Bedrock di theo chuoi chuyen doi rieng
// tu nhien se khong thay truong nay.
func (t *DraftChapterTool) StrictSchema() bool { return true }

func (t *DraftChapterTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter int    `json:"chapter"`
		Content string `json:"content"`
		Mode    string `json:"mode"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if a.Content == "" {
		return nil, fmt.Errorf("content must not be empty: %w", errs.ErrToolArgs)
	}
	if err := t.store.Progress.ValidateChapterWork(a.Chapter); err != nil {
		return nil, err
	}
	if t.store.Progress.IsChapterCompleted(a.Chapter) {
		// Duong dan sua doi/viet lai: chuong da hoan thanh nhung van trong pending_rewrites, cho phep ghi de ban thoa
		progress, _ := t.store.Progress.Load()
		inRewriteQueue := progress != nil && slices.Contains(progress.PendingRewrites, a.Chapter)
		if !inRewriteQueue {
			return json.Marshal(map[string]any{
				"chapter":   a.Chapter,
				"skipped":   true,
				"completed": true,
				"reason":    fmt.Sprintf("chuong %d da nop hoan thanh, khong the ghi de", a.Chapter),
			})
		}
	}
	if err := t.store.Progress.StartChapter(a.Chapter); err != nil {
		return nil, fmt.Errorf("mark chapter in progress: %w", err)
	}

	switch a.Mode {
	case "append":
		if err := t.store.Drafts.AppendDraft(a.Chapter, a.Content); err != nil {
			return nil, fmt.Errorf("append draft: %w", err)
		}
		full, err := t.store.Drafts.LoadDraft(a.Chapter)
		if err != nil {
			return nil, fmt.Errorf("load draft after append: %w", err)
		}
		if _, err := t.store.Checkpoints.AppendArtifact(
			domain.ChapterScope(a.Chapter), "draft",
			fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		); err != nil {
			return nil, fmt.Errorf("checkpoint draft: %w", err)
		}
		return json.Marshal(map[string]any{
			"written":    true,
			"chapter":    a.Chapter,
			"mode":       "append",
			"word_count": utf8.RuneCountInString(full),
			"next_step":  "truoc tien read_chapter(source=draft) doc lai ban thoa, roi goi check_consistency, cuoi cung commit_chapter",
		})
	default: // write
		if err := t.store.Drafts.SaveDraft(a.Chapter, a.Content); err != nil {
			return nil, fmt.Errorf("save draft: %w", err)
		}
		if _, err := t.store.Checkpoints.AppendArtifact(
			domain.ChapterScope(a.Chapter), "draft",
			fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		); err != nil {
			return nil, fmt.Errorf("checkpoint draft: %w", err)
		}
		return json.Marshal(map[string]any{
			"written":    true,
			"chapter":    a.Chapter,
			"mode":       "write",
			"word_count": utf8.RuneCountInString(a.Content),
			"next_step":  "truoc tien read_chapter(source=draft) doc lai ban thoa, roi goi check_consistency, cuoi cung commit_chapter",
		})
	}
}
