package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/voocel/agentcore/schema"
	agentcoretools "github.com/voocel/agentcore/tools"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/store"
)

// EditChapterTool 对chươngnháp做定点chuỗi ký tựthay thế，适用于打磨cảnh.
// 相比 draft_chapter 整章重写，token 节省 10x+.
//
// ghi xuốngkhế ước:只改 drafts/{ch:02d}.draft.md，禁止trực tiếp改 chapters/(bản cuối由 commit_chapter 独占).
// Seed 语义:drafts không存在但 chapters 有 → tự động把 chapters 复制到 drafts 作为điểm đầu.
// 归属kiểm tra:chươngđãhoàn thành时phải在 PendingRewrites hàng đợitrong，否则từ chối.
//
// 本công cụ是 agentcore.EditTool 薄đóng gói，找-换logic(多级容错khớp,diff xuất,行尾/BOM 保留)
// toàn bộ复用上游triển khai.
type EditChapterTool struct {
	store *store.Store
	edit *agentcoretools.EditTool
}

func NewEditChapterTool(s *store.Store) *EditChapterTool {
	return &EditChapterTool{
		store: s,
		edit: agentcoretools.NewEdit(s.Dir(), nil),
	}
}

func (t *EditChapterTool) Name() string { return "edit_chapter" }
func (t *EditChapterTool) Label() string { return "biên tậpchương" }

// ReadOnly minh bạchkhai báo写công cụ(phối hợp ConcurrencySafeTool 防止đượcđồng thờilập lịch).
func (t *EditChapterTool) ReadOnly(_ json.RawMessage) bool { return false }

// ConcurrencySafe rõ禁止đồng thời:同chương多次 edit_chapter song song会读-改-写竞态，
// 即使không同chươngsong song也会穿插 checkpoint thứ tự.thống nhất串行最稳.
func (t *EditChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

// ActivityDescription 供 UI/nhật ký展示hiện tạicông cụ活动mô tả.
func (t *EditChapterTool) ActivityDescription(_ json.RawMessage) string { return "biên tậpchươngnháp" }

func (t *EditChapterTool) Description() string {
	return "对chươngnháp做定点chuỗi ký tựthay thế(打磨cảnh首选，比 draft_chapter 整章重写省 token)." +
		"找到 old_string 并thay thế为 new_string，要求chính xáckhớp且唯一(多处khớp需 replace_all=true)." +
		"ghi drafts/{ch}.draft.md;drafts không存在时tự độngtừ chapters 播种." +
		"chươngđãhoàn thành且không在 PendingRewrites hàng đợitrong时từ chốithực thi.每次调用只改一处，多处sửa请多次调用."
}

func (t *EditChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("chương号")).Required(),
		schema.Property("old_string", schema.String("要thay thế原文chính xác片đoạn，多行需chứaxuống dòng;không加 replace_all 时phải在nháptrong唯一出现")).Required(),
		schema.Property("new_string", schema.String("thay thếsau新văn bản")).Required(),
		schema.Property("replace_all", schema.Bool("thay thế所有khớp(mặc định false)")),
	)
}

func (t *EditChapterTool) Execute(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter int `json:"chapter"`
		OldString string `json:"old_string"`
		NewString string `json:"new_string"`
		ReplaceAll bool `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if a.OldString == "" {
		return nil, fmt.Errorf("old_string không能为空: %w", errs.ErrToolArgs)
	}
	if a.OldString == a.NewString {
		return nil, fmt.Errorf("old_string với new_string giống，không có需sửa: %w", errs.ErrToolArgs)
	}

	// 归属kiểm tra:đãhoàn thànhchươngphải在重写hàng đợitrong，避免污染bản cuối
	if t.store.Progress.IsChapterCompleted(a.Chapter) {
		progress, _ := t.store.Progress.Load()
		if progress == nil || !slices.Contains(progress.PendingRewrites, a.Chapter) {
			return nil, fmt.Errorf("第 %d 章đãhoàn thành且không在 PendingRewrites hàng đợitrong，không能biên tập;需sửa请先由 editor 评审kích hoạt重写/打磨: %w", a.Chapter, errs.ErrToolPrecondition)
		}
	}

	// Seed:drafts không存在时từ chapters 复制一份作为điểm đầu
	if err := t.ensureDraft(a.Chapter); err != nil {
		return nil, err
	}

	// ủy thác agentcore.EditTool hoàn thành找-换
	subArgs, _ := json.Marshal(map[string]any{
		"path": fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		"file_path": fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		"old_text": a.OldString,
		"old_string": a.OldString,
		"new_text": a.NewString,
		"new_string": a.NewString,
		"replace_all": a.ReplaceAll,
	})
	result, err := t.edit.Execute(ctx, subArgs)
	if err != nil {
		return nil, fmt.Errorf("apply edit: %w: %w", errs.ErrToolPrecondition, err)
	}

	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(a.Chapter), "edit",
		fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
	); err != nil {
		return nil, fmt.Errorf("checkpoint edit: %w: %w", errs.ErrStoreWrite, err)
	}

	// 附加指引:让 writer 知道tiếp theobước，避免遗漏 check_consistency / commit_chapter
	var passthrough map[string]any
	if err := json.Unmarshal(result, &passthrough); err != nil {
		return result, nil
	}
	passthrough["chapter"] = a.Chapter
	passthrough["next_step"] = "edit đãghi xuống.仍有硬伤可再次 edit_chapter;否则 check_consistency sau commit_chapter"
	return json.Marshal(passthrough)
}

// ensureDraft bảo đảm drafts/{ch}.draft.md 存在:
// - đã有nháp → trực tiếptrả về
// - không cónháp但有bản cuối → 把bản cuối复制到 drafts 作为sửađiểm đầu(常见于打磨cảnh)
// - 都没有 → 报错，gợi ý先用 draft_chapter tạonháp đầu
func (t *EditChapterTool) ensureDraft(chapter int) error {
	draft, err := t.store.Drafts.LoadDraft(chapter)
	if err != nil {
		return fmt.Errorf("load draft: %w: %w", errs.ErrStoreRead, err)
	}
	if draft != "" {
		return nil
	}
	text, err := t.store.Drafts.LoadChapterText(chapter)
	if err != nil {
		return fmt.Errorf("load chapter: %w: %w", errs.ErrStoreRead, err)
	}
	if text == "" {
		return fmt.Errorf("第 %d 章không cónháp也không cóbản cuối，请先调 draft_chapter(mode=write, chapter=%d) tạonháp đầu: %w", chapter, chapter, errs.ErrToolPrecondition)
	}
	if err := t.store.Drafts.SaveDraft(chapter, text); err != nil {
		return fmt.Errorf("seed draft from chapter: %w: %w", errs.ErrStoreWrite, err)
	}
	return nil
}
