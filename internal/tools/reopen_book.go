package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/voocel/agentcore/schema"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// ReopenBookTool mở lại sách đã hoàn thành để vào trạng thái viết lại (chỉ Coordinator nắm giữ).
// Sau khi hoàn thành, completePhaseGate chặn mọi lệnh điều phối subagent, người dùng không thể viết lại chuong đã viết.
// Công cụ này không phải subagent, có thể gọi trong giai đoạn complete: nó chuyển phase về writing một cách nguyên tử,
// chuong mục tiêu vào PendingRewrites, flow=rewriting, sau đó Flow Router điều phối writer viết lại từng chuong theo hàng đợi hiện có,
// khi hàng đợi chạy xong commit_chapter tự động hoàn thành lại. Gate / Router / edit / commit không cần thay đổi logic.
type ReopenBookTool struct {
	store *store.Store
}

func NewReopenBookTool(s *store.Store) *ReopenBookTool {
	return &ReopenBookTool{store: s}
}

func (t *ReopenBookTool) Name() string  { return "reopen_book" }
func (t *ReopenBookTool) Label() string { return "mở_lại_viết_lại" }

func (t *ReopenBookTool) Description() string {
	return "Mở lại toàn bộ sách đã hoàn thành (phase=complete) để vào trạng thái viết lại, dùng khi người dùng yêu cầu viết lại/chỉnh sửa vài chuong sau khi đã kết thúc." +
		"chapters là danh sách số chuong đã hoàn thành cần viết lại; sau khi gọi, các chuong này vào hàng đợi viết lại, Host sẽ từng chuong điều phối writer viết lại, khi sửa xong tự động hoàn thành lại." +
		"Chỉ dùng khi toàn bộ sách đã hoàn thành và người dùng yêu cầu rõ ràng sửa chuong đã viết; người dùng muốn thêm cot truyen/mở rộng boi canh không thuộc viết lại, đừng dùng công cụ này."
}

// Công cụ ghi, cấm chạy song song.
func (t *ReopenBookTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *ReopenBookTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *ReopenBookTool) ActivityDescription(_ json.RawMessage) string { return "mở lại toàn bộ sách để viết lại" }

func (t *ReopenBookTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapters", schema.Array("danh sách số chuong đã hoàn thành cần viết lại (ít nhất 1 chuong)", schema.Int(""))).Required(),
		schema.Property("reason", schema.String("lý do viết lại (tùy chọn, ví dụ \"loại bỏ ký tự đặc biệt\")")),
	)
}

func (t *ReopenBookTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapters []int  `json:"chapters"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if len(a.Chapters) == 0 {
		return nil, fmt.Errorf("chapters không được trống, cần chỉ rõ chuong cần viết lại: %w", errs.ErrToolArgs)
	}

	progress, err := t.store.Progress.Load()
	if err != nil {
		return nil, fmt.Errorf("load progress: %w: %w", errs.ErrStoreRead, err)
	}
	if progress == nil {
		return nil, fmt.Errorf("progress chưa khởi tạo: %w", errs.ErrToolPrecondition)
	}
	// Chỉ được viết lại chuong đã viết; số chuong không thuộc tập đã hoàn thành là viết tiếp/vượt phạm vi, từ chối rõ ràng hướng người dùng đi điều chỉnh boi canh.
	var invalid []int
	for _, ch := range a.Chapters {
		if !slices.Contains(progress.CompletedChapters, ch) {
			invalid = append(invalid, ch)
		}
	}
	if len(invalid) > 0 {
		return nil, fmt.Errorf("chuong %v chưa viết xong, reopen chỉ viết lại được chuong đã hoàn thành (thêm/mở rộng cot truyen xin đi điều chỉnh boi canh): %w", invalid, errs.ErrToolPrecondition)
	}

	// kiểm tra điều kiện trước trong store.Reopen đảm bảo (chỉ complete mới gọi được).
	if err := t.store.Progress.Reopen(a.Chapters, a.Reason); err != nil {
		return nil, fmt.Errorf("reopen: %w: %w", errs.ErrStoreWrite, err)
	}

	// checkpoint: đối xứng với complete_book (GlobalScope + meta/progress.json).
	if _, err := t.store.Checkpoints.AppendArtifact(domain.GlobalScope(), "reopen", "meta/progress.json"); err != nil {
		return nil, fmt.Errorf("checkpoint reopen: %w: %w", errs.ErrStoreWrite, err)
	}

	return json.Marshal(map[string]any{
		"reopened":         true,
		"phase":            string(domain.PhaseWriting),
		"pending_rewrites": a.Chapters,
		"next_step":        "Đã mở lại và đưa chuong mục tiêu vào hàng đợi. Xin đợi Host chỉ lệnh điều phối writer viết lại từng chuong; khi sửa xong sẽ tự động hoàn thành lại.",
	})
}
