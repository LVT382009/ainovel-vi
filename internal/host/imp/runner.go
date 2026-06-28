package imp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
	"github.com/ainovel-vi/ainovel-cli/internal/tools"
)

// Deps truyền tất cả dependency khả plugging của runner vào một lần, tiện mock khi test.
type Deps struct {
	Store       *store.Store
	CommitTool  *tools.CommitChapterTool
	LLM         LLMChat   // Chỉ cần cùng một model, foundation/analyzer đều là suy luận cấu trúc
	Prompts     Prompts
}

// Prompts là hai đoạn prompt dùng trong quy trình imp.
type Prompts struct {
	Foundation string // Suy luận foundation
	Analyzer   string // Suy luận từng chương
}

// Run thực thi toàn bộ quy trình import: split → foundation → chapter loop.
// Chạy trong goroutine riêng; kênh Events được đóng bởi hàm này.
//
// Đánh đổi thiết kế:
//   - Toàn bộ quy trình chạy blocking (CLI task dài), bên gọi chịu mở goroutine nghe kênh;
//   - Bất kỳ bước nào thất bại đều kết thúc ngay, phát StageError;
//   - Giai đoạn chapter bỏ qua yên lặng các chương đã hoàn thành (idempotency commit_chapter là
//     phương án dự phòng, nhưng bỏ qua LLM tiết kiệm token hơn).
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

		// ── 1. Cắt phân chia ──
		emit(StageSplitting, 0, 0, "Đang cắt phân chia chương...", nil)
		chapters, err := SplitFile(opts.SourcePath)
		if err != nil {
			emit(StageError, 0, 0, "Cắt phân chia thất bại", err)
			return
		}
		total := len(chapters)
		if total == 0 {
			emit(StageError, 0, 0,
				"Không nhận diện được chương nào: hỗ trợ tiêu đề « Chương N / Hồi / Thoại / Quyển / Tiết / Mục »"+
					"« Quyển N »« Tựa chương / Ngòi dẫn nhập / Phiên ngoại / Ngoại truyện »"+
					"« Chapter N / Prologue », tương thích Markdown #, khoảng cách fullWidth, bọc【】 và mã hóa GBK."+
					"Xin xác nhận file đúng là văn bản tiểu thuyết phân chương.",
				fmt.Errorf("no chapters matched"))
			return
		}
		emit(StageSplitting, 0, total, fmt.Sprintf("Cắt phân chia xong: %d chương", total), nil)

		// ── 2. Suy luận Foundation (bỏ qua nếu đã hoàn chỉnh) ──
		if needsFoundation(deps.Store, opts) {
			emit(StageFoundation, 0, total, "Đang suy luận Foundation (một lần gọi LLM)...", nil)
			fr, err := ReverseFoundation(ctx, deps.LLM, deps.Prompts.Foundation, chapters)
			if err != nil {
				emit(StageError, 0, total, "Suy luận Foundation thất bại", err)
				return
			}
			scale := pickScale(total)
			if err := PersistFoundation(ctx, deps.Store, scale, fr); err != nil {
				emit(StageError, 0, total, "Lưu Foundation thất bại", err)
				return
			}
			emit(StageFoundation, 0, total,
				fmt.Sprintf("Foundation sẵn sàng: %d nhân vật / %d quy tắc / %d đại cương chương (quyển 1)",
					len(fr.Characters), len(fr.WorldRules), len(domain.FlattenOutline(fr.Volumes))),
				nil)
		} else {
			emit(StageFoundation, 0, total, "Foundation đã tồn tại, bỏ qua suy luận", nil)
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
				emit(StageError, i+1, total, "Người dùng hủy", err)
				return
			}
			chNum := i + 1
			ch := chapters[i]

			// Đã hoàn thành → bỏ qua LLM
			if deps.Store.Progress.IsChapterCompleted(chNum) {
				emit(StageChapter, chNum, total, fmt.Sprintf("Chương %d đã hoàn thành, bỏ qua", chNum), nil)
				continue
			}

			emit(StageChapter, chNum, total, fmt.Sprintf("Phân tích chương %d/%d: %s", chNum, total, ch.Title), nil)

			activeHooks, _ := deps.Store.World.LoadActiveForeshadow()
			analysis, err := AnalyzeChapter(ctx, deps.LLM, deps.Prompts.Analyzer,
				chNum, ch.Title, ch.Content, premise, charactersBlock, activeHooks)
			if err != nil {
				emit(StageError, chNum, total, fmt.Sprintf("Phân tích chương %d thất bại", chNum), err)
				return
			}

			if err := PersistChapter(ctx, deps.Store, deps.CommitTool, chNum, ch.Title, ch.Content, analysis); err != nil {
				emit(StageError, chNum, total, fmt.Sprintf("Lưu chương %d thất bại", chNum), err)
				return
			}
			emit(StageChapter, chNum, total, fmt.Sprintf("Nhập chương %d hoàn thành", chNum), nil)
		}

		emit(StageDone, total, total, fmt.Sprintf("Nhập hoàn thành: %d chương", total), nil)
	}()

	return events, nil
}

// needsFoundation kiểm tra xem có cần suy luận lại foundation hay không.
// ResumeFrom > 1 được xem là "tiếp tục nhập", bỏ qua suy luận; ngược lại theo trạng thái Store.
func needsFoundation(st *store.Store, opts Options) bool {
	if opts.ResumeFrom > 1 {
		return false
	}
	return len(st.FoundationMissing()) > 0
}

// pickScale cấp cấp độ quy hoạch theo số chương; short ≤25, mid ≤80, ngược lại long.
// Không ảnh hưởng import, chỉ ảnh hưởng lúc tiếp tục viết Coordinator chọn prompt architect.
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

// loadCharactersBlock render hồ sơ nhân vật thành khối văn bản ngắn (name/role + một câu mô tả),
// chỉ dành cho tham chiếu ngữ cảnh LLM, không cần cấu trúc chặt chẽ.
func loadCharactersBlock(st *store.Store) string {
	chars, err := st.Characters.Load()
	if err != nil || len(chars) == 0 {
		return ""
	}
	var sb strings.Builder
	for _, c := range chars {
		fmt.Fprintf(&sb, "- **%s** (%s): %s\n", c.Name, c.Role, oneLine(c.Description))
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
