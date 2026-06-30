package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/store"
)

// SaveDirectiveTool bền化用户长效sáng tác要求(仅 Coordinator 持有).
// ghi xuống到 meta/user_directives.json，novel_context 注入 working_memory.user_directives，
// 所有子đại diện每章tự động看到 — — khôngphụ thuộc Coordinator 派单时人肉转达，跨nén,跨重启生效.
type SaveDirectiveTool struct {
	store *store.Store
}

func NewSaveDirectiveTool(s *store.Store) *SaveDirectiveTool {
	return &SaveDirectiveTool{store: s}
}

func (t *SaveDirectiveTool) Name() string { return "save_directive" }
func (t *SaveDirectiveTool) Label() string { return "lưu长效指令" }

func (t *SaveDirectiveTool) Description() string {
	return "bền化用户长效sáng tác要求(如\"以sauhội thoạichiếm提高\"\"chương标题只用trong文\")." +
		"lưusau所有子đại diện每章都会在 working_memory.user_directives 看到，không có需再转达." +
		"action=add thêm vào一条(text 必填，原样保留用户意图，可适当凝练);" +
		"action=remove 按序号xóa(index 必填，序号见上次trả về列表)." +
		"trả vềcập nhậtsautoàn bộ列表.只lưutrạng thái式要求(任何时候重读都成立mô tả);" +
		"相对式/动作式指令(如\"thêm10章\")禁止lưu — — 本công cụkhông派发子đại diện，存了等于没人thực thi，请走子đại diệnđịnh tuyến立即xử lý."
}

// 写công cụ，禁止đồng thời.
func (t *SaveDirectiveTool) ReadOnly(_ json.RawMessage) bool { return false }
func (t *SaveDirectiveTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *SaveDirectiveTool) ActivityDescription(_ json.RawMessage) string { return "lưu长效指令" }

func (t *SaveDirectiveTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("action", schema.Enum("操作kiểu", "add", "remove")).Required(),
		schema.Property("text", schema.String("要求内容(add 时必填):一句话说清要求，保留用户原意")),
		schema.Property("index", schema.Int("要xóa条目序号(remove 时必填，1-based，见列表trả về index)")),
	)
}

func (t *SaveDirectiveTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Action string `json:"action"`
		Text string `json:"text"`
		Index int `json:"index"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}

	var (
		list []domain.UserDirective
		err error
	)
	switch a.Action {
	case "add":
		text := strings.TrimSpace(a.Text)
		if text == "" {
			return nil, fmt.Errorf("add cần非空 text: %w", errs.ErrToolArgs)
		}
		chapter, total := 0, 0
		if progress, perr := t.store.Progress.Load(); perr == nil && progress != nil {
			chapter = progress.NextChapter()
			total = progress.TotalChapters
		}
		list, err = t.store.Directives.Add(domain.UserDirective{
			Text: text,
			Chapter: chapter,
			TotalChapters: total,
			CreatedAt: time.Now().Format(time.RFC3339),
		})
	case "remove":
		if a.Index < 1 {
			return nil, fmt.Errorf("remove cần index >= 1: %w", errs.ErrToolArgs)
		}
		list, err = t.store.Directives.Remove(a.Index)
	default:
		return nil, fmt.Errorf("unknown action %q: %w", a.Action, errs.ErrToolArgs)
	}
	if err != nil {
		return nil, err
	}

	items := directiveFacts(list)
	return json.Marshal(map[string]any{
		"saved": true,
		"directives": items,
		"count": len(items),
	})
}

// directiveFacts 把长效指令转为给 LLM 事实视图(công cụkết quảvới信封注入同形):
// at_* 是下达时tiến độảnh chụp nhanh — — 指令自 at_chapter 起向sau生效，相对式表述可据
// at_total_chapters 判定是否đã满足.created_at 是kiểm toán信息，không进 LLM.
func directiveFacts(list []domain.UserDirective) []map[string]any {
	items := make([]map[string]any, len(list))
	for i, d := range list {
		items[i] = map[string]any{
			"index": i + 1,
			"text": d.Text,
			"at_chapter": d.Chapter,
			"at_total_chapters": d.TotalChapters,
		}
	}
	return items
}
