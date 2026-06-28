package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/store"
)

// ReopenBookTool 把đã完结书重新mở进入返工态（仅 Coordinator 持有）.
// 完本sau completePhaseGate 硬拦一切 subagent 派发，用户không có法返工đã写chương.
// 本công cụkhông是 subagent，complete 期可调:它nguyên tử地把 phase 切回 writing,目标章入
// PendingRewrites,flow=rewriting，随sau Flow Router 照既有返工hàng đợi派 writer 逐章重写，
// hàng đợi跑完 commit_chapter 自动重新收尾完结.Gate / Router / edit / commit 重logic均không có需改动.
type ReopenBookTool struct {
	store *store.Store
}

func NewReopenBookTool(s *store.Store) *ReopenBookTool {
	return &ReopenBookTool{store: s}
}

func (t *ReopenBookTool) Name() string  { return "reopen_book" }
func (t *ReopenBookTool) Label() string { return "重开返工" }

func (t *ReopenBookTool) Description() string {
	return "把đã完结（phase=complete）全书重新mở进入返工态，用于用户在完本sau要求重写/打磨某几章." +
		"chapters 是要返工đãhoàn thànhchương号;调用sau这些章进入重写hàng đợi，Host 会逐章派 writer 重写，全部改完自动重新完结." +
		"仅在全书đã完结,且用户明确要求修改đã写chương时使用;用户要新增剧情/扩展篇幅không属返工，không要用本công cụ."
}

// 写công cụ，禁止đồng thời.
func (t *ReopenBookTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *ReopenBookTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *ReopenBookTool) ActivityDescription(_ json.RawMessage) string { return "重新mở全书返工" }

func (t *ReopenBookTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapters", schema.Array("要返工đãhoàn thànhchương号列表（至少一章）", schema.Int(""))).Required(),
		schema.Property("reason", schema.String("返工原因（可选，如\"清理特殊字符\"）")),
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
		return nil, fmt.Errorf("chapters không能为空，需指明要返工chương: %w", errs.ErrToolArgs)
	}

	progress, err := t.store.Progress.Load()
	if err != nil {
		return nil, fmt.Errorf("load progress: %w: %w", errs.ErrStoreRead, err)
	}
	if progress == nil {
		return nil, fmt.Errorf("progress chưa初始化: %w", errs.ErrToolPrecondition)
	}
	// 只能返工đã写章;không在đãhoàn thành集合章号属续写/越界，明确拒绝引导用户走篇幅调整.
	var invalid []int
	for _, ch := range a.Chapters {
		if !slices.Contains(progress.CompletedChapters, ch) {
			invalid = append(invalid, ch)
		}
	}
	if len(invalid) > 0 {
		return nil, fmt.Errorf("第 %v 章尚chưa写完，reopen 只能返工đãhoàn thànhchương（新增/扩展剧情请走篇幅调整）: %w", invalid, errs.ErrToolPrecondition)
	}

	// phase tiên quyết校验在 store.Reopen 内phòng hờ（仅 complete 可调）.
	if err := t.store.Progress.Reopen(a.Chapters, a.Reason); err != nil {
		return nil, fmt.Errorf("reopen: %w: %w", errs.ErrStoreWrite, err)
	}

	// checkpoint:với complete_book 对称（GlobalScope + meta/progress.json）.
	if _, err := t.store.Checkpoints.AppendArtifact(domain.GlobalScope(), "reopen", "meta/progress.json"); err != nil {
		return nil, fmt.Errorf("checkpoint reopen: %w: %w", errs.ErrStoreWrite, err)
	}

	return json.Marshal(map[string]any{
		"reopened":         true,
		"phase":            string(domain.PhaseWriting),
		"pending_rewrites": a.Chapters,
		"next_step":        "đã重新mở并把目标章入队.请chờ Host 指令派 writer 逐章返工;全部改完sau会自动重新完结.",
	})
}
