package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/voocel/agentcore/schema"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/rules"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// References Tài liệu tham khảo được nhúng.
type References struct {
	// V0
	ChapterGuide      string
	HookTechniques    string
	QualityChecklist  string
	OutlineTemplate   string
	CharacterTemplate string
	ChapterTemplate   string
	// V1
	Consistency      string
	ContentExpansion string
	DialogueWriting  string
	// V2
	StyleReference   string // Tham khảo bổ sung phong cách (có thể để trống)
	LongformPlanning string // Tham khảo quy hoạch trường thiên phổ thông
	Differentiation  string // Tham khảo thiết kế khác biệt hóa phổ thông
	ArcTemplates     string // Mẫu chuỗi đề tài (tải theo style, có thể để trống)
	AntiAITone       string // Cơ sở tiêu chí khử giọng AI (writer/editor dùng chung, tiêm toàn bộ)
}

// ContextTool Lắp ráp ngữ cảnh cần thiết cho chuong hiện tại.
type ContextTool struct {
	store     *store.Store
	refs      References
	style     string
	rulesOpts rules.LoadOptions
}

// NewContextTool Tạo công cụ ngữ cảnh. rulesOpts kiểm soát nguồn tải user_rules;
// LoadOptions trống vẫn an toàn, loader sẽ bỏ qua tất cả nguồn chưa cấu hình, user_rules tiêm Bundle trống.
func NewContextTool(store *store.Store, refs References, style string, rulesOpts rules.LoadOptions) *ContextTool {
	return &ContextTool{store: store, refs: refs, style: style, rulesOpts: rulesOpts}
}

func (t *ContextTool) Name() string { return "novel_context" }
func (t *ContextTool) Description() string {
	return "Lấy trạng thái hiện tại và ngữ cảnh sáng tác của tiểu thuyết." +
		"Không truyền chuong: trả về progress_status (phase/flow/next_chapter/pending_rewrites v.v.) + bối cảnh cơ bản, dùng để xác định bước tiếp theo cần làm gì." +
		"Truyền chuong=N: thêm trả về tóm tắt tiền tình, tiem an, trạng thái nhan vat, quy tắc phong cách v.v. của chuong đó"
}
func (t *ContextTool) Label() string { return "Tải ngữ cảnh" }

// Công cụ chỉ đọc, có thể được điều phối đồng thời.
func (t *ContextTool) ReadOnly(_ json.RawMessage) bool        { return true }
func (t *ContextTool) ConcurrencySafe(_ json.RawMessage) bool { return true }

func (t *ContextTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("Số chuong. Không truyền thì trả về trạng thái tiến độ và bối cảnh cơ bản (Coordinator dùng để xác định bước tiếp); truyền vào thì thêm trả về ngữ cảnh sáng tác của chương đó (Writer dùng)")),
	)
}

func (t *ContextTool) Execute(_ context.Context, args json.RawMessage) (json.RawMessage, error) {
	var a struct {
		Chapter int `json:"chapter"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return nil, fmt.Errorf("invalid args: %w", err)
	}

	result := make(map[string]any)
	var warnings []string
	seenWarnings := make(map[string]struct{})
	warn := func(scope string, err error) {
		if err == nil || os.IsNotExist(err) {
			return
		}
		msg := fmt.Sprintf("%s đọc thất bại: %v", scope, err)
		if _, ok := seenWarnings[msg]; ok {
			return
		}
		seenWarnings[msg] = struct{}{}
		warnings = append(warnings, msg)
	}

	if a.Chapter > 0 {
		// Writer đường: tải toàn bộ dữ liệu cơ bản + ngữ cảnh chuong
		t.buildBaseContext(result, warn)
		seed := newChapterContextEnvelope()
		state := t.prepareChapterContext(a.Chapter, &seed, warn)
		seed.apply(result)
		t.buildChapterContext(result, state, warn)
		// Ghi chú ngữ nghĩa dữ liệu (chữa lặp nhắc lại): episodic là ghi chú đã ghi vào chính văn, không phải tài liệu chờ viết.
		// Chỉ treo trong container, không vào mirror tầng trên cùng.
		if epi, ok := result["episodic_memory"].(map[string]any); ok && len(epi) > 0 {
			epi["_usage"] = "Container này là ghi chú sự kiện đã ghi vào chính văn (dùng để đối chiếu nhất quán và sự nối tiếp); sao chép nguyên văn nội dung này vào chính văn chuong mới thuộc lỗi lặp lại"
		}
	} else {
		// Coordinator/Architect đường: chỉ trả về trạng thái + dữ liệu cấu trúc, không tải toàn bộ nguyên văn
		t.buildProgressStatus(result)
		t.buildArchitectContext(result, warn)
	}

	// Tiêm working_memory.user_rules(đường canonical). Architect đường vốn không có working_memory,
	// do buildUserRules tạo mới container chỉ chứa user_rules khi cần. rulesOpts trống thì Bundle là đối tượng trống,
	// nhưng vẫn xuất, tránh LLM thấy user_rules=null đi nhánh bất thường.
	if a.Chapter > 0 {
		t.buildSimulationProfile(result, "working_memory", warn)
	} else {
		t.buildSimulationProfile(result, "planning_memory", warn)
	}

	t.buildUserRules(result)
	t.buildUserDirectives(result, warn)

	if len(warnings) > 0 {
		result["_warnings"] = warnings
	}

	// Ngân sách ưu tiên: khi tổng kích thước vượt ngưỡng tự động cắt bớt dữ liệu ưu tiên thấp
	if a.Chapter > 0 {
		trimByBudget(result, 100*1024) // Writer: 100KB
	} else {
		trimByBudget(result, 60*1024) // Coordinator/Architect: 60KB
	}

	result["_loading_summary"] = buildLoadingSummary(result, a.Chapter)
	return json.Marshal(result)
}

// buildLoadingSummary Thống kê lượng dữ liệu từ result đã lắp ráp, tạo tóm tắt một dòng dễ đọc.
func buildLoadingSummary(result map[string]any, chapter int) string {
	var parts []string

	if chapter > 0 {
		parts = append(parts, fmt.Sprintf("ch=%d", chapter))
	} else {
		parts = append(parts, "architect")
	}
	if tier, ok := result["planning_tier"].(domain.PlanningTier); ok && tier != "" {
		parts = append(parts, fmt.Sprintf("tier=%s", tier))
	}

	// Vị trí tap chuoi
	if pos, ok := result["position"].(map[string]any); ok {
		parts = append(parts, fmt.Sprintf("V%dA%d", pos["volume"], pos["arc"]))
	}

	var items []string
	countSlice := func(key string) int {
		if v, ok := result[key]; ok {
			if s, ok := v.([]domain.Character); ok {
				return len(s)
			}
			// Phản chiếu slice phổ thông
			return sliceLen(v)
		}
		return 0
	}

	// Nhan vat
	if n := countSlice("character_snapshots"); n > 0 {
		items = append(items, fmt.Sprintf("nhan_vat:%d(snapshot)", n))
	} else if n := countSlice("characters"); n > 0 {
		items = append(items, fmt.Sprintf("nhan_vat:%d", n))
	}

	if working, ok := result["working_memory"].(map[string]any); ok && len(working) > 0 {
		items = append(items, fmt.Sprintf("ky_nuc_lam_viec:%d", len(working)))
	}
	if episodic, ok := result["episodic_memory"].(map[string]any); ok && len(episodic) > 0 {
		items = append(items, fmt.Sprintf("ky_nuc_cot_truyen:%d", len(episodic)))
	}
	if planning, ok := result["planning_memory"].(map[string]any); ok && len(planning) > 0 {
		items = append(items, fmt.Sprintf("ky_nuc_quy_hoach:%d", len(planning)))
	}
	if foundation, ok := result["foundation_memory"].(map[string]any); ok && len(foundation) > 0 {
		items = append(items, fmt.Sprintf("ky_nuc_co_ban:%d", len(foundation)))
	}

	// Tóm tắt phân tầng
	if n := countSlice("volume_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("tom_tat_tap:%d", n))
	}
	if n := countSlice("arc_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("tom_tat_chuoi:%d", n))
	}
	if n := countSlice("recent_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("tom_tat_chuong:%d", n))
	}

	// Dai cuong phân tầng
	if n := countSlice("layered_outline"); n > 0 {
		items = append(items, fmt.Sprintf("dai_cuong_phan_tang:%dtap", n))
	}

	// Dữ liệu trạng thái
	if n := countSlice("timeline"); n > 0 {
		items = append(items, fmt.Sprintf("thoi_gian:%d", n))
	}
	if n := countSlice("foreshadow_ledger"); n > 0 {
		items = append(items, fmt.Sprintf("tiem_an:%d", n))
	}
	if n := countSlice("relationship_state"); n > 0 {
		items = append(items, fmt.Sprintf("quan_he:%d", n))
	}
	if n := countSlice("recent_state_changes"); n > 0 {
		items = append(items, fmt.Sprintf("trang_thai_bien_doi:%d", n))
	}
	if _, ok := result["previous_tail"]; ok {
		items = append(items, "cuoi_chuong_truoc:ok")
	}
	if _, ok := result["style_rules"]; ok {
		items = append(items, "quy_tac_phong_cach:ok")
	}
	if n := sliceLen(result["related_chapters"]); n > 0 {
		items = append(items, fmt.Sprintf("chuonglienquan:%d", n))
	}
	if selected, ok := result["selected_memory"].(map[string]any); ok && len(selected) > 0 {
		if n := sliceLen(selected["story_threads"]); n > 0 {
			items = append(items, fmt.Sprintf("trieu_hoi_tuyen_so:%d", n))
		}
		if n := sliceLen(selected["review_lessons"]); n > 0 {
			items = append(items, fmt.Sprintf("trieu_hoi_xem_xet:%d", n))
		}
	}

	// Tài liệu tham khảo
	if refs, ok := result["references"].(map[string]string); ok && len(refs) > 0 {
		items = append(items, fmt.Sprintf("tham_khao:%dmuc", len(refs)))
	}
	if pack, ok := result["reference_pack"].(map[string]any); ok && len(pack) > 0 {
		items = append(items, fmt.Sprintf("goi_tham_khao:%d", len(pack)))
	}
	if _, ok := result["memory_policy"]; ok {
		items = append(items, "chien_luoc_ky_nuc:ok")
	}
	if _, ok := result["simulation_profile"]; ok {
		items = append(items, "phong_cach_sa_chep:ok")
	}
	if warnings, ok := result["_warnings"].([]string); ok && len(warnings) > 0 {
		items = append(items, fmt.Sprintf("canh_bao:%d", len(warnings)))
	}
	if trimmed, ok := result["_trimmed"].([]string); ok && len(trimmed) > 0 {
		items = append(items, fmt.Sprintf("cat_bot:%s", strings.Join(trimmed, ",")))
	}

	if len(items) > 0 {
		parts = append(parts, strings.Join(items, " "))
	}
	return strings.Join(parts, " | ")
}

// sliceLen lay do dai slice tu kieu any.
func sliceLen(v any) int {
	switch s := v.(type) {
	case []domain.ChapterSummary:
		return len(s)
	case []domain.ArcSummary:
		return len(s)
	case []domain.VolumeSummary:
		return len(s)
	case []domain.CharacterSnapshot:
		return len(s)
	case []domain.TimelineEvent:
		return len(s)
	case []domain.ForeshadowEntry:
		return len(s)
	case []domain.RelationshipEntry:
		return len(s)
	case []domain.StateChange:
		return len(s)
	case []domain.VolumeOutline:
		return len(s)
	case []domain.Character:
		return len(s)
	case []domain.RelatedChapter:
		return len(s)
	case []domain.RecallItem:
		return len(s)
	default:
		return 0
	}
}

// loadFilteredCharacters loc nhan vat theo Tier va xuat hien trong chuong.
// core/important luon tra ve; secondary/decorative chi tra ve khi duoc nhac den trong dai cuong chuong hien tai.
func (t *ContextTool) loadFilteredCharacters(result map[string]any, chapter int, warn func(string, error)) {
	chars, err := t.store.Characters.Load()
	if err != nil {
		warn("characters", err)
		return
	}
	if len(chars) == 0 {
		return
	}

	// lay mo ta canh cua dai cuong chuong hien tai, dung de khop nhan vat phu
	entry, err := t.store.Outline.GetChapterOutline(chapter)
	if err != nil {
		warn("current_chapter_outline", err)
		result["characters"] = chars
		return
	}
	sceneText := strings.Join(entry.Scenes, " ") + " " + entry.CoreEvent + " " + entry.Title

	var filtered []domain.Character
	for _, c := range chars {
		switch c.Tier {
		case "secondary", "decorative":
			if matchCharacter(sceneText, c) {
				filtered = append(filtered, c)
			}
		default: // core, important, hoac chua cai dat
			filtered = append(filtered, c)
		}
	}
	result["characters"] = filtered
}

// matchCharacter kiem tra van ban canh co chua ten chinh hoac bat ky bi danh nao cua nhan vat khong.
func matchCharacter(text string, c domain.Character) bool {
	if strings.Contains(text, c.Name) {
		return true
	}
	for _, alias := range c.Aliases {
		if strings.Contains(text, alias) {
			return true
		}
	}
	return false
}

// loadLayeredSummaries tai tom tat phan tang: tom tat tap + tom tat cung trong tap hien tai + tom tat chuong trong cung.
func (t *ContextTool) loadLayeredSummaries(result map[string]any, chapter, summaryWindow int, warn func(string, error)) {
	vol, arc, err := t.store.Outline.LocateChapter(chapter)
	if err != nil {
		warn("layered_outline_position", err)
		// quay lai che do phang
		if summaries, err := t.store.Summaries.LoadRecentSummaries(chapter, summaryWindow); err == nil && len(summaries) > 0 {
			result["recent_summaries"] = summaries
		} else {
			warn("recent_summaries", err)
		}
		return
	}

	// 1. Tom tat tap cua cac tap da hoan thanh
	if volSummaries, err := t.store.Summaries.LoadAllVolumeSummaries(); err == nil && len(volSummaries) > 0 {
		result["volume_summaries"] = volSummaries
	} else {
		warn("volume_summaries", err)
	}

	// 2. Tom tat cung cua cac cung da hoan thanh trong tap hien tai (khong tinh cung hien tai)
	if arcSummaries, err := t.store.Summaries.LoadArcSummaries(vol); err == nil && len(arcSummaries) > 0 {
		var prior []domain.ArcSummary
		for _, s := range arcSummaries {
			if s.Arc < arc {
				prior = append(prior, s)
			}
		}
		if len(prior) > 0 {
			result["arc_summaries"] = prior
		}
	} else {
		warn("arc_summaries", err)
	}

	// 3. Tom tat chuong cua N chuong gan nhat trong cung hien tai
	if summaries, err := t.store.Summaries.LoadRecentSummaries(chapter, summaryWindow); err == nil && len(summaries) > 0 {
		result["recent_summaries"] = summaries
	} else {
		warn("recent_summaries", err)
	}
}

// loadLayeredCharacters Tai nhan vat trong che do Layered: uu tien dung anh nhanh gan nhat, quay lai thiet lap goc + loc Tier.
func (t *ContextTool) loadLayeredCharacters(result map[string]any, chapter int, warn func(string, error)) {
	snapshots, err := t.store.Characters.LoadLatestSnapshots()
	if err == nil && len(snapshots) > 0 {
		result["character_snapshots"] = snapshots
		// đồng thời giữ lại trong thiết lập gốc các core/important nhân vật(ảnh chụp có thể không chứa nhân vật mới xuất hiện)
		t.loadFilteredCharacters(result, chapter, warn)
		return
	}
	warn("character_snapshots", err)
	// khi không có ảnh chụp thì quay về thiết lập gốc
	t.loadFilteredCharacters(result, chapter, warn)
}

// writerReferences trả về tài liệu tham khảo viết. Chương 1 trả về toàn bộ, các chương sau cắt giảm mẫu không còn cần.
func (t *ContextTool) writerReferences(chapter int) map[string]string {
	refs := map[string]string{}
	add := func(k, v string) {
		if v != "" {
			refs[k] = v
		}
	}
	// Tải dần dần: luôn giữ lại tài liệu tham khảo cốt lõi, 3 chương đầu tải thêm hướng dẫn viết đầy đủ
	add("consistency", t.refs.Consistency)
	add("hook_techniques", t.refs.HookTechniques)
	add("quality_checklist", t.refs.QualityChecklist)
	add("anti_ai_tone", t.refs.AntiAITone) // tiêu chí loại bỏ giọng AI chèn toàn trình, không cắt giảm theo chương
	if chapter <= 3 {
		add("chapter_guide", t.refs.ChapterGuide)
		add("dialogue_writing", t.refs.DialogueWriting)
		add("style_reference", t.refs.StyleReference)
	}

	// Tài liệu tham khảo bổ sung chỉ tải cho chương đầu
	if chapter <= 1 {
		add("chapter_template", t.refs.ChapterTemplate)
		add("content_expansion", t.refs.ContentExpansion)
	}
	return refs
}

func (t *ContextTool) architectReferences() map[string]string {
	refs := map[string]string{}
	add := func(k, v string) {
		if v != "" {
			refs[k] = v
		}
	}
	add("outline_template", t.refs.OutlineTemplate)
	add("character_template", t.refs.CharacterTemplate)
	add("longform_planning", t.refs.LongformPlanning)
	add("differentiation", t.refs.Differentiation)
	add("style_reference", t.refs.StyleReference)
	add("arc_templates", t.refs.ArcTemplates)
	add("anti_ai_tone", t.refs.AntiAITone) // architect đại cương loại bỏ giọng AI; cũng dự phòng editor đi đường dẫn Chapter=0
	return refs
}

// foundationStatus kiểm tra tính đầy đủ của thiết lập cơ bản, trả về danh sách mục thiếu.
// Dùng chung logic xác định store.FoundationMissing với công cụ save_foundation, đảm bảo LLM từ
// novel_context nhìn thấy ready/missing và save_foundation trả về foundation_ready
// luôn nhất quán (chi tiết như mục cần thiết compass trường thiên không trôi dạt).
func (t *ContextTool) foundationStatus() map[string]any {
	missing := t.store.FoundationMissing()
	status := map[string]any{"ready": len(missing) == 0}
	if len(missing) > 0 {
		status["missing"] = missing
	}
	return status
}

// ContextSummary trả về tóm tắt ngắn gọn trạng thái hiện tại (dành cho nhật ký).
func (t *ContextTool) ContextSummary() string {
	var parts []string
	if p, _ := t.store.Outline.LoadPremise(); p != "" {
		parts = append(parts, "premise:ok")
	}
	if o, _ := t.store.Outline.LoadOutline(); o != nil {
		parts = append(parts, fmt.Sprintf("outline:%d chapters", len(o)))
	}
	if c, _ := t.store.Characters.Load(); c != nil {
		parts = append(parts, fmt.Sprintf("characters:%d", len(c)))
	}
	if len(parts) == 0 {
		return "empty"
	}
	return strings.Join(parts, ", ")
}

// trimByBudget cắt giảm result theo ưu tiên, để tổng kích thước JSON không vượt quá budget byte.
// ưu tiên (từ thấp đến cao): references < voice_samples < style_anchors < previous_tail < timeline
//
//	< recent_state_changes < foreshadow_ledger < relationship_state < còn lại (không cắt giảm)
//
// Key bị cắt giảm sẽ ghi vào result["_trimmed"] dành cho nhật ký khắc phục sự cố.
func trimByBudget(result map[string]any, budget int) {
	// đo kích thước hiện tại trước
	data, err := json.Marshal(result)
	if err != nil || len(data) <= budget {
		return
	}

	// Liệt kê key có thể cắt giảm theo ưu tiên từ thấp đến cao
	trimOrder := []string{
		"references",
		"voice_samples",
		"style_anchors",
		"style_rules",
		"style_stats",
		"previous_tail",
		"timeline",
		"recent_state_changes",
		"foreshadow_ledger",
		"relationship_state",
	}

	var trimmed []string
	for _, key := range trimOrder {
		if _, ok := result[key]; !ok {
			continue
		}
		deleteContextKey(result, key)
		trimmed = append(trimmed, key)
		data, err = json.Marshal(result)
		if err != nil || len(data) <= budget {
			break
		}
	}
	if len(trimmed) > 0 {
		result["_trimmed"] = trimmed
	}
}

func deleteContextKey(result map[string]any, key string) {
	delete(result, key)
	for _, containerKey := range []string{
		"working_memory",
		"episodic_memory",
		"planning_memory",
		"foundation_memory",
		"reference_pack",
	} {
		section, ok := result[containerKey].(map[string]any)
		if !ok {
			continue
		}
		delete(section, key)
	}
}

// buildRelatedChapters dựa trên dữ liệu cấu trúc truy ngược chương lịch sử liên quan chương hiện tại.
// Đề xuất từ bốn chiều: tiềm ẩn, xuất hiện nhân vật, thay đổi trạng thái, quan hệ, loại bỏ trùng lặp rồi trả về tối đa 5 mục.
// tất cả dữ liệu truyền qua tham số, không làm thêm IO.
func (t *ContextTool) buildRelatedChapters(
	chapter int,
	entry *domain.OutlineEntry,
	foreshadow []domain.ForeshadowEntry,
	relationships []domain.RelationshipEntry,
	stateChanges []domain.StateChange,
) []domain.RelatedChapter {
	const recentWindow = 10
	const maxResults = 5

	seen := make(map[int]struct{})
	var results []domain.RelatedChapter
	add := func(ch int, reason string) {
		if ch <= 0 || ch >= chapter {
			return
		}
		// Vài chương gần nhất quá gần, không đề xuất
		if ch > chapter-recentWindow {
			return
		}
		if _, ok := seen[ch]; ok {
			return
		}
		seen[ch] = struct{}{}
		results = append(results, domain.RelatedChapter{Chapter: ch, Reason: reason})
	}

	// Nối văn bản đại cương dùng cho khớp từ khóa
	outlineText := entry.Title + " " + entry.CoreEvent
	for _, s := range entry.Scenes {
		outlineText += " " + s
	}

	// 1. Truy ngược tiềm ẩn: mô tả tiềm ẩn đang hoạt động có liên quan đến đại cương chương hiện tại không
	for _, f := range foreshadow {
		if strings.Contains(outlineText, f.ID) || containsAny(outlineText, strings.Fields(f.Description)) {
			add(f.PlantedAt, fmt.Sprintf("tiềm ẩn %s(%s) chương gieo", f.ID, truncateRunes(f.Description, 15)))
		}
		if len(results) >= maxResults {
			break
		}
	}

	// 2. Truy ngược xuất hiện nhân vật: duyệt một lần hàng loạt, IO từ O(số nhân vật × số chương) giảm xuống O(số chương)
	chars, _ := t.store.Characters.Load()
	outlineChars := matchOutlineCharacters(outlineText, chars)
	if len(outlineChars) > 0 {
		appearances := t.store.Summaries.FindCharacterAppearances(outlineChars, chapter, recentWindow)
		for _, name := range outlineChars {
			if len(results) >= maxResults {
				break
			}
			if ch, ok := appearances[name]; ok {
				add(ch, fmt.Sprintf("nhân vật '%s' chương xuất hiện cuối", name))
			}
		}
	}

	// 3. truy ngược thay đổi trạng thái:thao tác trên slice đã tải, không IO
	for _, name := range outlineChars {
		if len(results) >= maxResults {
			break
		}
		ch := findLastStateChange(stateChanges, name, chapter)
		if ch > 0 && ch <= chapter-recentWindow {
			add(ch, fmt.Sprintf("'%s' chương thay đổi trạng thái", name))
		}
	}

	// 4. truy ngược quan hệ: thay đổi cuối cùng quan hệ giữa cặp nhân vật liên quan chương hiện tại
	if len(relationships) > 0 && len(outlineChars) >= 2 {
		charSet := make(map[string]struct{}, len(outlineChars))
		for _, c := range outlineChars {
			charSet[c] = struct{}{}
		}
		for _, r := range relationships {
			if len(results) >= maxResults {
				break
			}
			_, aIn := charSet[r.CharacterA]
			_, bIn := charSet[r.CharacterB]
			if aIn && bIn {
				add(r.Chapter, fmt.Sprintf("%s-%s thay đổi quan hệ", r.CharacterA, r.CharacterB))
			}
		}
	}

	return results
}

// findLastStateChange Tìm số chương thay đổi gần nhất của thực thể trong danh sách trạng thái đã tải.
func findLastStateChange(changes []domain.StateChange, entity string, currentChapter int) int {
	for i := len(changes) - 1; i >= 0; i-- {
		if changes[i].Entity == entity && changes[i].Chapter < currentChapter {
			return changes[i].Chapter
		}
	}
	return 0
}

// matchOutlineCharacters Khớp tên nhân vật xuất hiện từ văn bản đại cương.
func matchOutlineCharacters(text string, chars []domain.Character) []string {
	var matched []string
	for _, c := range chars {
		if strings.Contains(text, c.Name) {
			matched = append(matched, c.Name)
			continue
		}
		for _, alias := range c.Aliases {
			if strings.Contains(text, alias) {
				matched = append(matched, c.Name)
				break
			}
		}
	}
	return matched
}

// containsAny Kiểm tra text có chứa bất kỳ từ nào trong words (ít nhất 2 ký tự mới khớp, tránh nhiễu âm).
func containsAny(text string, words []string) bool {
	for _, w := range words {
		if len([]rune(w)) >= 2 && strings.Contains(text, w) {
			return true
		}
	}
	return false
}

func (t *ContextTool) selectStoryThreads(state contextBuildState) []domain.RecallItem {
	if state.currentEntry == nil {
		return nil
	}
	if len(state.foreshadow) < storyThreadRecallThreshold {
		return nil
	}

	const maxThreads = 5
	var items []domain.RecallItem
	seen := make(map[string]struct{})
	picked := make(map[string]struct{}) // ID tiem an đã chọn, dùng để điền bổ sung theo tuổi và khử trùng
	add := func(item domain.RecallItem) {
		key := item.Kind + "|" + item.Key + "|" + item.Summary
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		picked[item.Key] = struct{}{}
		items = append(items, item)
	}

	// 1. Gọi lại liên quan: tiem an trùng với từ focus của chương hiện tại.
	focusTerms := recallFocusTerms(state.currentEntry, state.chapterPlan)
	focusText := strings.Join(focusTerms, " ")
	for _, entry := range state.foreshadow {
		if !matchesRecallTerms(entry.ID+" "+entry.Description, focusTerms) && !strings.Contains(focusText, entry.ID) {
			continue
		}
		add(domain.RecallItem{
			Kind:    "story_thread",
			Key:     entry.ID,
			Chapter: entry.PlantedAt,
			Reason:  "chương hiện tại có thể cần nối tiếp tiềm ẩn có sẵn",
			Summary: fmt.Sprintf(“Tiềm ẩn \”%s\” gieo ở chương %d: %s”, entry.ID, entry.PlantedAt, truncateRunes(entry.Description, 30)),
		})
		if len(items) >= maxThreads {
			return items
		}
	}

	// 2. Điền bổ sung theo tuổi: tiem an không liên quan chương hiện tại nhưng lâu chưa thu hồi (cũ nhất ưu tiên), lấp đầy chỗ còn lại.
	//    Lấp vùng mù tự nhiên của gọi lại liên quan — cái móc đơn lẻ quá lâu, nhưng lại không khớp từ khóa ở chương này.
	for _, entry := range agingForeshadow(state.foreshadow, state.chapter, picked) {
		add(domain.RecallItem{
			Kind:    "story_thread",
			Key:     entry.ID,
			Chapter: entry.PlantedAt,
			Reason:  "tiềm ẩn lâu chưa thu hồi, chú ý đẩy tiến hoặc thu hồi kịp thời",
			Summary: fmt.Sprintf(“Tiềm ẩn \”%s\” gieo ở chương %d, đã %d chương chưa thu hồi: %s”, entry.ID, entry.PlantedAt, state.chapter-entry.PlantedAt, truncateRunes(entry.Description, 30)),
		})
		if len(items) >= maxThreads {
			break
		}
	}

	return items
}

// agingForeshadow trả vềtiềm ẩn chưa thu hồi có tuổi ≥ foreshadowAgingChapters, sắp xếp cũ nhất ưu tiên, 
// bỏ qua cái đã được gọi lại liên quan chọn trong picked. Tham số all đã là danh sách active (chưa thu hồi), nên không cần lọc trạng thái nữa.
func agingForeshadow(all []domain.ForeshadowEntry, chapter int, picked map[string]struct{}) []domain.ForeshadowEntry {
	var aging []domain.ForeshadowEntry
	for _, e := range all {
		if _, ok := picked[e.ID]; ok {
			continue
		}
		if e.PlantedAt <= 0 || chapter-e.PlantedAt < foreshadowAgingChapters {
			continue
		}
		aging = append(aging, e)
	}
	sort.SliceStable(aging, func(i, j int) bool {
		return aging[i].PlantedAt < aging[j].PlantedAt
	})
	return aging
}

func (t *ContextTool) selectReviewLessons(chapter int, warn func(string, error)) []domain.RecallItem {
	if chapter <= 1 {
		return nil
	}

	var items []domain.RecallItem
	seen := make(map[string]struct{})
	add := func(item domain.RecallItem) {
		key := item.Summary
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		items = append(items, item)
	}

	appendReview := func(review *domain.ReviewEntry) bool {
		if review == nil {
			return false
		}
		for i, miss := range review.ContractMisses {
			add(domain.RecallItem{
				Kind:    "review_lesson",
				Key:     fmt.Sprintf("review-%d-contract-%d", review.Chapter, i),
				Chapter: review.Chapter,
				Reason:  "xem xét gần nhất chỉ ra mục thiếu trong contract",
				Summary: fmt.Sprintf("chương %d mục thiếu contract: %s", review.Chapter, miss),
			})
			if len(items) >= 3 {
				return true
			}
		}
		for i, issue := range review.Issues {
			switch issue.Severity {
			case "", "warning", "error", "critical":
				add(domain.RecallItem{
					Kind:    "review_lesson",
					Key:     fmt.Sprintf("review-%d-issue-%d", review.Chapter, i),
					Chapter: review.Chapter,
					Reason:  "xem xét gần nhất chỉ ra cần tránh vấn đề trùng lặp",
					Summary: fmt.Sprintf("chương %d nhắc nhở xem xét: %s", review.Chapter, truncateRunes(issue.Description, 36)),
				})
			}
			if len(items) >= 3 {
				return true
			}
		}
		return false
	}

	for ch := chapter - 1; ch >= max(chapter-3, 1); ch-- {
		review, err := t.store.World.LoadReview(ch)
		if err != nil {
			warn("review", err)
			continue
		}
		if appendReview(review) {
			return items
		}
	}

	globalReview, err := t.store.World.LoadLastReview(chapter - 1)
	if err != nil {
		warn("global_review", err)
	} else if appendReview(globalReview) {
		return items
	}
	return items
}

func recallFocusTerms(entry *domain.OutlineEntry, plan *domain.ChapterPlan) []string {
	if entry == nil {
		return nil
	}
	var terms []string
	add := func(v string) {
		v = strings.TrimSpace(v)
		if v != "" {
			terms = append(terms, v)
		}
	}

	add(entry.Title)
	add(entry.CoreEvent)
	add(entry.Hook)
	for _, scene := range entry.Scenes {
		add(scene)
	}
	if plan != nil {
		add(plan.Goal)
		add(plan.Hook)
		for _, point := range plan.Contract.PayoffPoints {
			add(point)
		}
		add(plan.Contract.HookGoal)
	}
	return terms
}

func matchesRecallTerms(text string, terms []string) bool {
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if len([]rune(term)) < 2 {
			continue
		}
		if strings.Contains(text, term) || strings.Contains(term, text) {
			return true
		}
		if hasMeaningfulOverlap(term, text) {
			return true
		}
	}
	return false
}

func hasMeaningfulOverlap(a, b string) bool {
	ar := []rune(strings.TrimSpace(a))
	br := []rune(strings.TrimSpace(b))
	if len(ar) < 5 || len(br) < 5 {
		return false
	}
	shorter := len(ar)
	if len(br) < shorter {
		shorter = len(br)
	}
	threshold := 5
	switch {
	case shorter >= 12:
		threshold = 7
	case shorter >= 9:
		threshold = 6
	}
	return longestCommonSubstringRunes(ar, br) >= threshold
}

const storyThreadRecallThreshold = 6
const storyThreadRecallMinSelected = 2

// foreshadowAgingChapters: một tiềm ẩn tự gieo từ quá nhiều chương vẫn chưa thu hồi, coi là "treo lâu".
// loại tiềm ẩn này dù không liên quan từ khóa chương hiện tại, vẫn điền bổ sung vào story_threads, tránh bị quên sạch trong trường thiên
// (gọi lại liên quan tự nhiên chỉ thấy các đường liên quan đến chương này, không thấy cái móc đơn lẻ treo quá lâu).
// tuổi là sự thật thuần từ code(chương hiện tại - chương gieo), chỉ trình bày "đã treo N chương chưa thu hồi", không ra lệnh.
const foreshadowAgingChapters = 30

func longestCommonSubstringRunes(a, b []rune) int {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	prev := make([]int, len(b)+1)
	best := 0
	for i := 1; i <= len(a); i++ {
		curr := make([]int, len(b)+1)
		for j := 1; j <= len(b); j++ {
			if a[i-1] != b[j-1] {
				continue
			}
			curr[j] = prev[j-1] + 1
			if curr[j] > best {
				best = curr[j]
			}
		}
		prev = curr
	}
	return best
}

// truncateRunes cắt ngắn chuỗi đến số rune chỉ định.
func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
