package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/store"
)

// ReadChapterTool đọcchương原文，让 Agent 能回读自己和trước文文字.
type ReadChapterTool struct {
	store *store.Store
}

func NewReadChapterTool(store *store.Store) *ReadChapterTool {
	return &ReadChapterTool{store: store}
}

func (t *ReadChapterTool) Name() string { return "read_chapter" }
func (t *ReadChapterTool) Description() string {
	return "đọcchương原文.可读bản cuối,nháp，或trích xuấtnhân vậthội thoại片đoạn"
}
func (t *ReadChapterTool) Label() string { return "đọcchương" }

// 纯读công cụ，可đượcđồng thờilập lịch(editor xem xét时常一次读多章).
func (t *ReadChapterTool) ReadOnly(_ json.RawMessage) bool { return true }
func (t *ReadChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return true }

func (t *ReadChapterTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("chương号(读单章时必填)")),
		schema.Property("from", schema.Int("起始chương号(读phạm vi时使用)")),
		schema.Property("to", schema.Int("kết thúcchương号(读phạm vi时使用)")),
		schema.Property("source", schema.Enum("来源", "final", "draft")).Required(),
		schema.Property("character", schema.String("nhân vật名(trích xuấthội thoại片đoạn时使用)")),
		schema.Property("max_runes", schema.Int("每章最大ký tự数(phạm viđọc时截取，mặc định 2000)")),
	)
}

func (t *ReadChapterTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter int `json:"chapter"`
		From int `json:"from"`
		To int `json:"to"`
		Source string `json:"source"`
		Character string `json:"character"`
		MaxRunes int `json:"max_runes"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}

	// mô hình 1:trích xuấtnhân vậthội thoại
	if a.Character != "" {
		chars, _ := t.store.Characters.Load()
		var aliases []string
		for _, c := range chars {
			if c.Name == a.Character {
				aliases = c.Aliases
				break
			}
		}
		var maxCompleted int
		if p, _ := t.store.Progress.Load(); p != nil {
			maxCompleted = maxCompletedChapter(p.CompletedChapters)
		}
		samples := t.store.Drafts.ExtractDialogue(a.Character, aliases, 8, maxCompleted)
		result := map[string]any{
			"character": a.Character,
			"samples": samples,
		}
		if len(samples) == 0 {
			result["hint"] = "该nhân vật暂không cóhội thoại样本，không có需thử lại，trực tiếpvào下一步"
		}
		return json.Marshal(result)
	}

	// mô hình 2:phạm viđọc
	if a.From > 0 && a.To > 0 {
		maxRunes := a.MaxRunes
		if maxRunes <= 0 {
			maxRunes = 2000
		}
		texts, err := t.store.Drafts.LoadChapterRange(a.From, a.To, maxRunes)
		if err != nil {
			return nil, fmt.Errorf("load chapter range: %w", err)
		}
		return json.Marshal(map[string]any{
			"chapters": texts,
			"from": a.From,
			"to": a.To,
		})
	}

	// mô hình 3:单章đọc
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter is required")
	}

	var content string
	var err error
	switch a.Source {
	case "draft":
		content, err = t.store.Drafts.LoadDraft(a.Chapter)
	default: // final
		content, err = t.store.Drafts.LoadChapterText(a.Chapter)
		if err == nil && content == "" {
			slog.Warn("read_chapter đọcbản cuối为空，quay lại到nháp", "module", "tool", "chapter", a.Chapter)
			content, err = t.store.Drafts.LoadDraft(a.Chapter)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("read chapter %d: %w", a.Chapter, err)
	}
	if content == "" {
		return json.Marshal(map[string]any{
			"chapter": a.Chapter,
			"exists": false,
			"hint": "该chương尚chưaghi，如需写作请先调用 draft_chapter",
		})
	}

	return json.Marshal(map[string]any{
		"chapter": a.Chapter,
		"content": content,
		"word_count": len([]rune(content)),
	})
}

// maxCompletedChapter trả vềđãhoàn thànhchương列表trong最大chương号.
func maxCompletedChapter(completed []int) int {
	m := 0
	for _, ch := range completed {
		if ch > m {
			m = ch
		}
	}
	return m
}
