package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/voocel/agentcore/schema"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/rules"
	"github.com/voocel/ainovel-cli/internal/store"
)

// References nhúng tài liệu tham khảo.
type References struct {
	// V0
	ChapterGuide string
	HookTechniques string
	QualityChecklist string
	OutlineTemplate string
	CharacterTemplate string
	ChapterTemplate string
	// V1
	Consistency string
	ContentExpansion string
	DialogueWriting string
	// V2
	StyleReference string // phong cách bổ sung tham khảo(có thể trống)
	LongformPlanning string // thông dụng tiểu thuyết dài kỳ quy hoạch tham khảo
	Differentiation string // thông dụng khác biệt hóa thiết kế tham khảo
	ArcTemplates string // đề tài chuỗi loại bản mẫu(theo style tải, có thể trống)
	AntiAITone string // khử AI vịng判据库(writer/editor共用, toàn trình chèn)
}

// ContextTool lắp ráp hiện tại chương cần ngữ cảnh.
type ContextTool struct {
	store *store.Store
	refs References
	style string
	rulesOpts rules.LoadOptions
}

// NewContextTool tạo ngữ cảnh công cụ.rulesOpts điều khiển user_rules tải nguồn;
// LoadOptions trống vẫn an toàn, loader sẽ bỏ qua tất cả chưa cấu hình nguồn, user_rules chèn Bundle trống.
func NewContextTool(store *store.Store, refs References, style string, rulesOpts rules.LoadOptions) *ContextTool {
	return &ContextTool{store: store, refs: refs, style: style, rulesOpts: rulesOpts}
}

func (t *ContextTool) Name() string { return "novel_context" }
func (t *ContextTool) Description() string {
	return "lấy tiểu thuyết hiện tại trạng thái và sáng tác ngữ cảnh." +
		"không truyền chapter: trả về progress_status(phase/flow/next_chapter/pending_rewrites v.v. tiến độ trường)+ cơ bản thiết lập, dùng để phán đoán bước tiếp theo nên làm gì." +
		"truyền chapter=N: thêm trả về chương đó trước tình tóm tắt, tiềm ẩn, nhân vật trạng thái, phong cách quy tắc v.v. sáng tác ngữ cảnh"
}
func (t *ContextTool) Label() string { return "tảingữ cảnh" }

// thuần đọc công cụ, có thể đồng thời lập lịch.
func (t *ContextTool) ReadOnly(_ json.RawMessage) bool { return true }
func (t *ContextTool) ConcurrencySafe(_ json.RawMessage) bool { return true }

func (t *ContextTool) Schema() map[string]any {
	return schema.Object(
		schema.Property("chapter", schema.Int("chương số. không truyền thì trả về tiến độ trạng thái và cơ bản thiết lập(Coordinator dùng để phán đoán bước tiếp theo); truyền vào thì thêm trả về chương đó sáng tác ngữ cảnh(Writer dùng)")),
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
		msg := fmt.Sprintf("%s đọcthất bại: %v", scope, err)
		if _, ok := seenWarnings[msg]; ok {
			return
		}
		seenWarnings[msg] = struct{}{}
		warnings = append(warnings, msg)
	}

	if a.Chapter > 0 {
		// Writer đường dẫn: tạo toàn bộ cơ bản dữ liệu + chương ngữ cảnh
		t.buildBaseContext(result, warn)
		seed := newChapterContextEnvelope()
		state := t.prepareChapterContext(a.Chapter, &seed, warn)
		seed.apply(result)
		t.buildChapterContext(result, state, warn)
		// dữ liệu ngữ nghĩa chú thích(trị phục đọc giao đãi): episodic là đã ghi nội dung chính bị quên, không là chờ viết tài liệu.
		// chỉ gắn trong container, không đưa vào tầng phản chiếu.
		if epi, ok := result["episodic_memory"].(map[string]any); ok && len(epi) > 0 {
			epi["_usage"] = "本container为đãghinội dung chính事实备忘(供nhất quánvới衔接đối chiếu);在新章nội dung chínhtrong原样复述这些内容属于lặp lạikhuyết tật"
		}
	} else {
		// Coordinator/Architect đường dẫn: chỉ trả về trạng thái + cấu trúc hóa dữ liệu, không tạo toàn bộ nguyên văn
		t.buildProgressStatus(result)
		t.buildArchitectContext(result, warn)
	}

	// chèn working_memory.user_rules(canonical đường dẫn). kiến trúc sư đường dẫn nguyên bản không có working_memory,
	// 由 buildUserRules 按需新建只装 user_rules container.rulesOpts 为空时 Bundle 是空đối tượng，
	// 但仍xuất，避免 LLM 看到 user_rules=null 走bất thường分支.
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

	// ưu tiên ngân sách: tổng kích thước vượt ngưỡng thì tự động cắt bỏ thấp ưu tiên dữ liệu
	if a.Chapter > 0 {
		trimByBudget(result, 100*1024) // Writer: 100KB
	} else {
		trimByBudget(result, 60*1024) // Coordinator/Architect: 60KB
	}

	result["_loading_summary"] = buildLoadingSummary(result, a.Chapter)
	return json.Marshal(result)
}

// buildLoadingSummary từ đã lắp ráp result đếm các hạng dữ liệu lượng, tạo một dòng đọc được tóm tắt.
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

	// tập chuỗi vị trí
	if pos, ok := result["position"].(map[string]any); ok {
		parts = append(parts, fmt.Sprintf("V%dA%d", pos["volume"], pos["arc"]))
	}

	var items []string
	countSlice := func(key string) int {
		if v, ok := result[key]; ok {
			if s, ok := v.([]domain.Character); ok {
				return len(s)
			}
			// thông dụng slice phản xạ
			return sliceLen(v)
		}
		return 0
	}

	// nhân vật
	if n := countSlice("character_snapshots"); n > 0 {
		items = append(items, fmt.Sprintf("nhân vật:%d(ảnh chụp nhanh)", n))
	} else if n := countSlice("characters"); n > 0 {
		items = append(items, fmt.Sprintf("nhân vật:%d", n))
	}

	if working, ok := result["working_memory"].(map[string]any); ok && len(working) > 0 {
		items = append(items, fmt.Sprintf("工作记忆:%d", len(working)))
	}
	if episodic, ok := result["episodic_memory"].(map[string]any); ok && len(episodic) > 0 {
		items = append(items, fmt.Sprintf("cốt truyện记忆:%d", len(episodic)))
	}
	if planning, ok := result["planning_memory"].(map[string]any); ok && len(planning) > 0 {
		items = append(items, fmt.Sprintf("quy hoạch ký ức:%d", len(planning)))
	}
	if foundation, ok := result["foundation_memory"].(map[string]any); ok && len(foundation) > 0 {
		items = append(items, fmt.Sprintf("cơ bản ký ức:%d", len(foundation)))
	}

	// phân tầng tóm tắt
	if n := countSlice("volume_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("tập tóm tắt:%d", n))
	}
	if n := countSlice("arc_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("chuỗi tóm tắt:%d", n))
	}
	if n := countSlice("recent_summaries"); n > 0 {
		items = append(items, fmt.Sprintf("chương tóm tắt:%d", n))
	}

	// phân tầng đại cương
	if n := countSlice("layered_outline"); n > 0 {
		items = append(items, fmt.Sprintf("phân tầng đại cương:%d tập", n))
	}

	// trạng thái dữ liệu
	if n := countSlice("timeline"); n > 0 {
		items = append(items, fmt.Sprintf("dòng thời gian:%d", n))
	}
	if n := countSlice("foreshadow_ledger"); n > 0 {
		items = append(items, fmt.Sprintf("tiềm ẩn:%d", n))
	}
	if n := countSlice("relationship_state"); n > 0 {
		items = append(items, fmt.Sprintf("quan hệ:%d", n))
	}
	if n := countSlice("recent_state_changes"); n > 0 {
		items = append(items, fmt.Sprintf("trạng thái thay đổi:%d", n))
	}
	if _, ok := result["previous_tail"]; ok {
		items = append(items, "trước chương phần cuối:ok")
	}
	if _, ok := result["style_rules"]; ok {
		items = append(items, "phong cách quy tắc:ok")
	}
	if n := sliceLen(result["related_chapters"]); n > 0 {
		items = append(items, fmt.Sprintf("chương liên quan:%d", n))
	}
	if selected, ok := result["selected_memory"].(map[string]any); ok && len(selected) > 0 {
		if n := sliceLen(selected["story_threads"]); n > 0 {
			items = append(items, fmt.Sprintf("dây chuyền thu hồi:%d", n))
		}
		if n := sliceLen(selected["review_lessons"]); n > 0 {
			items = append(items, fmt.Sprintf("xem xét thu hồi:%d", n))
		}
	}

	// tham khảo tài liệu
	if refs, ok := result["references"].(map[string]string); ok && len(refs) > 0 {
		items = append(items, fmt.Sprintf("tham khảo:%d hạng", len(refs)))
	}
	if pack, ok := result["reference_pack"].(map[string]any); ok && len(pack) > 0 {
		items = append(items, fmt.Sprintf("tham khảo gói:%d", len(pack)))
	}
	if _, ok := result["memory_policy"]; ok {
		items = append(items, "ký ức chiến lược:ok")
	}
	if _, ok := result["simulation_profile"]; ok {
		items = append(items, "mô phỏng chân dung:ok")
	}
	if warnings, ok := result["_warnings"].([]string); ok && len(warnings) > 0 {
		items = append(items, fmt.Sprintf("cảnh báo:%d", len(warnings)))
	}
	if trimmed, ok := result["_trimmed"].([]string); ok && len(trimmed) > 0 {
		items = append(items, fmt.Sprintf("cắt bỏ:%s", strings.Join(trimmed, ",")))
	}

	if len(items) > 0 {
		parts = append(parts, strings.Join(items, " "))
	}
	return strings.Join(parts, " | ")
}

// sliceLen đối với any kiểu thử lấy slice độ dài.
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

// loadFilteredCharacters theo Tier và cảnh xuất hiện lọc nhân vật.
// core/important luôn trả về; secondary/decorative chỉ trong hiện tại chương đại cương đề cập mới trả về.
func (t *ContextTool) loadFilteredCharacters(result map[string]any, chapter int, warn func(string, error)) {
	chars, err := t.store.Characters.Load()
	if err != nil {
		warn("characters", err)
		return
	}
	if len(chars) == 0 {
		return
	}

	// lấy hiện tại chương đại cương cảnh mô tả, dùng để khớp thứ yếu nhân vật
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
		default: // core, important, hoặc chưa cài đặt
			filtered = append(filtered, c)
		}
	}
	result["characters"] = filtered
}

// matchCharacter kiểm tra cảnh văn bản trong có chứa nhân vật chính thức danh hoặc bất kỳ tên khác.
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

// loadLayeredSummaries phân tầng tóm tắt tải: tập tóm tắt + hiện tại tập chuỗi tóm tắt + chuỗi nội chương tóm tắt.
func (t *ContextTool) loadLayeredSummaries(result map[string]any, chapter, summaryWindow int, warn func(string, error)) {
	vol, arc, err := t.store.Outline.LocateChapter(chapter)
	if err != nil {
		warn("layered_outline_position", err)
		// quay lại đến phẳng mô hình
		if summaries, err := t.store.Summaries.LoadRecentSummaries(chapter, summaryWindow); err == nil && len(summaries) > 0 {
			result["recent_summaries"] = summaries
		} else {
			warn("recent_summaries", err)
		}
		return
	}

	// 1. đãhoàn thànhtậptậptóm tắt
	if volSummaries, err := t.store.Summaries.LoadAllVolumeSummaries(); err == nil && len(volSummaries) > 0 {
		result["volume_summaries"] = volSummaries
	} else {
		warn("volume_summaries", err)
	}

	// 2. hiện tại tập nội đã hoàn thành chuỗi chuỗi tóm tắt(không chứa hiện tại chuỗi)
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

	// 3. hiện tại chuỗi nội gần nhất N chương tóm tắt
	if summaries, err := t.store.Summaries.LoadRecentSummaries(chapter, summaryWindow); err == nil && len(summaries) > 0 {
		result["recent_summaries"] = summaries
	} else {
		warn("recent_summaries", err)
	}
}

// loadLayeredCharacters Layered mô hình hạ nhân vật tải: ưu tiên dùng gần nhất ảnh chụp nhanh, quay lại đến gốc thiết lập + Tier lọc.
func (t *ContextTool) loadLayeredCharacters(result map[string]any, chapter int, warn func(string, error)) {
	snapshots, err := t.store.Characters.LoadLatestSnapshots()
	if err == nil && len(snapshots) > 0 {
		result["character_snapshots"] = snapshots
		// đồng thời giữ lại gốc thiết lập trong core/important nhân vật(ảnh chụp nhanh có thể không chứa mới xuất hiện nhân vật)
		t.loadFilteredCharacters(result, chapter, warn)
		return
	}
	warn("character_snapshots", err)
	// không có ảnh chụp nhanh thì quay lại đến gốc thiết lập
	t.loadFilteredCharacters(result, chapter, warn)
}

// writerReferences trả về sáng tác tham khảo tài liệu. chương 1 trả về toàn bộ, tiếp theo chương cắt bỏ không còn cần bản mẫu.
func (t *ContextTool) writerReferences(chapter int) map[string]string {
	refs := map[string]string{}
	add := func(k, v string) {
		if v != "" {
			refs[k] = v
		}
	}
	// tiệm tiến tải: luôn giữ lại lõi tham khảo, trước 3 chương thêm tải đầy đủ sáng tác hướng dẫn
	add("consistency", t.refs.Consistency)
	add("hook_techniques", t.refs.HookTechniques)
	add("quality_checklist", t.refs.QualityChecklist)
	add("anti_ai_tone", t.refs.AntiAITone) // khử AI vị判据 toàn trình chèn, không theo chương cắt bỏ
	if chapter <= 3 {
		add("chapter_guide", t.refs.ChapterGuide)
		add("dialogue_writing", t.refs.DialogueWriting)
		add("style_reference", t.refs.StyleReference)
	}

	// chỉ chương đầu tải bổ sung tham khảo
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
	add("anti_ai_tone", t.refs.AntiAITone) // architect đại cương khử AI腔; cũng bao editor đi Chapter=0 đường dẫn
	return refs
}

// foundationStatus kiểm tra cơ bản thiết lập đầy đủ tính, trả về thiếu hạng danh sách.
// với save_foundation công cụ cộng dùng store.FoundationMissing phán đoán logic, bảo đảm LLM từ
// novel_context nhìn thấy ready/missing với save_foundation trả về foundation_ready
// vĩnh viễn nhất quán(tiểu thuyết dài compass mục cần thiết v.v. chi tiết không sẽ trôi dạt).
func (t *ContextTool) foundationStatus() map[string]any {
	missing := t.store.FoundationMissing()
	status := map[string]any{"ready": len(missing) == 0}
	if len(missing) > 0 {
		status["missing"] = missing
	}
	return status
}

// ContextSummary trả về hiện tại trạng thái giản lược tóm tắt(dành cho nhật ký sử dụng).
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

// trimByBudget 按ưu tiên裁剪 result，使 JSON 总大小không超过 budget byte.
// ưu tiên(từ低到高):references < voice_samples < style_anchors < previous_tail < timeline
//
//	< recent_state_changes < foreshadow_ledger < relationship_state < còn lại(không裁剪)
//
// 裁剪 key 会ghi chép到 result["_trimmed"] 供nhật ký排查.
func trimByBudget(result map[string]any, budget int) {
	// trước đo hiện tại kích thước
	data, err := json.Marshal(result)
	if err != nil || len(data) <= budget {
		return
	}

	// theo ưu tiên từ thấp đến cao liệt kê có thể cắt bỏ key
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

// buildRelatedChapters theo cấu trúc hóa dữ liệu truy ngược với hiện tại chương liên quan lịch sử chương.
// từ tiềm ẩn, nhân vật xuất hiện, trạng thái thay đổi, quan hệ bốn chiều đề xuất, loại trùng lặp sau trả về tối đa 5 điều.
// tất cả dữ liệu đi qua tham số truyền vào, không làm thêm IO.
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
		// gần nhất vài chương quá gần, không đề xuất
		if ch > chapter-recentWindow {
			return
		}
		if _, ok := seen[ch]; ok {
			return
		}
		seen[ch] = struct{}{}
		results = append(results, domain.RelatedChapter{Chapter: ch, Reason: reason})
	}

	// nốiđại cươngvăn bản用于th then chốt词khớp
	outlineText := entry.Title + " " + entry.CoreEvent
	for _, s := range entry.Scenes {
		outlineText += " " + s
	}

	// 1. tiềm ẩntruy ngược:hoạt độngtiềm ẩnmô tả是否vớihiện tại章đại cương相关
	for _, f := range foreshadow {
		if strings.Contains(outlineText, f.ID) || containsAny(outlineText, strings.Fields(f.Description)) {
			add(f.PlantedAt, fmt.Sprintf("tiềm ẩn%s(%s)埋设章", f.ID, truncateRunes(f.Description, 15)))
		}
		if len(results) >= maxResults {
			break
		}
	}

	// 2. nhân vậtxuất hiệntruy ngược:批量单次duyệt，IO từ O(nhân vật数×chương数) 降为 O(chương数)
	chars, _ := t.store.Characters.Load()
	outlineChars := matchOutlineCharacters(outlineText, chars)
	if len(outlineChars) > 0 {
		appearances := t.store.Summaries.FindCharacterAppearances(outlineChars, chapter, recentWindow)
		for _, name := range outlineChars {
			if len(results) >= maxResults {
				break
			}
			if ch, ok := appearances[name]; ok {
				add(ch, fmt.Sprintf("nhân vật'%s'最sauxuất hiện章", name))
			}
		}
	}

	// 3. trạng tháithay đổitruy ngược:在đãtải slice 上操作，零 IO
	for _, name := range outlineChars {
		if len(results) >= maxResults {
			break
		}
		ch := findLastStateChange(stateChanges, name, chapter)
		if ch > 0 && ch <= chapter-recentWindow {
			add(ch, fmt.Sprintf("'%s'trạng tháithay đổi章", name))
		}
	}

	// 4. quan hệtruy ngược:hiện tại章涉及nhân vật对之间quan hệ最sauthay đổi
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
				add(r.Chapter, fmt.Sprintf("%s-%squan hệthay đổi", r.CharacterA, r.CharacterB))
			}
		}
	}

	return results
}

// findLastStateChange 在đãtảitrạng tháithay đổi列表trong查找实体最近一次thay đổichương号.
func findLastStateChange(changes []domain.StateChange, entity string, currentChapter int) int {
	for i := len(changes) - 1; i >= 0; i-- {
		if changes[i].Entity == entity && changes[i].Chapter < currentChapter {
			return changes[i].Chapter
		}
	}
	return 0
}

// matchOutlineCharacters từđại cươngvăn bảntrongkhớpxuất hiệnnhân vật名.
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

// containsAny kiểm tra text 是否chứa words trong任一词(至少 2 字才khớp，避免噪音).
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
	picked := make(map[string]struct{}) // đã选trongtiềm ẩn ID，供账龄回填loại trùng lặp
	add := func(item domain.RecallItem) {
		key := item.Kind + "|" + item.Key + "|" + item.Summary
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		picked[item.Key] = struct{}{}
		items = append(items, item)
	}

	// 1. 相关性召回:vớihiện tại章 focus 词chồng lấptiềm ẩn.
	focusTerms := recallFocusTerms(state.currentEntry, state.chapterPlan)
	focusText := strings.Join(focusTerms, " ")
	for _, entry := range state.foreshadow {
		if !matchesRecallTerms(entry.ID+" "+entry.Description, focusTerms) && !strings.Contains(focusText, entry.ID) {
			continue
		}
		add(domain.RecallItem{
			Kind: "story_thread",
			Key: entry.ID,
			Chapter: entry.PlantedAt,
			Reason: "hiện tại章可能cần承接既有tiềm ẩn",
			Summary: fmt.Sprintf("tiềm ẩn“%s”埋于第%d章:%s", entry.ID, entry.PlantedAt, truncateRunes(entry.Description, 30)),
		})
		if len(items) >= maxThreads {
			return items
		}
	}

	// 2. 账龄回填:vớihiện tại章không có关,但久挂chưathu hồitiềm ẩn(最旧ưu tiên)，补足còn lại名额.
	// 补是相关性召回天然盲区 — — 独自悬挂太久,却没在本章撞上th then chốt词那根线.
	for _, entry := range agingForeshadow(state.foreshadow, state.chapter, picked) {
		add(domain.RecallItem{
			Kind: "story_thread",
			Key: entry.ID,
			Chapter: entry.PlantedAt,
			Reason: "tiềm ẩn久挂chưathu hồi，注意适时推进或thu hồi",
			Summary: fmt.Sprintf("tiềm ẩn“%s”埋于第%d章，đã %d 章chưathu hồi:%s", entry.ID, entry.PlantedAt, state.chapter-entry.PlantedAt, truncateRunes(entry.Description, 30)),
		})
		if len(items) >= maxThreads {
			break
		}
	}

	return items
}

// agingForeshadow trả về账龄 ≥ foreshadowAgingChapters chưathu hồitiềm ẩn，按最旧ưu tiênsắp xếp，
// bỏ qua picked trongđãđược相关性召回选trong.入参 all đã是 active(chưathu hồi)列表，nên không cần lọc nữatrạng thái.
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
				Kind: "review_lesson",
				Key: fmt.Sprintf("review-%d-contract-%d", review.Chapter, i),
				Chapter: review.Chapter,
				Reason: "最近xem xét指出 contract 漏项",
				Summary: fmt.Sprintf("第%d章 contract 漏项:%s", review.Chapter, miss),
			})
			if len(items) >= 3 {
				return true
			}
		}
		for i, issue := range review.Issues {
			switch issue.Severity {
			case "", "warning", "error", "critical":
				add(domain.RecallItem{
					Kind: "review_lesson",
					Key: fmt.Sprintf("review-%d-issue-%d", review.Chapter, i),
					Chapter: review.Chapter,
					Reason: "最近xem xét指出cần避免lặp lại问题",
					Summary: fmt.Sprintf("第%d章xem xétnhắc nhở:%s", review.Chapter, truncateRunes(issue.Description, 36)),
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

// foreshadowAgingChapters:一条tiềm ẩn自埋设起超过这么多章仍chưathu hồi，视为"久挂".
// 这类tiềm ẩn即使vớihiện tại章th then chốt词không có关，也回填进 story_threads，避免长篇里được彻底quên lãng
// (相关性召回天然只看见với本章相关线，看không见独自悬挂太久那根).
// 账龄是纯代码派生事实(hiện tại章 - 埋设章)，只陈述"đã挂 N 章chưathu hồi"，không下指令.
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

// truncateRunes 截断chuỗi ký tự到指定 rune 数.
func truncateRunes(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}
