package imp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/tools"
)

// Deps truyền tất cả phụ thuộc có thể cắm của runner vào một lần, thuận tiện cho mock kiểm tra.
type Deps struct {
	Store *store.Store
	CommitTool *tools.CommitChapterTool
	LLM LLMChat // Chỉ cần cùng model, foundation/analyzer đều là cấu trúc suy diễn ngược
	Prompts Prompts
}

// Prompts là hai đoạn gợi ý mà quy trình imp sử dụng.
type Prompts struct {
	Foundation string // Suy diễn ngược foundation
	Analyzer string // Suy diễn ngược chương đơn
}

// Run thực thi toàn bộ quy trình import: split -> foundation -> vòng lặp chương.
// Chạy trong goroutine riêng; kênh Events do hàm này đóng.
//
// Đánh đổi thiết kế:
// - Toàn bộ quy trình là thực thi chặn (tác vụ dài CLI), bên gọi chịu trách mở goroutine nghe kênh;
// - Bất kỳ bước nào thất bại đều kết thúc ngay, gửi sự kiện StageError;
// - Giai đoạn chương bỏ qua silently các chương đã hoàn thành (commit_chapter lũy đẳng là phòng hờ, nhưng bỏ qua LLM tiết kiệm token hơn).
func Run(ctx context.Context, deps Deps, opts Options) (<-chan Event, error) {
	if deps.Store == nil || deps.CommitTool == nil || deps.LLM == nil {
		return nil, fmt.Errorf("deps incomplete")
	}
	if strings.TrimSpace(opts.SourcePath) == "" {
		return nil, fmt.Errorf("source path is required")
	}

	events := make(chan Event, 32)

	go func() {
		defer close(events)
		emit := func(stage Stage, current, total int, msg string, err error) {
			ev := Event{Time: time.Now(), Stage: stage, Current: current, Total: total, Message: msg, Err: err}
			select {
			case events <- ev:
			case <-ctx.Done():
			}
		}

		// ── 1. Cắt phân ──
		emit(StageSplitting, 0, 0, "Đang cắt phân chương...", nil)
		chapters, err := SplitFile(opts.SourcePath)
		if err != nil {
			emit(StageError, 0, 0, "Cắt phân thất bại", err)
			return
		}
		total := len(chapters)
		if total == 0 {
			emit(StageError, 0, 0,
				"chưa nhận diện được chương nào: hỗ trợ \"Chương N/Hồi N/Phần N/Tập N/Tiết/Màn\" \"Tập N\" \"Tự chương/Khư từ/Vĩ thanh/Phi ngoại/Ngoại truyện\" "+
					"\"Chapter N / Prologue\" v.v., tương thích Markdown #, khoảng cách toàn giác, [] bao bọc với mã hóa GBK."+
					"Xin xác nhận tệp đúng là văn bản tiểu thuyết phân chương.",
				fmt.Errorf("no chapters matched"))
			return
		}
		emit(StageSplitting, 0, total, fmt.Sprintf("Cắt phân hoàn thành: %d chương", total), nil)

		// ── 2. Suy diễn ngược Foundation (bỏ qua khi đã đầy đủ) ──
		if needsFoundation(deps.Store, opts) {
			emit(StageFoundation, 0, total, "Đang suy diễn ngược Foundation (1 lần gọi LLM)...", nil)
			fr, err := ReverseFoundation(ctx, deps.LLM, deps.Prompts.Foundation, chapters)
			if err != nil {
				emit(StageError, 0, total, "Suy diễn ngược Foundation thất bại", err)
				return
			}
			scale := pickScale(total)
			if err := PersistFoundation(ctx, deps.Store, scale, fr); err != nil {
				emit(StageError, 0, total, "Ghi Foundation xuống thất bại", err)
				return
			}
			emit(StageFoundation, 0, total,
				fmt.Sprintf("Foundation đã sẵn sàng: %d nhân vật / %d quy tắc / %d chương đại cương (tập đầu)",
					len(fr.Characters), len(fr.WorldRules), len(domain.FlattenOutline(fr.Volumes))),
				nil)
		} else {
			emit(StageFoundation, 0, total, "Foundation đã tồn tại, bỏ qua suy diễn ngược", nil)
		}

		// ── 3. Vòng lặp chương ──
		premise, _ := deps.Store.Outline.LoadPremise()
		charactersBlock := loadCharactersBlock(deps.Store)

		startIdx := 0
		if opts.ResumeFrom > 1 {
			startIdx = opts.ResumeFrom - 1
		}
		for i := startIdx; i < total; i++ {
			if err := ctx.Err(); err != nil {
				emit(StageError, i+1, total, "Người dùng hủy bỏ", err)
				return
			}
			chNum := i + 1
			ch := chapters[i]

			// đã hoàn thành -> bỏ qua LLM
			if deps.Store.Progress.IsChapterCompleted(chNum) {
				emit(StageChapter, chNum, total, fmt.Sprintf("Chương %d đã hoàn thành, bỏ qua", chNum), nil)
				continue
			}

			emit(StageChapter, chNum, total, fmt.Sprintf("Phân tích chương %d/%d: %s", chNum, total, ch.Title), nil)

			activeHooks, _ := deps.Store.World.LoadActiveForeshadow()
			analysis, err := AnalyzeChapter(ctx, deps.LLM, deps.Prompts.Analyzer,
				chNum, ch.Title, ch.Content, premise, charactersBlock, activeHooks)
			if err != nil {
				emit(StageError, chNum, total, fmt.Sprintf("第 %d 章phân tíchthất bại", chNum), err)
				return
			}

			if err := PersistChapter(ctx, deps.Store, deps.CommitTool, chNum, ch.Title, ch.Content, analysis); err != nil {
				emit(StageError, chNum, total, fmt.Sprintf("第 %d 章ghi xuốngthất bại", chNum), err)
				return
			}
			emit(StageChapter, chNum, total, fmt.Sprintf("第 %d 章nhập vàohoàn thành", chNum), nil)
		}

		emit(StageDone, total, total, fmt.Sprintf("nhập vàohoàn thành:%d 章", total), nil)
	}()

	return events, nil
}

// needsFoundation 判断是否cần重新反推 foundation.
// 用户rõ ResumeFrom > 1 视为"接着nhập vào"，bỏ qua反推;否则按 Store trạng thái判断.
func needsFoundation(st *store.Store, opts Options) bool {
	if opts.ResumeFrom > 1 {
		return false
	}
	return len(st.FoundationMissing()) > 0
}

// pickScale 根据章数给规划cấp一个合理初值;short ≤25, mid ≤80, 否则 long.
// khôngtác động import 本身，只tác độngtiếp theotiếp viết时 Coordinator chọn lọc architect gợi ý词.
func pickScale(total int) domain.PlanningTier {
	switch {
	case total <= 25:
		return domain.PlanningTierShort
	case total <= 80:
		return domain.PlanningTierMid
	default:
		return domain.PlanningTierLong
	}
}

// loadCharactersBlock 把nhân vật档案渲染成简短văn bản块(name/role + 一句mô tả)，
// 仅供 LLM ngữ cảnhtham khảo，khôngcầnnghiêm ngặtcấu trúc.
func loadCharactersBlock(st *store.Store) string {
	chars, err := st.Characters.Load()
	if err != nil || len(chars) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, c := range chars {
		fmt.Fprintf(&sb, "- **%s**(%s):%s\n", c.Name, c.Role, oneLine(c.Description))
	}
	return sb.String()
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 200 {
		return s[:200] + "…"
	}
	return s
}
