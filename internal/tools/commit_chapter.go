package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/rules"
	"github.com/voocel/ainovel-cli/internal/store"
)

// CommitChapterTool nộp chương: tải nội dung chính → lưu bản cuối → tạo tóm tắt → cập nhật trạng thái → cập nhật tiến độ.
type CommitChapterTool struct {
	store *store.Store
	rulesOpts rules.LoadOptions // tùy chọn; khi LoadOptions trống sẽ không tạo rule_violations
}

func NewCommitChapterTool(store *store.Store) *CommitChapterTool {
	return &CommitChapterTool{store: store}
}

// WithRules chèn tùy chọn quy tắc người dùng, để rule_violations trong kết quả kiểm tra kèm theo quy tắc người dùng.
// không gọi phương thức này thì chỉ thực thi Lint cơ sở nội tại (cơ chế kiểm tra dư lượng, luôn bật).
func (t *CommitChapterTool) WithRules(opts rules.LoadOptions) *CommitChapterTool {
	t.rulesOpts = opts
	return t
}

// commitOutput trên nền domain.CommitResult mở rộng trường, giữ domain package không phụ thuộc rules.
// Do nhúng trường sẽ được JSON marshaler promoted, tuần tự hóa kết quả tương đương cấu trúc phẳng.
type commitOutput struct {
	domain.CommitResult
	RuleViolations []rules.Violation `json:"rule_violations,omitempty"`
}

func (t *CommitChapterTool) Name() string { return "commit_chapter" }
func (t *CommitChapterTool) Description() string {
	return "nộp chương bản cuối. tải nội dung chính lưu thành bản cuối, cập nhật dòng thời gian, tiềm ẩn, quan hệ, nhân vật trạng thái và tiến độ." +
		"trả về cấu trúc hóa sự thực: next_chapter / review_required / arc_end / volume_end / needs_expansion / book_complete / flow v.v."
}
func (t *CommitChapterTool) Label() string { return "nộp chương" }

// ghi công cụ (liên miền nguyên tử thao tác: nháp -> bản cuối -> tóm tắt -> tiến độ -> checkpoint), cấm đồng thời.
func (t *CommitChapterTool) ReadOnly(_ json.RawMessage) bool { return false }
func (t *CommitChapterTool) ConcurrencySafe(_ json.RawMessage) bool { return false }

func (t *CommitChapterTool) Schema() map[string]any {
	timelineSchema := schema.Object(
		schema.Property("time", schema.String("thời gian trong cốt truyện")).Required(),
		schema.Property("event", schema.String("mô tả sự kiện")).Required(),
		schema.Property("characters", schema.Array("nhân vật liên quan", schema.String(""))),
	)
	foreshadowSchema := schema.Object(
		schema.Property("id", schema.String("tiềm ẩn ID")).Required(),
		schema.Property("action", schema.Enum("thao tác", "plant", "advance", "resolve")).Required(),
		schema.Property("description", schema.String("mô tả tiềm ẩn (chỉ cần khi plant)")),
	)
	relationshipSchema := schema.Object(
		schema.Property("character_a", schema.String("nhân vật A")).Required(),
		schema.Property("character_b", schema.String("nhân vật B")).Required(),
		schema.Property("relation", schema.String("hiện tạiquan hệmô tả")).Required(),
	)
	stateChangeSchema := schema.Object(
		schema.Property("entity", schema.String("tên nhân vật hoặc thực thể")).Required(),
		schema.Property("field", schema.String("thay đổithuộc tính")).Required(),
		schema.Property("old_value", schema.String("thay đổitrước值")),
		schema.Property("new_value", schema.String("thay đổisau值")).Required(),
		schema.Property("reason", schema.String("thay đổinguyên nhân")),
	)
	feedbackSchema := schema.Object(
		schema.Property("deviation", schema.String("偏离đại cươngmô tả")).Required(),
		schema.Property("suggestion", schema.String("对tiếp theođại cươngđiều chỉnhđề nghị")).Required(),
	)
	return schema.Object(
		schema.Property("chapter", schema.Int("chương号")).Required(),
		schema.Property("summary", schema.String("本章内容tóm tắt(200字以内)")).Required(),
		schema.Property("characters", schema.Array("本章xuất hiệnnhân vật名", schema.String(""))).Required(),
		schema.Property("key_events", schema.Array("本章th then chốtsự kiện", schema.String(""))).Required(),
		schema.Property("timeline_events", schema.Array("本章dòng thời giansự kiện", timelineSchema)),
		schema.Property("foreshadow_updates", schema.Array("tiềm ẩn操作", foreshadowSchema)),
		schema.Property("relationship_changes", schema.Array("quan hệthay đổi", relationshipSchema)),
		schema.Property("state_changes", schema.Array("nhân vật/实体trạng tháithay đổi", stateChangeSchema)),
		schema.Property("cast_intros", schema.Array("giới thiệu ngắn nhân vật thứ yếu xuất hiện lần đầu trong chương và có thể xuất hiện tiếp (không gồm nhân vật chính và nhân vật đã có trong characters.json)", schema.Object(
			schema.Property("name", schema.String("tên nhân vật")).Required(),
			schema.Property("brief_role", schema.String("định vị một câu (như: chủ quán trọ/đánh thủ đánh bạc)")).Required(),
		))),
		schema.Property("hook_type", schema.Enum("kiểu móc nối cuối chương", "crisis", "mystery", "desire", "emotion", "choice")),
		schema.Property("dominant_strand", schema.Enum("dòng thuật chuyện chủ đạo trong chương", "quest", "fire", "constellation")),
		schema.Property("feedback", feedbackSchema),
	)
}

func (t *CommitChapterTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter int `json:"chapter"`
		Summary string `json:"summary"`
		Characters []string `json:"characters"`
		KeyEvents []string `json:"key_events"`
		TimelineEvents []domain.TimelineEvent `json:"timeline_events"`
		ForeshadowUpdates []domain.ForeshadowUpdate `json:"foreshadow_updates"`
		RelationshipChanges []domain.RelationshipEntry `json:"relationship_changes"`
		StateChanges []domain.StateChange `json:"state_changes"`
		CastIntros []domain.CastIntro `json:"cast_intros"`
		HookType string `json:"hook_type"`
		DominantStrand string `json:"dominant_strand"`
		Feedback *domain.OutlineFeedback `json:"feedback"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w: %w", errs.ErrToolArgs, err)
	}
	if a.Chapter <= 0 {
		return nil, fmt.Errorf("chapter must be > 0: %w", errs.ErrToolArgs)
	}
	if t.store.Progress.IsChapterCompleted(a.Chapter) {
		// dọn dẹp可能残留 PendingCommit(sập发生在 ProgressMarked 之sau,ClearPendingCommit 之trước)
		if pending, _ := t.store.Signals.LoadPendingCommit(); pending != nil && pending.Chapter == a.Chapter {
			_ = t.store.Signals.ClearPendingCommit()
		}
		// đường dẫn gu lại/ghi đè: chương dù đã hoàn thành nhưng vẫn trong pending_rewrites, cho phép ghi đè và drain hàng đợi
		progress, _ := t.store.Progress.Load()
		if progress != nil && slices.Contains(progress.PendingRewrites, a.Chapter) {
			return t.executeRewriteCommit(a.Chapter, a.Summary, a.Characters, a.KeyEvents,
				a.HookType, a.DominantStrand, progress)
		}
		return t.buildSkipResult(a.Chapter, progress)
	}
	existingPending, err := t.store.Signals.LoadPendingCommit()
	if err != nil {
		return nil, fmt.Errorf("load pending commit: %w: %w", errs.ErrStoreRead, err)
	}
	if existingPending != nil && existingPending.Chapter != a.Chapter {
		return nil, fmt.Errorf("tồn tại chương nộp chưa khôi phục: chương %d (phễu %s), hãy khôi phục hoặc nộp lại chương đó: %w", existingPending.Chapter, existingPending.Stage, errs.ErrToolConflict)
	}
	if err := t.store.Progress.ValidateChapterWork(a.Chapter); err != nil {
		// hàng đợixung đột保持原样(đã带 ErrToolConflict phân loại);其他 IO lỗi归 Precondition.
		if errors.Is(err, errs.ErrToolConflict) {
			return nil, err
		}
		return nil, fmt.Errorf("chươnghiện tạikhôngcho phépnộp: %w: %w", errs.ErrToolPrecondition, err)
	}

	// 分层mô hìnhvượt biênchặn:phải先于任何写操作，否则vượt biên commit 会把chươngtệp,tóm tắt,
	// Progress 都改坏.boundary 复用给下方第 6b 步算chuỗi/tậptín hiệu.
	var boundary *store.ArcBoundary
	if progress, perr := t.store.Progress.Load(); perr == nil && progress != nil && progress.Layered {
		b, bErr := t.store.Outline.CheckArcBoundary(a.Chapter)
		if bErr != nil {
			return nil, fmt.Errorf("chuỗi biên giới phát hiện thất bại chapter=%d: %w: %w", a.Chapter, errs.ErrStoreRead, bErr)
		}
		if b == nil {
			return nil, fmt.Errorf(
				"chương %d không trong phạm vi đại cương phân tầng: viết phải trước expand_arc mở rộng chuỗi hoặc append_volume thêm vào tập; nếu toàn sách đã hoàn thành hãy gọi save_foundation type=complete_book: %w",
				a.Chapter, errs.ErrToolPrecondition)
		}
		boundary = b
	}

	// 1. tảichươngnội dung chính
	content, wordCount, err := t.store.Drafts.LoadChapterContent(a.Chapter)
	if err != nil {
		return nil, fmt.Errorf("load chapter content: %w: %w", errs.ErrStoreRead, err)
	}
	if content == "" {
		return nil, fmt.Errorf("no content found for chapter %d: %w", a.Chapter, errs.ErrToolPrecondition)
	}

	now := time.Now().Format(time.RFC3339)
	pending := domain.PendingCommit{
		Chapter: a.Chapter,
		Stage: domain.CommitStageStarted,
		Summary: a.Summary,
		HookType: a.HookType,
		DominantStrand: a.DominantStrand,
		StartedAt: now,
		UpdatedAt: now,
	}
	if err := t.store.Signals.SavePendingCommit(pending); err != nil {
		return nil, fmt.Errorf("save pending commit: %w: %w", errs.ErrStoreWrite, err)
	}

	// 2. lưubản cuối
	if err := t.store.Drafts.SaveFinalChapter(a.Chapter, content); err != nil {
		return nil, fmt.Errorf("save final chapter: %w: %w", errs.ErrStoreWrite, err)
	}

	// 3. lưutóm tắt
	summary := domain.ChapterSummary{
		Chapter: a.Chapter,
		Summary: a.Summary,
		Characters: a.Characters,
		KeyEvents: a.KeyEvents,
	}
	if err := t.store.Summaries.SaveSummary(summary); err != nil {
		return nil, fmt.Errorf("save summary: %w: %w", errs.ErrStoreWrite, err)
	}

	// 4. cập nhậttrạng tháităng
	if len(a.TimelineEvents) > 0 {
		for i := range a.TimelineEvents {
			a.TimelineEvents[i].Chapter = a.Chapter
		}
		if err := t.store.World.AppendTimelineEvents(a.TimelineEvents); err != nil {
			return nil, fmt.Errorf("append timeline: %w: %w", errs.ErrStoreWrite, err)
		}
	}
	if len(a.ForeshadowUpdates) > 0 {
		if err := t.store.World.UpdateForeshadow(a.Chapter, a.ForeshadowUpdates); err != nil {
			return nil, fmt.Errorf("update foreshadow: %w: %w", errs.ErrStoreWrite, err)
		}
	}
	if len(a.RelationshipChanges) > 0 {
		for i := range a.RelationshipChanges {
			a.RelationshipChanges[i].Chapter = a.Chapter
		}
		if err := t.store.World.UpdateRelationships(a.RelationshipChanges); err != nil {
			return nil, fmt.Errorf("update relationships: %w: %w", errs.ErrStoreWrite, err)
		}
	}
	if len(a.StateChanges) > 0 {
		for i := range a.StateChanges {
			a.StateChanges[i].Chapter = a.Chapter
		}
		if err := t.store.World.AppendStateChanges(a.StateChanges); err != nil {
			return nil, fmt.Errorf("append state changes: %w: %w", errs.ErrStoreWrite, err)
		}
	}

	// 4b. 累加配角名册:本章xuất hiện非lõinhân vật进 cast_ledger，供 novel_context 召回.
	// thất bại时只 warn không阻断 commit — — 名册是thứ yếudữ liệu，可đi qua下一章 commit 自愈.
	if len(a.Characters) > 0 {
		coreNames := loadCoreCharacterNameSet(t.store)
		if err := t.store.Cast.MergeAppearances(a.Chapter, a.Characters, a.CastIntros, coreNames); err != nil {
			slog.Warn("配角名册累加thất bại，bỏ qua", "module", "commit", "chapter", a.Chapter, "err", err)
		}
	}

	pending.Stage = domain.CommitStageStateApplied
	pending.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := t.store.Signals.SavePendingCommit(pending); err != nil {
		return nil, fmt.Errorf("update pending commit stage: %w: %w", errs.ErrStoreWrite, err)
	}

	// 5. cập nhật tiến độ
	if err := t.store.Progress.MarkChapterComplete(a.Chapter, wordCount, a.HookType, a.DominantStrand); err != nil {
		return nil, fmt.Errorf("mark chapter complete: %w: %w", errs.ErrStoreWrite, err)
	}

	// 6. 判断是否cầnxem xét
	progress, err := t.store.Progress.Load()
	if err != nil {
		return nil, fmt.Errorf("load progress: %w: %w", errs.ErrStoreRead, err)
	}
	completedCount := 0
	if progress != nil {
		completedCount = len(progress.CompletedChapters)
	}

	// 6b. 长篇mô hìnhchuỗi/tậptín hiệu:boundary đã在入口tiên quyếtkiểm chứng，Layered 时bảo đảm非 nil
	var arcEnd, volumeEnd, needsExpansion, needsNewVolume bool
	var vol, arc, nextVol, nextArc int
	if progress != nil && progress.Layered && boundary != nil {
		arcEnd = boundary.IsArcEnd
		volumeEnd = boundary.IsVolumeEnd
		vol = boundary.Volume
		arc = boundary.Arc
		needsExpansion = boundary.NeedsExpansion
		needsNewVolume = boundary.NeedsNewVolume
		nextVol = boundary.NextVolume
		nextArc = boundary.NextArc
		_ = t.store.Progress.UpdateVolumeArc(vol, arc)
	}

	var reviewRequired bool
	var reviewReason string
	if progress != nil && progress.Layered {
		reviewRequired, reviewReason = domain.ShouldArcReview(arcEnd, volumeEnd, vol, arc)
	} else {
		reviewRequired, reviewReason = domain.ShouldReview(completedCount)
	}

	// 7. 构造cấu trúc化tín hiệu
	result := domain.CommitResult{
		Chapter: a.Chapter,
		Committed: true,
		WordCount: wordCount,
		NextChapter: a.Chapter + 1,
		ReviewRequired: reviewRequired,
		ReviewReason: reviewReason,
		HookType: a.HookType,
		DominantStrand: a.DominantStrand,
		Feedback: a.Feedback,
		ArcEnd: arcEnd,
		VolumeEnd: volumeEnd,
		Volume: vol,
		Arc: arc,
		NeedsExpansion: needsExpansion,
		NeedsNewVolume: needsNewVolume,
		NextVolume: nextVol,
		NextArc: nextArc,
	}

	// 8. hoàn thành态判定:非分层写完最sau一章 / 分层cuối cùngtập最sau一章 → MarkComplete
	if t.applyCompletion(&result, progress) {
		result.BookComplete = true
	}
	if p, _ := t.store.Progress.Load(); p != nil {
		result.Flow = string(p.Flow)
	}

	pending.Stage = domain.CommitStageProgressMarked
	pending.Result = &result
	pending.UpdatedAt = time.Now().Format(time.RFC3339)
	if err := t.store.Signals.SavePendingCommit(pending); err != nil {
		return nil, fmt.Errorf("update pending commit result: %w: %w", errs.ErrStoreWrite, err)
	}

	// 9. 清除tiến độtrong间trạng thái
	if err := t.store.Progress.ClearInProgress(); err != nil {
		return nil, fmt.Errorf("clear in-progress: %w: %w", errs.ErrStoreWrite, err)
	}
	if err := t.store.Signals.ClearPendingCommit(); err != nil {
		return nil, fmt.Errorf("clear pending commit: %w: %w", errs.ErrStoreWrite, err)
	}

	// 10. thêm vào checkpoint
	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(a.Chapter), "commit",
		fmt.Sprintf("chapters/%02d.md", a.Chapter),
	); err != nil {
		return nil, fmt.Errorf("checkpoint commit: %w: %w", errs.ErrStoreWrite, err)
	}

	// 11. 机械quy tắckiểm tra(仅返事实，không阻断)
	violations := t.checkRules(content, wordCount)
	return json.Marshal(commitOutput{CommitResult: result, RuleViolations: violations})
}

// checkRules 对chươngnội dung chính做机械kiểm tra:内置产品底线 Lint(机制残留，始终thực thi)
// + 用户quy tắc Check(rulesOpts 全空时 loader trả về空 layers，checker 返 nil).
func (t *CommitChapterTool) checkRules(text string, wordCount int) []rules.Violation {
	violations := rules.Lint(text)
	bundle := rules.Merge(rules.Load(t.rulesOpts))
	return append(violations, rules.Check(text, wordCount, bundle.Structured)...)
}

// executeRewriteCommit xử lý打磨/重写chươngnộp:覆盖bản cuốivớitóm tắt,cập nhật字数,drain hàng đợi.
// bỏ qua tất cả thêm vào trạng thái thế giới (timeline / foreshadow / relationship / state_changes) với phát hiện chuỗi biên giới，
// những điều này đã được áp dụng khi nộp chương gốc.
func (t *CommitChapterTool) executeRewriteCommit(
	chapter int,
	summary string,
	characters, keyEvents []string,
	hookType, dominantStrand string,
	progress *domain.Progress,
) (json.RawMessage, error) {
	// 1. tải打磨saunội dung chính
	content, wordCount, err := t.store.Drafts.LoadChapterContent(chapter)
	if err != nil {
		return nil, fmt.Errorf("rewrite: load chapter content: %w: %w", errs.ErrStoreRead, err)
	}
	if content == "" {
		return nil, fmt.Errorf("no content found for chapter %d: %w", chapter, errs.ErrToolPrecondition)
	}

	// 2. 硬kiểm chứng:drafts với现bản cuối完全giống → 判定为chưa真正打磨/重写(writer bỏ qua了 draft_chapter)
	// từ chối commit，cưỡng bức writer 先调 draft_chapter(mode=write) ghi新phiên bản.
	existingFinal, _ := t.store.Drafts.LoadChapterText(chapter)
	if existingFinal != "" && existingFinal == content {
		mode := "重写"
		if progress != nil && progress.Flow == domain.FlowPolishing {
			mode = "打磨"
		}
		return nil, fmt.Errorf("chương %d drafts với chapters nội dung hoàn toàn giống, chưa phát hiện đến thay đổi %s. Hãy gọi draft_chapter(mode=write, chapter=%d) ghi %s nội dung chính mới, rồi commit_chapter: %w",
			chapter, mode, chapter, mode, errs.ErrToolPrecondition)
	}

	// 3. 覆盖bản cuối
	if err := t.store.Drafts.SaveFinalChapter(chapter, content); err != nil {
		return nil, fmt.Errorf("rewrite: save final chapter: %w: %w", errs.ErrStoreWrite, err)
	}

	// 3. 覆盖tóm tắt
	if err := t.store.Summaries.SaveSummary(domain.ChapterSummary{
		Chapter: chapter,
		Summary: summary,
		Characters: characters,
		KeyEvents: keyEvents,
	}); err != nil {
		return nil, fmt.Errorf("rewrite: save summary: %w: %w", errs.ErrStoreWrite, err)
	}

	// 4. cập nhật字数(MarkChapterComplete 对đãhoàn thànhchương是幂等:replaces word count, slice.Contains 防止lặp lại入队)
	if err := t.store.Progress.MarkChapterComplete(chapter, wordCount, hookType, dominantStrand); err != nil {
		return nil, fmt.Errorf("rewrite: update word count: %w: %w", errs.ErrStoreWrite, err)
	}

	// 5. Drain 待xử lýhàng đợi;hàng đợi空时 CompleteRewrite 会tự động把 flow 切回 writing
	if err := t.store.Progress.CompleteRewrite(chapter); err != nil {
		return nil, fmt.Errorf("rewrite: complete rewrite: %w: %w", errs.ErrStoreWrite, err)
	}

	// 6. Checkpoint
	if _, err := t.store.Checkpoints.AppendArtifact(
		domain.ChapterScope(chapter), "commit",
		fmt.Sprintf("chapters/%02d.md", chapter),
	); err != nil {
		return nil, fmt.Errorf("rewrite: checkpoint commit: %w: %w", errs.ErrStoreWrite, err)
	}

	// 7. đọc drain sau Progress ảnh chụp nhanh，作为事实trả về
	mode := "rewrite"
	if progress.Flow == domain.FlowPolishing {
		mode = "polish"
	}
	latest, _ := t.store.Progress.Load()
	remaining := []int{}
	nextChapter := chapter + 1
	flow := string(domain.FlowWriting)
	if latest != nil {
		remaining = append(remaining, latest.PendingRewrites...)
		nextChapter = latest.NextChapter()
		flow = string(latest.Flow)
	}
	drained := len(remaining) == 0

	// hàng đợixóa sạchsau再判完结:返工nộpkhông经过主đường dẫn applyCompletion，完结只能在此kích hoạt.
	// - 分层 + chiều thuận写作:用chất lượng级 layeredBookComplete(要求线索收束)，chưa满足让位kiến trúc师.
	// - 分层 + reopen 返工(ReopenedFromComplete):返工只改đã有章,không增减cấu trúc，按cấu trúcđầy đủ
	// 即重新完结 — — 若因返工扰动了某条线索就卡在 writing，终tập末会落到vượt biêntiếp viết死vòng lặp.
	// - 非分层:写满 TotalChapters 即完结(返工không增减章数，原本就满).
	bookComplete := false
	if drained && latest != nil {
		reComplete := false
		switch {
		case latest.Layered && latest.ReopenedFromComplete:
			reComplete = t.layeredStructurallyComplete(latest)
		case latest.Layered:
			reComplete = t.layeredBookComplete(latest)
		default:
			reComplete = latest.TotalChapters > 0 && len(latest.CompletedChapters) >= latest.TotalChapters
		}
		if reComplete {
			if cerr := t.store.Progress.MarkComplete(); cerr == nil {
				bookComplete = true
				if p, _ := t.store.Progress.Load(); p != nil {
					flow = string(p.Flow)
				}
			}
		}
	}

	// 同主đường dẫn:rewrite/polish 也做机械kiểm tra并附 rule_violations
	violations := t.checkRules(content, wordCount)
	return json.Marshal(map[string]any{
		"chapter": chapter,
		"rewritten": true,
		"mode": mode,
		"word_count": wordCount,
		"remaining_queue": remaining,
		"queue_drained": drained,
		"next_chapter": nextChapter,
		"flow": flow,
		"book_complete": bookComplete,
		"rule_violations": violations,
	})
}

// buildSkipResult 为"chươngđãhoàn thànhlặp lạinộp"构造với正常 commit căn事实trả về.
// điều phối者 dựa vào đó ra quyết định tiếp theo (phát writer/editor/architect), mà không vì nhận được gợi ý prose mà ảo giác.
func (t *CommitChapterTool) buildSkipResult(chapter int, progress *domain.Progress) (json.RawMessage, error) {
	_, wordCount, _ := t.store.Drafts.LoadChapterContent(chapter)

	result := domain.CommitResult{
		Chapter: chapter,
		Committed: true,
		WordCount: wordCount,
		NextChapter: chapter + 1,
	}

	if progress != nil && progress.Layered {
		if boundary, _ := t.store.Outline.CheckArcBoundary(chapter); boundary != nil {
			result.ArcEnd = boundary.IsArcEnd
			result.VolumeEnd = boundary.IsVolumeEnd
			result.Volume = boundary.Volume
			result.Arc = boundary.Arc
			result.NeedsExpansion = boundary.NeedsExpansion
			result.NeedsNewVolume = boundary.NeedsNewVolume
			result.NextVolume = boundary.NextVolume
			result.NextArc = boundary.NextArc
		}
		result.ReviewRequired, result.ReviewReason = domain.ShouldArcReview(result.ArcEnd, result.VolumeEnd, result.Volume, result.Arc)
	} else if progress != nil {
		result.ReviewRequired, result.ReviewReason = domain.ShouldReview(len(progress.CompletedChapters))
	}

	if progress != nil {
		if progress.Phase == domain.PhaseComplete {
			result.BookComplete = true
		}
		result.Flow = string(progress.Flow)
	}

	return json.Marshal(result)
}

// loadCoreCharacterNameSet tải characters.json trongđã有nhân vật名tập hợp(含tên khác).
// 用作 cast_ledger "đã知lõi"lọc集 — — lõinhân vậtkhông进thứ yếu名册.
// tảithất bại时trả về nil(merge 时所有 characters 都进 ledger，可接受).
func loadCoreCharacterNameSet(s *store.Store) map[string]bool {
	chars, err := s.Characters.Load()
	if err != nil || len(chars) == 0 {
		return nil
	}
	set := make(map[string]bool, len(chars)*2)
	for _, c := range chars {
		if c.Name != "" {
			set[c.Name] = true
		}
		for _, alias := range c.Aliases {
			if alias != "" {
				set[alias] = true
			}
		}
	}
	return set
}

// applyCompletion 判断本次 commit 是否使全书完结，若是则 MarkComplete 并trả về true.
// - 非分层:写完thỏa thuận总章数即完结.
// - 分层:kiến trúc师rõ save_foundation type=complete_book 是主đường dẫn;这里再加一道
// 确定性phòng hờ — — 当全书đã客观满足完结điều kiện(见 layeredBookComplete)时tự động收尾.
// 防止model在điểm cuối既không append_volume 也không complete_book，导致"写手裸跑vượt biênchương →
// vượt biên守卫chặn → 反复thử lại" livelock(凡骨ch204..347 案例根因).
func (t *CommitChapterTool) applyCompletion(result *domain.CommitResult, progress *domain.Progress) bool {
	if progress == nil {
		return false
	}
	if progress.Layered {
		if t.layeredBookComplete(progress) {
			_ = t.store.Progress.MarkComplete()
			return true
		}
		return false
	}
	if progress.TotalChapters > 0 && result.NextChapter > progress.TotalChapters {
		_ = t.store.Progress.MarkComplete()
		return true
	}
	return false
}

// layeredStructurallyComplete 判定分层长篇是否"cấu trúc上写完":返工hàng đợi空 + không có骨架chuỗi待mở
// + 所有đãmởchương都đã写.这是确定性终态事实，không含tiềm ẩn/长线等语义判断 — — 用作"防终态
// 死vòng lặp"an toàn网(返工排空sau据此重新完结).
func (t *CommitChapterTool) layeredStructurallyComplete(progress *domain.Progress) bool {
	// 1. 返工hàng đợiphảixóa sạch
	if len(progress.PendingRewrites) > 0 {
		return false
	}
	volumes, err := t.store.Outline.LoadLayeredOutline()
	if err != nil || len(volumes) == 0 {
		return false
	}
	// 2. không能还有骨架chuỗi待mở(kế hoạch内仍有内容要写)
	for i := range volumes {
		for j := range volumes[i].Arcs {
			if !volumes[i].Arcs[j].IsExpanded() {
				return false
			}
		}
	}
	// 3. đãmởchươngphảitoàn bộ写完
	expanded := len(domain.FlattenOutline(volumes))
	return expanded > 0 && len(progress.CompletedChapters) >= expanded
}

// layeredBookComplete 用客观事实判断分层长篇是否真正写完，đối chiếu architect-long.md 完结判定
// 清单里可量化几项 + cấu trúc性事实.cấu trúcđầy đủ之上再要求tiềm ẩn归零,长线收束 — — 任一không满足都
// 让位给kiến trúc师tiếp expand_arc / append_volume，绝không抢在nên事没写完时收尾.không có compass 时保守
// 判为chưa完结.这是chiều thuận写作"chất lượng级"完结判定，比 layeredStructurallyComplete 更严.
func (t *CommitChapterTool) layeredBookComplete(progress *domain.Progress) bool {
	if !t.layeredStructurallyComplete(progress) {
		return false
	}
	// 4. hoạt độngtiềm ẩnphải归零(cam kếtđã兑现)
	if active, aerr := t.store.World.LoadActiveForeshadow(); aerr != nil || len(active) > 0 {
		return false
	}
	// 5. hướng dẫn针hoạt động长线phải收束(không có compass / 长线chưa清都交回kiến trúc师裁定)
	compass, cerr := t.store.Outline.LoadCompass()
	if cerr != nil || compass == nil || len(compass.OpenThreads) > 0 {
		return false
	}
	return true
}
