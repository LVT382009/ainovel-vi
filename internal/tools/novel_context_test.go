package tools

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/rules"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

func TestContextToolInjectsStyleStats(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}

	progress := &domain.Progress{TotalChapters: 10}
	body := "# Chuong N\nHắn khong phai do du, ma la so hai. Lang im vai nhịp. Nhu mot tia sáng. Man dem buong xuong.\nHan bo di."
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
			Name  string `json:"name"`
			Total int    `json:"total"`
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
		Summary  string   `json:"_loading_summary"`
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
	if !strings.Contains(payload.Summary, "Canh bao:") {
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
	if err := s.Outline.SavePremise(`## De tai va sac dieu
Thieu nien truong thanh, thien ve căng thang ap buc.

## Dinh vi de tai
Thieu nien thang cap dong

## Xung dot cot loi
Nhan vat chinh phai song sot trong canh tranh tong mon.

## Muc tieu nhan vat chinh
Vao noi mon.

## Huong ket cuc
Tro thanh nguoi choi co thuc su.

## Khu vuc cam viet
Khong tien lo su that ve su ton truoc han.

## Diem ban khac biet
Ke yeu nghich tap.

## Moc cau khac biet
Moi giai doan deu phai doi truong thanh bang cai gia cao hon.

## Loi hua cot loi can thuc hien
Lien tuc thuc hien nguy co va dot pha.

## Dong co cau chuyen
Thu luyen, tranh gianh tai nguyen va thang cap than phan cung thuc day.

## Buoc ngoat giua truyen
Nhan vat chinh buoc phai chuyen sang mot lo trinh tu hanh khac.
`); err != nil {
		t.Fatalf("SavePremise: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
{Chapter: 1, Title: "Nhap mon", CoreEvent: "Nhan vat chinh gia nhap tong mon", Scenes: []string{"Bai su", "Lap the"}},
{Chapter: 2, Title: "Thu luyen", CoreEvent: "Tham gia thu luyen ngoai mon", Scenes: []string{"Tap hop", "Xuat phat"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Characters.Save([]domain.Character{
{Name: "Lam Nghien", Role: "Nhan vat chinh", Description: "Tu si thieu nien", Arc: "Truong thanh", Traits: []string{"Lanh lung"}},
	}); err != nil {
		t.Fatalf("SaveCharacters: %v", err)
	}
	if err := s.World.SaveWorldRules([]domain.WorldRule{
{Category: "magic", Rule: "Linh khi co the luyen hoa", Boundary: "Pham nhan khong the truc tiep dieu khien"},
	}); err != nil {
		t.Fatalf("SaveWorldRules: %v", err)
	}
	if err := s.Progress.Init("test", 2); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.Summaries.SaveSummary(domain.ChapterSummary{
		Chapter:    1,
Summary:    "Nhan vat chinh bai nhap tong mon, xac lap muc tieu.",
Characters: []string{"Lam Nghien"},
KeyEvents:  []string{"Bai su"},
	}); err != nil {
		t.Fatalf("SaveSummary: %v", err)
	}
if err := s.Drafts.SaveFinalChapter(1, "Cuoi phan chinh chuong 1, de lai tiem an thu luyen."); err != nil {
		t.Fatalf("SaveFinalChapter: %v", err)
	}
	if err := s.Drafts.SaveChapterPlan(domain.ChapterPlan{
		Chapter: 2,
Title:   "Thu luyen",
Goal:    "Vuot qua cua dau tien",
		Contract: domain.ChapterContract{
RequiredBeats:    []string{"Phai de nhan vat chinh vuot qua cua dau tien", "Phai gieo loi moi thu luyen noi mon"},
ForbiddenMoves:   []string{"Khong duoc tiet lo than phan that cua su ton truoc han"},
ContinuityChecks: []string{"Vet thuong cu canh tay trai nhan vat chinh van chua hoi phuc"},
EvaluationFocus:  []string{"Kiem tra trong tam nhip thu luyen co bi keo dai khong"},
		},
	}); err != nil {
		t.Fatalf("SaveChapterPlan: %v", err)
	}
	if err := s.World.SaveStyleRules(domain.WritingStyleRules{
		Volume: 1,
		Arc:    1,
Prose:  []string{"Ke chuyen giu kim che"},
	}); err != nil {
		t.Fatalf("SaveStyleRules: %v", err)
	}
	if err := s.RunMeta.SetPlanningTier(domain.PlanningTierLong); err != nil {
		t.Fatalf("SetPlanningTier: %v", err)
	}

	tool := NewContextTool(s, References{
Consistency:      "Kiem tra nhat quan",
HookTechniques:   "Ky thuat moc cau",
QualityChecklist: "Danh sach chat luong",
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
	if err := s.Outline.SavePremise(`## De tai va sac dieu
Quan tuong mau hiem, thien ve su thi lanh lung.

## Dinh vi de tai
Quan tuong truong thien mau hiem

## Xung dot cot loi
Moi nguoi phai tim trat tu moi trong trat tu cu khong ngung mat kiem soat.

## Muc tieu nhan vat chinh
Den toi loi su that.

## Huong ket cuoc
Ven man su that co xua va tai thiet trat tu.

## Khu vuc cam viet
Khong dua vao thiet dinh tu troi roi xuong de ket thuc.

## Diem ban khac biet
Thuc day moi quan he quan tuong.

## Moc cau khac biet
Moi tap deu thay doi cau truc quan he doi nhom.

## Loi hua cot loi can thuc hien
Lien tuc cung cap phat hien, hy sinh va lua chon.

## Dong co cau chuyen
Hanh trinh thuc day, dieu tra su that va quan he doi nhom cung van hanh.

## Tru chinh quan he/truong thanh
Doi ngu tu khong tin tuong di den chia re roi tai to hop.

## Lo trinh thang cap
Tu su kien dia phuong di toi nguy co cap the gioi.

## Chuyen huong giua ky
Su that khong phai ke thu, ma chinh trat tu co van de.

## Menh de ket cuoc
Trat tu nen do ai dinh nghia.
`); err != nil {
		t.Fatalf("SavePremise: %v", err)
	}
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
{Chapter: 1, Title: "Diem xuat phat", CoreEvent: "Hanh trinh bat dau"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Characters.Save([]domain.Character{
{Name: "Tham Dieu", Role: "Nhan vat chinh", Description: "Kiem khach lang bat", Arc: "Tim kiem su that", Traits: []string{"Nhay ben"}},
	}); err != nil {
		t.Fatalf("SaveCharacters: %v", err)
	}
	if err := s.World.SaveWorldRules([]domain.WorldRule{
{Category: "society", Rule: "Thanh bang san sat", Boundary: "Hoang quyen khong the truc tiep quan ly vung bien"},
	}); err != nil {
		t.Fatalf("SaveWorldRules: %v", err)
	}
	if err := s.Outline.SaveLayeredOutline([]domain.VolumeOutline{
		{
			Index: 1, Title: "Tap mot", Theme: "Buoc len hanh trinh",
			Arcs: []domain.ArcOutline{
		{Index: 1, Title: "Khoi hanh", Goal: "Thanh lap doi ngu", Chapters: []domain.OutlineEntry{{Chapter: 1, Title: "Diem xuat phat"}}},
		{Index: 2, Title: "Suong mu", Goal: "Tien gan bi mat", EstimatedChapters: 5},
			},
		},
	}); err != nil {
		t.Fatalf("SaveLayeredOutline: %v", err)
	}
	if err := s.Outline.SaveCompass(domain.StoryCompass{
		EndingDirection: "Ven man su that co xua",
		EstimatedScale:  "Du kien 3 tap",
	}); err != nil {
		t.Fatalf("SaveCompass: %v", err)
	}
	if err := s.World.SaveStyleRules(domain.WritingStyleRules{
		Volume: 1,
		Arc:    1,
		Prose:  []string{"Giu ve lanh lung tiet che"},
	}); err != nil {
		t.Fatalf("SaveStyleRules: %v", err)
	}
	if err := s.RunMeta.SetPlanningTier(domain.PlanningTierLong); err != nil {
		t.Fatalf("SetPlanningTier: %v", err)
	}

	tool := NewContextTool(s, References{
		OutlineTemplate:   "Mau dai cuong",
		CharacterTemplate: "Mau nhan vat",
		LongformPlanning:  "Quy hoach truong thien",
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
			"style_rules": []string{"Kim che"},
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
{Chapter: 1, Title: "Loi moi", CoreEvent: "Truong lao ngam dua loi moi thu luyen noi mon", Scenes: []string{"Mat dam", "De lai lenh thu luyen"}},
{Chapter: 2, Title: "Dem truoc thu luyen", CoreEvent: "Lam Nghien chuan bi hoi dap loi moi thu luyen noi mon", Hook: "Ai dang thuc day thu luyen nay tu phia sau", Scenes: []string{"Sap xep manh moi", "Quyet dinh giu hen"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 8); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
{ID: "trial_invite", Description: "Muc dich that cua loi moi thu luyen noi mon", PlantedAt: 1, Status: "planted"},
{ID: "trial_mastermind", Description: "Ai dang thuc day thu luyen nay tu phia sau", PlantedAt: 1, Status: "planted"},
		{ID: "trial_rules", Description: "Tan quyển bia van quy tac thu luyen", PlantedAt: 1, Status: "planted"},
		{ID: "outer_disciple", Description: "Tranh chap no cu cua de tu ngoai mon", PlantedAt: 1, Status: "planted"},
		{ID: "elder_token", Description: "Nguon goc lenh bai trong tay truong lao", PlantedAt: 1, Status: "planted"},
		{ID: "hidden_gate", Description: "Duong ngam phia sau son mon", PlantedAt: 1, Status: "planted"},
		{ID: "trial_bet", Description: "Nguoi thao tung dang sau ban cuoc thu luyen", PlantedAt: 1, Status: "planted"},
	}); err != nil {
		t.Fatalf("SaveForeshadowLedger: %v", err)
	}
	if err := s.Drafts.SaveChapterPlan(domain.ChapterPlan{
		Chapter: 2,
Title:   "Dem truoc thu luyen",
		Goal:    "Quyet dinh co hoi dap loi moi hay khong",
		Contract: domain.ChapterContract{
PayoffPoints: []string{"Hoi dap loi moi thu luyen noi mon"},
			HookGoal:     "Nem ra ai dang thuc day thu luyen tu phia sau",
		},
	}); err != nil {
		t.Fatalf("SaveChapterPlan: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter:        1,
		Scope:          "chapter",
		Verdict:        "polish",
		Summary:        "Tuyen chinh khoi dong xong, nhung tiem an chua du ro rang.",
		ContractStatus: "partial",
		ContractMisses: []string{"Chua ro rang gieo loi moi thu luyen noi mon"},
		Issues: []domain.ConsistencyIssue{
			{Type: "hook", Severity: "warning", Description: "Moc neo cuoi chuong chua du cu the"},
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
			StoryThreads  []domain.RecallItem `json:"story_threads"`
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
	if !containsRecallSummary(payload.Selected.StoryThreads, "Loi moi thu luyen noi mon") {
		t.Fatalf("expected story thread recall to mention invite, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "Thuc day thu luyen nay") {
		t.Fatalf("expected story thread recall to mention trial mastermind, got %+v", payload.Selected.StoryThreads)
	}
	if containsRecallSummary(payload.Selected.StoryThreads, "Tan quyển bia van quy tac thu luyen") {
		t.Fatalf("expected weak-overlap foreshadow to stay out, got %+v", payload.Selected.StoryThreads)
	}
	if containsRecallSummary(payload.Selected.StoryThreads, "De nghi xem lai chuong") {
		t.Fatalf("expected related_chapters not to be duplicated into story_threads, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.ReviewLessons, "contract thieu muc") {
		t.Fatalf("expected review lesson recall to mention contract miss, got %+v", payload.Selected.ReviewLessons)
	}
	if !strings.Contains(payload.Summary, "Day truyen thu hoi:") || !strings.Contains(payload.Summary, "Xem xet thu hoi:") {
		t.Fatalf("expected loading summary to report selected memory, got %q", payload.Summary)
	}
}

// tiem an lau chua thu hoi ngay ca khi khong tuong quan voi tu khoa chuong hien tai, cung nen duoc dien tai theo tuoi vao story_threads——
// day chinh la diem mu cua viec thu hoi theo tuong quan (day truyen treo co don qua lau nhung khong gap tu khoa o chuong nay).
// tiem an vua trong (tuoi duoi nguong) khong nen bi nhan nham la "chua thu hoi".
func TestContextToolSelectedMemorySurfacesAgingForeshadow(t *testing.T) {
	dir := t.TempDir()
	s := store.NewStore(dir)
	if err := s.Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
	// chu de chuong hien tai khong lien quan den bat ky tiem an nao, dam bao thu hoi theo tuong quan la rong, chi con dien tai theo tuoi co hieu luc.
	if err := s.Outline.SaveOutline([]domain.OutlineEntry{
		{Chapter: 50, Title: "Dich benh", CoreEvent: "Lam Nghien cuu chua benh nhan dich tai y quan thanh nam", Scenes: []string{"Sao thuoc", "Phong toa pho phuong"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 60); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	// 6 tiem an dat nguong thu hoi; 2 tiem an truoc tuoi ≥30 (lau chua thu hoi), 4 tiem an sau tuoi <30 (gan day).
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "ancient_seal", Description: "Khe nut phong an thuong co", PlantedAt: 3, Status: "planted"},
		{ID: "lost_bloodline", Description: "Nguon goc huyet mach that lac cua nhan vat chinh", PlantedAt: 5, Status: "advanced"},
		{ID: "market_feud", Description: "Cai va o cho dem qua", PlantedAt: 47, Status: "planted"},
		{ID: "rumor_a", Description: "Tin van gan day A", PlantedAt: 48, Status: "planted"},
		{ID: "rumor_b", Description: "Tin van gan day B", PlantedAt: 48, Status: "planted"},
		{ID: "rumor_c", Description: "Tin van gan day C", PlantedAt: 49, Status: "planted"},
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

	// Hai tiem an treo lau nen duoc dien lai, kem danh dau tuoi "chua thu hoi".
	if !containsRecallSummary(payload.Selected.StoryThreads, "Khe nut phong an thuong co") {
		t.Fatalf("expected aging foreshadow to surface despite no relevance, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "Huyet mach that lac") {
		t.Fatalf("expected second aging foreshadow to surface, got %+v", payload.Selected.StoryThreads)
	}
	if !containsRecallSummary(payload.Selected.StoryThreads, "chua thu hoi") {
		t.Fatalf("expected aging item to carry overdue annotation, got %+v", payload.Selected.StoryThreads)
	}
	// tiem an gan day (tuoi <30 va khong tuong quan) khong nen duoc dien lai.
	if containsRecallSummary(payload.Selected.StoryThreads, "Cai va o cho dem qua") {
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
		{Chapter: 1, Title: "Khoi dau", CoreEvent: "Cau chuyen bat dau"},
		{Chapter: 2, Title: "Thuc day", CoreEvent: "Tru chinh tiep tuc thuc day"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 6); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter: 1,
		Scope:   "global",
		Verdict: "polish",
		Summary: "Thuc day toan cuc dat chuan, nhung bieu dat muc tieu nhan vat van chua du on dinh.",
		Issues: []domain.ConsistencyIssue{
			{Type: "character", Severity: "warning", Description: "bieu dat muc tieu nhan vat chinh chua du on dinh"},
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
	if !containsRecallSummary(payload.Selected.ReviewLessons, "bieu dat muc tieu nhan vat chinh chua du on dinh") {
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
		{Chapter: 1, Title: "Khoi the", CoreEvent: "Cau chuyen khoi the"},
		{Chapter: 2, Title: "Thuc day", CoreEvent: "Tiep tuc thuc day"},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 4); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
		{ID: "small_1", Description: "tiem an nho thu nhat", PlantedAt: 1, Status: "planted"},
		{ID: "small_2", Description: "tiem an nho thu hai", PlantedAt: 1, Status: "planted"},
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
		{Chapter: 1, Title: "Loi moi", CoreEvent: "Truong lao ngam dua loi moi thu luyen noi mon"},
		{Chapter: 2, Title: "Dem truoc thu luyen", CoreEvent: "Lam Nghien chuan bi hoi dap loi moi thu luyen noi mon", Scenes: []string{"Sap xep manh moi", "Quyet dinh giu hen"}},
	}); err != nil {
		t.Fatalf("SaveOutline: %v", err)
	}
	if err := s.Progress.Init("test", 8); err != nil {
		t.Fatalf("InitProgress: %v", err)
	}
	if err := s.World.SaveForeshadowLedger([]domain.ForeshadowEntry{
{ID: "trial_invite", Description: "Muc dich that cua loi moi thu luyen noi mon", PlantedAt: 1, Status: "planted"},
		{ID: "trial_rules", Description: "Tan quyển bia van quy tac thu luyen", PlantedAt: 1, Status: "planted"},
		{ID: "outer_disciple", Description: "Tranh chap no cu cua de tu ngoai mon", PlantedAt: 1, Status: "planted"},
		{ID: "elder_token", Description: "Nguon goc lenh bai trong tay truong lao", PlantedAt: 1, Status: "planted"},
		{ID: "hidden_gate", Description: "Duong ngam phia sau son mon", PlantedAt: 1, Status: "planted"},
		{ID: "trial_bet", Description: "Nguoi thao tung dang sau ban cuoc thu luyen", PlantedAt: 1, Status: "planted"},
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
	if err := s.Progress.SetPendingRewrites([]int{2}, "Nhip dieu keo dai le the, can nen nua dau"); err != nil {
		t.Fatalf("SetPendingRewrites: %v", err)
	}
	if err := s.World.SaveReview(domain.ReviewEntry{
		Chapter: 2,
		Scope:   "chapter",
		Verdict: "rewrite",
		Summary: "Nua dau tao nen qua dai, xung dot mai khong xuat hien.",
		Issues: []domain.ConsistencyIssue{
			{Type: "pacing", Severity: "error", Description: "2000 chu dau khong co thuc day"},
		},
		ContractMisses: []string{"Chua thuc hien khai mac thu luyen"},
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
	if got := brief["reason"]; got != "Nhip dieu keo dai le the, can nen nua dau" {
		t.Fatalf("expected rewrite reason, got %v", got)
	}
	if got, _ := brief["review_summary"].(string); !strings.Contains(got, "tao nen qua dai") {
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
	if _, err := s.Directives.Add(domain.UserDirective{Text: "Ty le doi thoai tang len", Chapter: 2, TotalChapters: 3}); err != nil {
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
		if entry["text"] != "Ty le doi thoai tang len" || entry["at_chapter"] != float64(2) || entry["at_total_chapters"] != float64(3) {
			t.Errorf("[%s] unexpected directive entry: %v", name, entry)
		}
		if _, hasCreatedAt := entry["created_at"]; hasCreatedAt {
			t.Errorf("[%s] created_at la thong tin kiem tra, khong nen dua vao LLM", name)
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
	// danh sach trong cung dua vao [] (truong on dinh, theo tien le user_rules), khong the la null/thieu
	directives, ok := working["user_directives"].([]any)
	if !ok {
		t.Fatalf("expected stable empty array, got %T", working["user_directives"])
	}
	if len(directives) != 0 {
		t.Errorf("expected empty list, got %v", directives)
	}
}
