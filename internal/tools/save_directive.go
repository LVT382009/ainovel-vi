package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/voocel/agentcore/schema"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// SaveDirectiveTool lưu trữ lâu dài các yêu cầu sáng tác của người dùng (chỉ Coordinator giữ).
// Ghi xuống meta/user_directives.json, novel_context chèn vào working_memory.user_directives,
// tất cả sub-agent tự động thấy mỗi chương——không phụ thuộc Coordinator chuyển đạt thủ công, hiệu lực qua nén context và khởi động lại.
type SaveDirectiveTool struct {
	store *store.Store
}

func NewSaveDirectiveTool(s *store.Store) *SaveDirectiveTool {
	return &SaveDirectiveTool{store: s}
}

func (t *SaveDirectiveTool) Name() string  { return "save_directive" }
func (t *SaveDirectiveTool) Label() string { return "Lưu chỉ thị lâu dài" }

func (t *SaveDirectiveTool) Description() string {
	return "Lưu trữ lâu dài các yêu cầu sáng tác của người dùng (ví dụ \"sau này tăng tỷ lệ đối thoại\" \"tiêu đề chương chỉ dùng tiếng Việt\")." +
		"Sau khi lưu, tất cả sub-agent mỗi chương đều thấy trong working_memory.user_directives, không cần chuyển đạt lại." +
		"action=add thêm một mục (text bắt buộc, giữ nguyên ý đồ người dùng, có thể cô đọng phù hợp);" +
		"action=remove xóa theo số thứ tự (index bắt buộc, số thứ tự xem danh sách trả về trước đó)." +
		"Trả về danh sách đầy đủ sau cập nhật. Chỉ lưu yêu cầu dạng trạng thái (mô tả đúng khi đọc lại bất kỳ lúc nào);" +
		"Yêu cầu dạng tương đối/hành động (như \"thêm 10 chương\") cấm lưu——công cụ này không phân phối sub-agent, lưu mà không ai thực thi, hãy chuyển qua tuyến sub-agent xử lý ngay."
}

// Công cụ ghi, cấm đồng thời.
func (t *SaveDirectiveTool) ReadOnly(_ json.RawMessage) bool        { return false }
func (t *SaveDirectiveTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *SaveDirectiveTool) ActivityDescription(_ json.RawMessage) string { return "Lưu chỉ thị lâu dài" }

func (t *SaveDirectiveTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("action", schema.Enum("Loại thao tác", "add", "remove")).Required(),
		schema.Property("text", schema.String("Nội dung yêu cầu (bắt buộc khi add): diễn đạt rõ yêu cầu trong một câu, giữ nguyên ý người dùng")),
		schema.Property("index", schema.Int("Số thứ tự mục cần xóa (bắt buộc khi remove, 1-based, xem index trong danh sách trả về)")),
	)
}

func (t *SaveDirectiveTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Action string `json:"action"`
		Text   string `json:"text"`
		Index  int    `json:"index"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}

	var (
		list []domain.UserDirective
		err  error
	)
	switch a.Action {
	case "add":
		text := strings.TrimSpace(a.Text)
		if text == "" {
			return nil, fmt.Errorf("add cần text không rỗng: %w", errs.ErrToolArgs)
		}
		chapter, total := 0, 0
		if progress, perr := t.store.Progress.Load(); perr == nil && progress != nil {
			chapter = progress.NextChapter()
			total = progress.TotalChapters
		}
		list, err = t.store.Directives.Add(domain.UserDirective{
			Text:          text,
			Chapter:       chapter,
			TotalChapters: total,
			CreatedAt:     time.Now().Format(time.RFC3339),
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
		"saved":      true,
		"directives": items,
		"count":      len(items),
	})
}

// directiveFacts chuyển chỉ thị lâu dài thành dạng thực tế cho LLM (kết quả công cụ cùng dạng với chèn phong bì):
// at_* là ảnh chụp tiến độ lúc ban hành——chỉ thị có hiệu lực từ at_chapter trở đi, biểu thức tương đối
// có thể dựa vào at_total_chapters để xác định đã thỏa mãn chưa. created_at là thông tin kiểm toán, không đưa vào LLM.
func directiveFacts(list []domain.UserDirective) []map[string]any {
	items := make([]map[string]any, len(list))
	for i, d := range list {
		items[i] = map[string]any{
			"index":             i + 1,
			"text":              d.Text,
			"at_chapter":        d.Chapter,
			"at_total_chapters": d.TotalChapters,
		}
	}
	return items
}
