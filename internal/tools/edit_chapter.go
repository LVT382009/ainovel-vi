package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/voocel/agentcore/schema"
	agentcoretools "github.com/voocel/agentcore/tools"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// EditChapterTool thực hiện thay thế chuỗi định điểm trên bản nháp chương, phù hợp cho hoàn thiện.
// So với draft_chapter viết lại toàn chương, tiết kiệm token 10x+.
//
// Cam kết lưu trữ: chỉ thay đổi drafts/{ch:02d}.draft.md, cấm trực tiếp sửa chapters/ (bản cuối do commit_chapter chiếm dụng độc quyền).
// Ngữ nghĩa Seed: drafts không tồn tại nhưng chapters có → tự động sao chép chapters vào drafts làm điểm khởi đầu.
// Kiểm tra quyền thuộc: khi chương đã hoàn thành phải nằm trong hàng đợi PendingRewrites, nếu không từ chối.
//
// Công cụ này là bao bọc mỏng của agentcore.EditTool, logic tìm-thay (khớp nhiều cấp dung sai, xuất diff, giữ nguyên cuối dòng/BOM)
// đều dùng lại hiện thực upstream.
type EditChapterTool struct {
	store *store.Store
	edit  *agentcoretools.EditTool
}

func NewEditChapterTool(s *store.Store) *EditChapterTool {
	return &EditChapterTool{
		store: s,
		edit:  agentcoretools.NewEdit(s.Dir(), nil),
	}
}

func (t *EditChapterTool) Name() string  { return "edit_chapter" }
func (t *EditChapterTool) Label() string { return "Chỉnh sửa chương" }

// ReadOnly khai báo rõ đây là công cụ ghi (phối hợp ConcurrencySafeTool ngăn bị điều phối concurrent).
func (t *EditChapterTool) ReadOnly(_ json.RawMessage) bool { return false }

// ConcurrencySafe cấm rõ concurrent: edit_chapter cùng chương chạy song song sẽ gây cạnh tranh đọc-sửa-ghi,
// cho dù các chương khác nhau song song cũng sẽ xen kẽ thứ tự checkpoint. Thực hiện nối tiếp thống nhất ổn định nhất.
func (t *EditChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

// ActivityDescription cung cấp mô tả hoạt động của công cụ hiện tại cho UI/nhật ký hiển thị.
func (t *EditChapterTool) ActivityDescription(_ json.RawMessage) string { return "Chỉnh sửa bản nháp chương" }

func (t *EditChapterTool) Description() string {
	return "Thực hiện thay thế chuỗi định điểm trên bản nháp chương (ưu tiên hoàn thiện, tiết kiệm token hơn draft_chapter viết lại toàn chương)." +
		"Tìm old_string và thay bằng new_string, yêu cầu khớp chính xác và duy nhất (nhiều kết quả khớp cần replace_all=true)." +
		"Ghi vào drafts/{ch}.draft.md; khi drafts không tồn tại tự động gieo từ chapters." +
		"Khi chương đã hoàn thành và không nằm trong hàng đợi PendingRewrites thì từ chối thực hiện. Mỗi lần gọi chỉ sửa một chỗ, nhiều chỗ cần gọi nhiều lần."
}

func (t *EditChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("Số chương")).Required(),
		schema.Property("old_string", schema.String("Đoạn văn bản gốc chính xác cần thay thế, nhiều dòng cần bao gồm ký tự xuống dòng; không thêm replace_all thì phải xuất hiện duy nhất trong bản nháp")).Required(),
		schema.Property("new_string", schema.String("Văn bản mới sau khi thay thế")).Required(),
		schema.Property("replace_all", schema.Bool("Thay thế tất cả kết quả khớp (mặc định false)")),
	)
}

func (t *EditChapterTool) Execute(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter    int    `json:"chapter"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if a.OldString == "" {
		return nil, fmt.Errorf("old_string không được để trống: %w", errs.ErrToolArgs)
	}
	if a.OldString == a.NewString {
		return nil, fmt.Errorf("old_string giống new_string, không cần sửa: %w", errs.ErrToolArgs)
	}

	// Kiểm tra quyền thuộc: chương đã hoàn thành phải nằm trong hàng đợi viết lại, tránh ô nhiễm bản cuối
	if t.store.Progress.IsChapterCompleted(a.Chapter) {
		progress, _ := t.store.Progress.Load()
		if progress == nil || !slices.Contains(progress.PendingRewrites, a.Chapter) {
			return nil, fmt.Errorf("Chương %d đã hoàn thành và không nằm trong hàng đợi PendingRewrites, không thể chỉnh sửa; cần sửa đổi xin hãy do editor xét duyệt triggering viết lại/hoàn thiện: %w", a.Chapter, errs.ErrToolPrecondition)
		}
	}

	// Seed: khi drafts không tồn tại, sao chép từ chapters làm điểm khởi đầu
	if err := t.ensureDraft(a.Chapter); err != nil {
		return nil, err
	}

	// Ủy thác agentcore.EditTool hoàn thành tìm-thay
	subArgs, _ := json.Marshal(map[string]any{
		"path":        fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		"file_path":   fmt.Sprintf("drafts/%02d.draft.md", a.Chapter),
		"old_text":    a.OldString,
		"old_string":  a.OldString,
		"new_text":    a.NewString,
		"new_string":  a.NewString,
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

	// Chỉ dẫn kèm theo: cho writer biết các bước tiếp theo, tránh bỏ sót check_consistency / commit_chapter
	var passthrough map[string]any
	if err := json.Unmarshal(result, &passthrough); err != nil {
		return result, nil
	}
	passthrough["chapter"] = a.Chapter
	passthrough["next_step"] = "edit đã lưu. Vẫn có lỗi nặng có thể edit_chapter lại; nếu không thì check_consistency rồi commit_chapter"
	return json.Marshal(passthrough)
}

// ensureDraft đảm bảo drafts/{ch}.draft.md tồn tại:
//   - đã có bản nháp → trả về trực tiếp
//   - không có bản nháp nhưng có bản cuối → sao chép bản cuối vào drafts làm điểm khởi đầu sửa đổi (phổ biến trong hoàn thiện)
//   - đều không có → báo lỗi, nhắc hãy dùng draft_chapter tạo bản nháp đầu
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
		return fmt.Errorf("Chương %d không có bản nháp cũng không có bản cuối, xin hãy gọi draft_chapter(mode=write, chapter=%d) tạo bản nháp đầu: %w", chapter, chapter, errs.ErrToolPrecondition)
	}
	if err := t.store.Drafts.SaveDraft(chapter, text); err != nil {
		return fmt.Errorf("seed draft from chapter: %w: %w", errs.ErrStoreWrite, err)
	}
	return nil
}
