package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/rules"
	"github.com/voocel/ainovel-cli/internal/store"
)

func TestContextToolInjectsStyleStats(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	progress := &domain.Progress{TotalChapters: 10}
	body := "# Chương N\n" +
		"Anh ấykhông do dự, mà sợ hãi. Im lặng vài nhịp. Như một tia sáng.\n" +
		"Đêm buông xuống.\n" +
		"Anh ấy đã đi."
	for ch := 1; ch <= 6; ch++ {
		if err := st.Drafts.SaveFinalChapter(ch, body); err != nil {
			t.Fatalf("SaveFinalChapter: %v", err)
		}
		progress.CompletedChapters = append(progress.CompletedChapters, ch)
	}
	if err := st.Progress.Save(progress); err != nil {
		t.Fatalf("Save progress: %v", err)
	}

	tool := NewContextTool(st, References{}, "default", rules.LoadOptions{})
	args, _ := json.Marshal(map[string]any{"chapter": 7})
	raw, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload struct {
		Episodic map[string]json.RawMessage `json:"episodic_memory"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	statsRaw, ok := payload.Episodic["style_stats"]
	if !ok {
		t.Fatalf("expected episodic_memory.style_stats, got keys %v", keysOf(payload.Episodic))
	}
	var stats struct {
		Chapters int `json:"chapters"`
		Patterns []struct {
			Name string `json:"name"`
			Total int `json:"total"`
		} `json:"patterns"`
	}
	if err := json.Unmarshal(statsRaw, &stats); err != nil {
		t.Fatalf("Unmarshal stats: %v", err)
	}
	if stats.Chapters != 6 || len(stats.Patterns) == 0 {
		t.Errorf("stats content: %+v", stats)
	}
	if usage, ok := payload.Episodic["_usage"]; !ok || len(usage) == 0 {
		t.Error("expected episodic_memory._usage annotation")
	}
}

func keysOf(m map[string]json.RawMessage) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func TestContextToolReportsWarningsForCorruptedState(t *testing.T) {
	dir := t.TempDir()
	store := store.NewStore(dir)
	if err := store.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, "outline.json"), []byte("{invalid"), 0o644); err != nil {
		t.Fatalf("write outline.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta", "progress.json"), []byte("{invalid"), 0o644); err != nil {
		t.Fatalf("write progress.json: %v", err)
	}

	tool := NewContextTool(store, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload struct {
		Warnings []string `json:"_warnings"`
		Summary string `json:"_loading_summary"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(payload.Warnings) == 0 {
		t.Fatal("expected context warnings for corrupted files")
	}
	if !containsWarning(payload.Warnings, "outline") {
		t.Fatalf("expected outline warning, got %v", payload.Warnings)
	}
	if !containsWarning(payload.Warnings, "progress") {
		t.Fatalf("expected progress warning, got %v", payload.Warnings)
	}
	if !strings.Contains(payload.Summary, "cảnh báo:") {
		t.Fatalf("expected loading summary to contain warning count, got %q", payload.Summary)
	}
}

func containsWarning(warnings []string, key string) bool {
	for _, warning := range warnings {
		if strings.Contains(warning, key) {
			return true
		}
	}
	return false
}

func TestContextToolChapterModeIncludesWorkingAndReferenceFields(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SavePremise(`## đề tàivàsắc thái
thiếu niêntrưởng thành,thiên vềcăng thẳngáp bức.

## đề tàiđịnh vị
thiếu niênnâng cấpdòng

## lõixung đột
nhân vật chínhphảitrongtông môncạnh tranhtrongsốngxuống.

## nhân vật chínhmục tiêu
vàonội môn.

## kết thúchướng
thànhlàthực sựcủangười cầm quân.

## viếtcấm zone
khôngtrướctiết lộsư tônsự thật.

## khác biệthóađiểm bán hàng
kẻ yếunghịch tập.

## khác biệthóamóc nối
mỗiphễuđều phảidùngcao hơncái giáđổitrưởng thành.

## lõithực hiệncam kết
liên tụcthực hiệnkhủng hoảngvớiđột phá.

## câu chuyệnđộng cơ
thử luyện,tài nguyêntranh giànhvớithân phậnnâng cấpchungthúc đẩy.

## trongđoạnbước ngoặt
nhân vật chínhbuộc phảichuyển sangmột tuyến kháctu hànhtuyến.
`); err != nil {
		t.Fatalf("SavePremise: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "nhập môn", CoreEvent: "nhân vật chínhvàotông môn", Scenes: []string{"bái sư", "lập thệ"}},
		{Chapter: 2, Title: "thử luyện", CoreEvent: "tham giathêmngoại mônthử luyện", Scenes: []string{"tập hợp", "raphát"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Characters.Save([]domain.Character{
		{Name: "Lâm Nghiên", Role: "nhân vật chính", Description: "thiếu niêntu sửasĩ", Arc: "trưởng thành", Traits: []string{"lạnhtĩnh"}},
	}); err != nil {
		t.Fatalf("SaveCharacters: %v", err)
	}
	if err := s.World.SaveWorldRules([]domain.WorldRule{
		{Category: "magic", Rule: "linh气có thểluyệnhóa", Boundary: "thườngnhânkhôngcó thểtrực tiếpgiángự"},
	}); err != nil {
		t.Fatalf("SaveWorldRules: %v", err)
	}
	if err := s.Progress.Init("test", 2); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.Summaries.SaveSummary(domain.ChapterSummary{
		Chapter: 1,
		Summary: "nhân vật chính拜nhậptông môn,chắc chắnlậpmục tiêu.",
		Characters: []string{"Lâm Nghiên"},
		KeyEvents: []string{"bái sư"},
	}); err != nil {
		t.Fatalf("SaveSummary: %v", err)
	}
	if err := s.Drafts.SaveFinalChapter(1, "thứ nhấtchươngnội dung chínhkếtđuôi,để lạithử luyệncâu hỏi treo."); err != nil {
		t.Fatalf("SaveFinalChapter: %v", err)
	}
	if err := s.Drafts.SaveChapterPlan(domain.ChapterPlan{
		Chapter: 2,
		Title: "thử luyện",
		Goal: "đi quathứ nhấtquan",
		Contract: domain.ChapterContract{
			RequiredBeats: []string{"phảiđểnhân vật chínhđi quathứ nhấtquan", "phảichônxuốngnội mônthử luyệnlời mời"},
			ForbiddenMoves: []string{"khôngcó thể提trướctiết lộsư tônthậtthân phận"},
			ContinuityChecks: []string{"nhân vật chínhtảcánhcũthươngvẫnchưa痊愈"},
			EvaluationFocus: []string{"trọngđiểmkiểm trathử luyệnnhịp độcó hay khôngkéo dài lê thê"},
		},
	}); err != nil {
		t.Fatalf("SaveChapterPlan: %v", err)
	}
	if err := s.World.SaveStyleRules(domain.WritingStyleRules{
		Volume: 1,
		Arc: 1,
		Prose: []string{"kể lạigiữ持khắcchế"},
	}); err != nil {
		t.Fatalf("SaveStyleRules: %v", err)
	}
	if err := s.RunMeta.SetPlanningTier(domain.PlanningTierLong); err != nil {
		t.Fatalf("SetPlanningTier: %v", err)
	}

	tool := NewContextTool(s, References{
		Consistency: "nhất quánkiểm tra",
		HookTechniques: "móc nối技巧",
		QualityChecklist: "chất lượng清đơn",
	}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	for _, key := range []string{
		"premise",
		"premise_sections",
		"premise_structure",
		"outline",
		"world_rules",
		"memory_policy",
		"planning_tier",
		"working_memory",
		"episodic_memory",
		"reference_pack",
		"current_chapter_outline",
		"recent_summaries",
		"chapter_plan",
		"chapter_contract",
		"previous_tail",
		"style_rules",
		"references",
	} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("expected key %q in chapter context", key)
		}
	}
}

func TestContextToolArchitectModeIncludesPlanningAndFoundation(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SavePremise(`## đề tàivàsắc thái
nhóm mạo hiểm,thiên vềlạnhnghiêm史诗.

## đề tàiđịnh vị
tập thể长bàimạo hiểm

## lõixung đột
chúngnhânphảitrongkhông断mất控củacũ秩序trongtìm找mới秩序.

## nhân vật chínhmục tiêu
抵达sự thậtlõi.

## kết thúchướng
揭mởcổ老sự thậtvàtrật tự kiến.

## viếtcấm zone
không靠天降thiết lập收đuôi.

## khác biệthóađiểm bán hàng
tập thểquan hệthúc đẩy.

## khác biệthóamóc nối
mỗitậpđềuthaybiếnđộingũquan hệcấu trúc.

## lõithực hiệncam kết
liên tụccung cấpkhám phá,牺牲vớichọn lọc.

## câu chuyệnđộng cơ
旅đồthúc đẩy,sự thật调travớiđộingũquan hệchungkhuấyđộng.

## quan hệ/trưởng thànhchínhtuyến
độingũtừlẫn nhaukhôngtinnhậmđihướngchianứtlạitrọngnhóm.

## nâng cấpđường dẫn
từđất方sự kiệnđihướngthế giớigiớicấpkhủng hoảng.

## trongkỳchuyển sang
sự thậtvàphiđịchnhân,màlà秩序bảnbản thâncóvấnđề.

## kết thúcmệnhđề
秩序ứng由aiđịnh nghĩa.
`); err != nil {
		t.Fatalf("SavePremise: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "điểm đầu", CoreEvent: "旅đồbắt đầu"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Characters.Save([]domain.Character{
		{Name: "Thẩm Diệu", Role: "nhân vật chính", Description: "dòng浪kiếm客", Arc: "tìm找sự thật", Traits: []string{"linh mẫn"}},
	}); err != nil {
		t.Fatalf("SaveCharacters: %v", err)
	}
	if err := s.World.SaveWorldRules([]domain.WorldRule{
		{Category: "society", Rule: "thành bang đứng rừng", Boundary: "hoàngquyềnkhôngcó thểtrựchạtbiênđất"},
	}); err != nil {
		t.Fatalf("SaveWorldRules: %v", err)
	}
	if err := s.Outline.SaveLayeredOutline([]domain.VolumeOutline{
		{
			Index: 1, Title: "thứ nhấttập", Theme: "giẫmtrên旅đồ",
			Arcs: []domain.ArcOutline{
				{Index: 1, Title: "mởtrình", Goal: "kiến lập đội ngũ", Chapters: []domain.OutlineEntry{{Chapter: 1, Title: "điểm đầu"}}},
				{Index: 2, Title: "迷雾", Goal: "bứcgầnbímật", EstimatedChapters: 5},
			},
		},
	}); err != nil {
		t.Fatalf("SaveLayeredOutline: %v", err)
	}
	if err := s.Outline.SaveCompass(domain.StoryCompass{
		EndingDirection: "揭mởcổ老sự thật",
		EstimatedScale: "dự kiến 3 tập",
	}); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}
	if err := s.World.SaveStyleRules(domain.WritingStyleRules{
		Volume: 1,
		Arc: 1,
		Prose: []string{"giữ持lạnhnghiêmtiếtchế"},
	}); err != nil {
		t.Fatalf("SaveStyleRules: %v", err)
	}
	if err := s.RunMeta.SetPlanningTier(domain.PlanningTierLong); err != nil {
		t.Fatalf("SetPlanningTier: %v", err)
	}

	tool := NewContextTool(s, References{
		OutlineTemplate: "đại cươngbản mẫu",
		CharacterTemplate: "nhân vậtbản mẫu",
		LongformPlanning: "长bài规hoạch",
	}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	for _, key := range []string{
		"memory_policy",
		"planning_tier",
		"planning_memory",
		"foundation_memory",
		"reference_pack",
		"premise_sections",
		"premise_structure",
		"characters",
		"layered_outline",
		"skeleton_arcs",
		"compass",
		"style_rules",
		"references",
		"foundation_status",
	} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("expected key %q in architect context", key)
		}
	}
}

func TestTrimByBudgetRemovesMirroredMemoryKeys(t *testing.T) {
	result := map[string]any{
		"references": map[string]string{
			"a": strings.Repeat("x", 200),
			"b": strings.Repeat("y", 200),
		},
		"reference_pack": map[string]any{
			"references": map[string]string{
				"a": strings.Repeat("x", 200),
				"b": strings.Repeat("y", 200),
			},
			"style_rules": []string{"khắcchế"},
		},
	}

	trimByBudget(result, 80)

	if _, ok := result["references"]; ok {
		t.Fatal("expected top-level references to be trimmed")
	}
	pack, ok := result["reference_pack"].(map[string]any)
	if !ok {
		t.Fatal("expected reference_pack to remain available")
	}
	if _, ok := pack["references"]; ok {
		t.Fatal("expected mirrored references to be trimmed from reference_pack")
	}
}

func TestContextToolSelectedMemoryRecallsStoryThreadsAndReviewLessons(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "lời mời", CoreEvent: "trưởng lãobí mậttrongđưa ranội mônthử luyệnlời mời", Scenes: []string{"mật đàm", "để lạithử luyệnlệnh"}},
		{Chapter: 2, Title: "thử luyệntrướcđêm", CoreEvent: "Lâm Nghiênchuẩn bịhồi đápnội mônthử luyệnlời mời", Hook: "aitronglưngsauthúc đẩylần nàythử luyện", Scenes: []string{"sắp xếpđầu mối", "quyết địnhđến hẹn"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 8); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "trial_invite", Description: "nội mônthử luyệnlời mờithậtmục tiêu", PlantedAt: 1, Status: "planted"},
		{ID: "trial_mastermind", Description: "aitronglưngsauthúc đẩylần nàythử luyện", PlantedAt: 1, Status: "planted"},
		{ID: "trial_rules", Description: "thử luyệnquy tắcbia văntàntập", PlantedAt: 1, Status: "planted"},
		{ID: "outer_disciple", Description: "ngoại mônđệ tửnợ cũtranh chấp", PlantedAt: 1, Status: "planted"},
		{ID: "elder_token", Description: "trưởng lãotaytrongtokenlai lịch", PlantedAt: 1, Status: "planted"},
		{ID: "hidden_gate", Description: "sơn mônlưngsauẩnlối đi", PlantedAt: 1, Status: "planted"},
		{ID: "trial_bet", Description: "thử luyệnbàn cượcmànsaungười điều khiển", PlantedAt: 1, Status: "planted"},
	}); err != nil {
		t.Fatalf("SaveForeshadowLedger: %v", err)
	}
	if err := s.Drafts.SaveChapterPlan(domain.ChapterPlan{
		Chapter: 2,
		Title: "thử luyệntrướcđêm",
		Goal: "quyết địnhcó hay khônghồi đáplời mời",
		Contract: domain.ChapterContract{
			PayoffPoints: []string{"hồi đápnội mônthử luyệnlời mời"},
			HookGoal: "némraaitronglưngsauthúc đẩythử luyện",
		},
	}); err != nil {
		t.Fatalf("SaveChapterPlan: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter: 1,
		Scope: "chapter",
		Verdict: "polish",
		Summary: "chínhtuyếnkhởi độnghoàn thành,nhưngtiềm ẩnkhôngđủminh bạch.",
		ContractStatus: "partial",
		ContractMisses: []string{"chưaminh bạchchônxuốngnội mônthử luyệnlời mời"},
		Issues: []domain.ConsistencyIssue{
			{Type: "hook", Severity: "warning", Description: "chươngmạtmóc nốikhôngđủcụ thể"},
		},
	}); err != nil {
		t.Fatalf("SaveReview: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload struct {
		Selected struct {
			StoryThreads []domain.RecallItem `json:"story_threads"`
			ReviewLessons []domain.RecallItem `json:"review_lessons"`
		} `json:"selected_memory"`
		Summary string `json:"_loading_summary"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if len(payload.Selected.StoryThreads) == 0 {
		t.Fatal("expected story thread recall items")
	}
	if len(payload.Selected.ReviewLessons) == 0 {
		t.Fatal("expected review lesson recall items")
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "nội mônthử luyệnlời mời") {
		t.Fatalf("expected story thread recall to mention invite, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "thúc đẩylần nàythử luyện") {
		t.Fatalf("expected story thread recall to mention trial mastermind, got %+v", payload.Selected.StoryThreads)
	}
	if containsRecallSummary(payload.Selected.StoryThreads, "thử luyệnquy tắcbia văntàntập") {
		t.Fatalf("expected weak-overlap foreshadow to stay out, got %+v", payload.Selected.StoryThreads)
	}
	if containsRecallSummary(payload.Selected.StoryThreads, "đề nghịtrở vềxem thứ") {
		t.Fatalf("expected related_chapters not to be duplicated into story_threads, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.ReviewLessons, "contract ròhạng") {
		t.Fatalf("expected review lesson recall to mention contract miss, got %+v", payload.Selected.ReviewLessons)
	}
	if !strings.Contains(payload.Summary, "đầu mốitriệu tậptrở về:") || !strings.Contains(payload.Summary, "đánh giáxem xéttriệu tậptrở về:") {
		t.Fatalf("expected loading summary to report selected memory, got %q", payload.Summary)
	}
}

// lâu treochưathu hồitiềm ẩntứclàm chovớihiện tạichươngth then chốt词không cóquan,cũngứngđượctuổi tài khoảntrở vềnhồi vào story_threads — — 
// nàychínhlàtươngquan性triệu tậptrở vềmùkhu vực(độctừtreotreo太lâu,nhưng没trongbảnchương撞trênth then chốt词đó根tuyến).
// gầnkỳchônxuốngtiềm ẩn(tuổi tài khoản < ngưỡng)khôngứngđượclầmđánh dấulà"chưathu hồi".
func TestContextToolSelectedMemorySurfacesAgingForeshadow(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	// hiện tạichươngchủ đềvớicái đócótiềm ẩnđềukhôngdínhbiên,chắc chắngiữtươngquan性triệu tậptrở vềlàtrống,chỉcòn lạituổi tài khoảntrở vềnhồisinh效.
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 50, Title: "ôn dịch", CoreEvent: "Lâm Nghiêntrongthànhnamy馆救治ôn dịchbệnhnạn nhân", Scenes: []string{"nấu thuốc", "phong tỏa phố ngõ"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 60); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	// 6 điều满足triệu tậptrở vềngưỡng;trướchaiđiềutuổi tài khoản ≥30(lâu treo),saubốnđiềutuổi tài khoản <30(gầnkỳ).
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "ancient_seal", Description: "trêncổphongấnnứtkhe", PlantedAt: 3, Status: "planted"},
		{ID: "lost_bloodline", Description: "nhân vật chínhmất落huyếtmạchlai lịch", PlantedAt: 5, Status: "advanced"},
		{ID: "market_feud", Description: "hôm quađêmtậpthịcửagóc", PlantedAt: 47, Status: "planted"},
		{ID: "rumor_a", Description: "gần ngày đồn đãi ất", PlantedAt: 48, Status: "planted"},
		{ID: "rumor_b", Description: "gần ngày đồn đãiất", PlantedAt: 48, Status: "planted"},
		{ID: "rumor_c", Description: "gần ngày đồn đãibính", PlantedAt: 49, Status: "planted"},
	}); err != nil {
		t.Fatalf("SaveForeshadowLedger: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 50})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload struct {
		Selected struct {
			StoryThreads []domain.RecallItem `json:"story_threads"`
		} `json:"selected_memory"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}

	// haiđiềulâu treotiềm ẩnứngđượctrở vềnhồi,và带"chưathu hồi"tuổi tài khoảnđánh dấuchú.
	if !containsRecallSummary(payload.Selected.StoryThreads, "trêncổphongấnnứtkhe") {
		t.Fatalf("expected aging foreshadow to surface despite no relevance, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "mất落huyếtmạch") {
		t.Fatalf("expected second aging foreshadow to surface, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "chưathu hồi") {
		t.Fatalf("expected aging item to carry overdue annotation, got %+v", payload.Selected.StoryThreads)
	}
	// gầnkỳtiềm ẩn(tuổi tài khoản <30 vàkhôngtươngquan)khôngứngđượctrở vềnhồi.
	if containsRecallSummary(payload.Selected.StoryThreads, "hôm quađêmtậpthịcửagóc") {
		t.Fatalf("recent foreshadow must not be labeled overdue, got %+v", payload.Selected.StoryThreads)
	}
}

func TestContextToolSelectedMemoryIncludesGlobalReviewLessons(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "khai đầu", CoreEvent: "nênsựbắt đầu"},
		{Chapter: 2, Title: "thúc đẩy", CoreEvent: "chínhtuyếntiếpthúc đẩy"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 6); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter: 1,
		Scope: "global",
		Verdict: "polish",
		Summary: "toàn cụcthúc đẩyhợpcách,nhưngnhân vậtmục tiêubiểu đạtvẫnkhôngđủổn định.",
		Issues: []domain.ConsistencyIssue{
			{Type: "character", Severity: "warning", Description: "nhân vật chínhmục tiêubiểu đạtkhôngđủổn định"},
		},
	}); err != nil {
		t.Fatalf("SaveReview(global): %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload struct {
		Selected struct {
			ReviewLessons []domain.RecallItem `json:"review_lessons"`
		} `json:"selected_memory"`
	}
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !containsRecallSummary(payload.Selected.ReviewLessons, "nhân vật chínhmục tiêubiểu đạtkhôngđủổn định") {
		t.Fatalf("expected global review lesson to be recalled, got %+v", payload.Selected.ReviewLessons)
	}
}

func TestContextToolKeepsFullForeshadowWhenRecallNotTriggered(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "bắt đầuthế", CoreEvent: "nênsựbắt đầuthế"},
		{Chapter: 2, Title: "thúc đẩy", CoreEvent: "tiếpthúc đẩy"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 4); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "small_1", Description: "thứ nhấtđiềunhỏtiềm ẩn", PlantedAt: 1, Status: "planted"},
		{ID: "small_2", Description: "đệ nhịđiềunhỏtiềm ẩn", PlantedAt: 1, Status: "planted"},
	}); err != nil {
		t.Fatalf("SaveForeshadowLedger: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, ok := payload["foreshadow_ledger"]; !ok {
		t.Fatal("expected full foreshadow ledger to remain when selected recall is not triggered")
	}
	if _, ok := payload["selected_memory"]; ok {
		t.Fatalf("expected no selected_memory for small foreshadow sets, got %+v", payload["selected_memory"])
	}
}

func TestContextToolFallsBackToFullForeshadowWhenSelectionIsTooSparse(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 1, Title: "lời mời", CoreEvent: "trưởng lãobí mậttrongđưa ranội mônthử luyệnlời mời"},
		{Chapter: 2, Title: "thử luyệntrướcđêm", CoreEvent: "Lâm Nghiênchuẩn bịhồi đápnội mônthử luyệnlời mời", Scenes: []string{"sắp xếpđầu mối", "quyết địnhđến hẹn"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 8); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "trial_invite", Description: "nội mônthử luyệnlời mờithậtmục tiêu", PlantedAt: 1, Status: "planted"},
		{ID: "trial_rules", Description: "thử luyệnquy tắcbia văntàntập", PlantedAt: 1, Status: "planted"},
		{ID: "outer_disciple", Description: "ngoại mônđệ tửnợ cũtranh chấp", PlantedAt: 1, Status: "planted"},
		{ID: "elder_token", Description: "trưởng lãotaytrongtokenlai lịch", PlantedAt: 1, Status: "planted"},
		{ID: "hidden_gate", Description: "sơn mônlưngsauẩnlối đi", PlantedAt: 1, Status: "planted"},
		{ID: "trial_bet", Description: "thử luyệnbàn cượcmànsaungười điều khiển", PlantedAt: 1, Status: "planted"},
	}); err != nil {
		t.Fatalf("SaveForeshadowLedger: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, ok := payload["foreshadow_ledger"]; !ok {
		t.Fatal("expected full foreshadow ledger when selection is too sparse")
	}
	if selected, ok := payload["selected_memory"].(map[string]any); ok {
		if _, exists := selected["story_threads"]; exists {
			t.Fatalf("expected sparse story_threads to fall back to full ledger, got %+v", selected["story_threads"])
		}
	}
}

func containsRecallSummary(items []domain.RecallItem, want string) bool {
	for _, item := range items {
		if strings.Contains(item.Summary, want) {
			return true
		}
	}
	return false
}

func TestContextToolInjectsRewriteBriefForPendingRewriteChapter(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 3); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.Progress.MarkChapterComplete(2, 3000, "", ""); err != nil {
		t.Fatalf("MarkChapterComplete: %v", err)
	}
	if err := s.Progress.SetPendingRewrites([]int{2}, "nhịp độkéo dài lê thê,cầnnéntrước半đoạn"); err != nil {
		t.Fatalf("SetPendingRewrites: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter: 2,
		Scope: "chapter",
		Verdict: "rewrite",
		Summary: "trước半đoạntiền đềquá dài,xung độtmãikhôngxuất hiện.",
		Issues: []domain.ConsistencyIssue{
			{Type: "pacing", Severity: "error", Description: "trước 2000 chữkhông cóthúc đẩy"},
		},
		ContractMisses: []string{"chưathực hiệnthử luyệnmở đầu"},
	}); err != nil {
		t.Fatalf("SaveReview: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	brief, ok := payload["rewrite_brief"].(map[string]any)
	if !ok {
		t.Fatalf("expected rewrite_brief in chapter context, got %T", payload["rewrite_brief"])
	}
	if got := brief["reason"]; got != "nhịp độkéo dài lê thê,cầnnéntrước半đoạn" {
		t.Fatalf("expected rewrite reason, got %v", got)
	}
	if got, _ := brief["review_summary"].(string); !strings.Contains(got, "tiền đềquá dài") {
		t.Fatalf("expected review summary from chapter review, got %v", brief["review_summary"])
	}
	if issues, _ := brief["issues"].([]any); len(issues) == 0 {
		t.Fatalf("expected review issues in rewrite_brief, got %v", brief["issues"])
	}
	if misses, _ := brief["contract_misses"].([]any); len(misses) == 0 {
		t.Fatalf("expected contract misses in rewrite_brief, got %v", brief["contract_misses"])
	}
}

func TestContextToolOmitsRewriteBriefForNormalChapter(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 3); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, err := json.Marshal(map[string]any{"chapter": 2})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if _, ok := payload["rewrite_brief"]; ok {
		t.Fatal("expected no rewrite_brief for chapter outside PendingRewrites")
	}
}

func TestContextToolInjectsUserDirectivesOnBothPaths(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 3); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if _, err := s.Directives.Add(domain.UserDirective{Text: "hội thoạichiếmnâng cao", Chapter: 2, TotalChapters: 3}); err != nil {
		t.Fatalf("AddDirective: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	for name, chapter := range map[string]int{"writer": 1, "architect": 0} {
		args, _ := json.Marshal(map[string]any{"chapter": chapter})
		result, err := tool.Execute(context.Background(), args)
		if err != nil {
			t.Fatalf("[%s] Execute: %v", name, err)
		}
		var payload map[string]any
		if err := json.Unmarshal(result, &payload); err != nil {
			t.Fatalf("[%s] Unmarshal: %v", name, err)
		}
		working, ok := payload["working_memory"].(map[string]any)
		if !ok {
			t.Fatalf("[%s] missing working_memory", name)
		}
		directives, ok := working["user_directives"].([]any)
		if !ok || len(directives) != 1 {
			t.Fatalf("[%s] expected 1 directive, got %v", name, working["user_directives"])
		}
		entry, _ := directives[0].(map[string]any)
		if entry["text"] != "hội thoạichiếmnâng cao" || entry["at_chapter"] != float64(2) || entry["at_total_chapters"] != float64(3) {
			t.Errorf("[%s] unexpected directive entry: %v", name, entry)
		}
		if _, hasCreatedAt := entry["created_at"]; hasCreatedAt {
			t.Errorf("[%s] created_at làkiểm toánthông tin,khôngứng进 LLM", name)
		}
	}
}

func TestContextToolInjectsEmptyUserDirectives(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	if err := s.Progress.Init("test", 3); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}

	tool := NewContextTool(s, References{}, "default", rules.LoadOptions{})
	args, _ := json.Marshal(map[string]any{"chapter": 0})
	result, err := tool.Execute(context.Background(), args)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(result, &payload); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	working, ok := payload["working_memory"].(map[string]any)
	if !ok {
		t.Fatal("missing working_memory")
	}
	// trốngcộtbiểucũngchúnhập [](trườngổn định,cùng user_rules trướcví dụ),khôngcó thểlà null/mất
	directives, ok := working["user_directives"].([]any)
	if !ok {
		t.Fatalf("expected stable empty array, got %T", working["user_directives"])
	}
	if len(directives) != 0 {
		t.Errorf("expected empty list, got %v", directives)
	}
}
