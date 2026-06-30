package imp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/store"
)

type mockLLM struct {
	out string
	err error
	got []agentcore.Message
}

func (m *mockLLM) Generate(_ context.Context, msgs []agentcore.Message, _ []agentcore.ToolSpec, _ ...agentcore.CallOption) (*agentcore.LLMResponse, error) {
	m.got = msgs
	if m.err != nil {
		return nil, m.err
	}
	return &agentcore.LLMResponse{
		Message: agentcore.Message{
			Role: agentcore.RoleAssistant,
			Content: []agentcore.ContentBlock{agentcore.TextBlock(m.out)},
			Timestamp: time.Now(),
		},
	}, nil
}

const validEnvelope = `=== PREMISE ===
# Tên sách kiểm tra

## Chủ đề và sắc điệu
Hiện đại đô thị trinh thám

## Xung đột cốt lõi
Nhà báo truy án mất tích liên hoàn

## Mục tiêu nhân vật chính
找出真凶并自证清白

## kết方向
真相大白，主角抉择

## 写作禁区
血腥猎奇，跳脱thực tế

## khác biệt化卖点
- 双线thuật chuyện
- 女性góc nhìn

## khác biệt化móc nối
失踪者toàn bộ姓"陈"

## lõi兑现cam kết
追完能体验đầy đủ悬疑解谜

=== CHARACTERS ===
[
 {"name":"林晚","role":"主角","description":"độc lập记者","arc":"trước期được动追案，sau期chủ động出击","traits":["敏锐","固执"]},
 {"name":"陈沉","role":"反派","description":"幕sau凶手","arc":"trước期隐蔽，sau期暴露","traits":["冷静","残忍"]}
]

=== WORLD_RULES ===
[
 {"category":"society","rule":"现代都市背景，警力体系đầy đủ","boundary":"không超自然"}
]

=== LAYERED_OUTLINE ===
[
 {
 "index":1,
 "title":"失踪疑云",
 "theme":"记者追查连环失踪案",
 "arcs":[
 {
 "index":1,
 "title":"初查",
 "goal":"林晚接案并khóa陈姓线索",
 "chapters":[
 {"title":"初遇","core_event":"林晚收到vô danh爆料","hook":"线索指向陈姓家族","scenes":["biên tập部","咖啡馆"]},
 {"title":"循迹","core_event":"林晚走访失踪者家属","hook":"khám pháchung祭品ký hiệu","scenes":["旧宅","档案馆"]}
 ]
 }
 ]
 }
]

=== COMPASS ===
{
 "ending_direction":"真相大白，主角在揭露với自保间抉择",
 "open_threads":["陈姓家族祭品仪式真相","林晚清白指控"],
 "estimated_scale":"预计 20-40 章"
}
`

func TestReverseFoundation_ParsesValid(t *testing.T) {
	llm := &mockLLM{out: validEnvelope}
	chapters := []Chapter{
		{Title: "初遇", Content: "林晚翻开vô danh信..."},
		{Title: "循迹", Content: "她敲响那栋旧宅门..."},
	}
	got, err := ReverseFoundation(context.Background(), llm, "system prompt with ${chapter_count}", chapters)
	if err != nil {
		t.Fatalf("ReverseFoundation: %v", err)
	}
	if !strings.HasPrefix(got.Premise, "# Tên sách kiểm tra") {
		t.Errorf("premise head: %q", got.Premise[:20])
	}
	if len(got.Characters) != 2 || got.Characters[0].Name != "林晚" {
		t.Errorf("characters wrong: %+v", got.Characters)
	}
	if len(got.Volumes) != 1 || len(domain.FlattenOutline(got.Volumes)) != 2 {
		t.Errorf("volumes wrong: %+v", got.Volumes)
	}
	if got.Compass == nil || len(got.Compass.OpenThreads) == 0 {
		t.Errorf("compass should be parsed with open_threads: %+v", got.Compass)
	}
	if !strings.Contains(llm.got[0].TextContent(), "with 2") {
		t.Errorf("system prompt expected ${chapter_count}=2 substituted, got: %q",
			llm.got[0].TextContent())
	}
	if !strings.Contains(llm.got[1].TextContent(), "林晚翻开vô danh信") {
		t.Errorf("user prompt should contain chapter 1 content")
	}
}

func TestReverseFoundation_RejectsLengthMismatch(t *testing.T) {
	llm := &mockLLM{out: validEnvelope}
	chapters := []Chapter{
		{Title: "ch1", Content: "..."},
		{Title: "ch2", Content: "..."},
		{Title: "ch3", Content: "..."},
	}
	_, err := ReverseFoundation(context.Background(), llm, "x", chapters)
	if err == nil || !strings.Contains(err.Error(), "chapter count mismatch") {
		t.Fatalf("want chapter-count-mismatch error, got %v", err)
	}
}

func TestReverseFoundation_MissingTagFails(t *testing.T) {
	llm := &mockLLM{out: "=== PREMISE ===\n# x\n"}
	_, err := ReverseFoundation(context.Background(), llm,
		"x", []Chapter{{Title: "a", Content: "b"}})
	if err == nil || !strings.Contains(err.Error(), "missing required tags") {
		t.Fatalf("want missing-tags error, got %v", err)
	}
}

func TestParseFoundation_FencedJSONStripped(t *testing.T) {
	src := strings.ReplaceAll(validEnvelope,
		`=== CHARACTERS ===
[`,
		"=== CHARACTERS ===\n```json\n[",
	)
	src = strings.ReplaceAll(src, `]

=== WORLD_RULES ===`, "]\n```\n\n=== WORLD_RULES ===")
	got, err := parseFoundationOutput(src, 2)
	if err != nil {
		t.Fatalf("fenced parse: %v", err)
	}
	if len(got.Characters) != 2 {
		t.Errorf("characters: %+v", got.Characters)
	}
}

func TestPersistFoundation_PromotesPhaseToWriting(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Progress.Init("import-test", 0); err != nil {
		t.Fatalf("init progress: %v", err)
	}

	fr := mustParse(t, validEnvelope, 2)
	if err := PersistFoundation(context.Background(), st, domain.PlanningTierShort, fr); err != nil {
		t.Fatalf("PersistFoundation: %v", err)
	}

	prog, err := st.Progress.Load()
	if err != nil {
		t.Fatalf("load progress: %v", err)
	}
	if prog.Phase != domain.PhaseWriting {
		t.Errorf("phase: got %q want writing", prog.Phase)
	}
	if prog.TotalChapters != 2 {
		t.Errorf("total chapters: %d", prog.TotalChapters)
	}
	if !prog.Layered {
		t.Errorf("imported book must be layered so it can be continued/extended")
	}
	if c, _ := st.Outline.LoadCompass(); c == nil {
		t.Errorf("compass must be saved for continuation")
	}
	if prog.NovelName != "kiểm thử书名" {
		t.Errorf("novel name: %q", prog.NovelName)
	}
	if got := st.FoundationMissing(); len(got) != 0 {
		t.Errorf("foundation should be complete, missing: %v", got)
	}
}

func mustParse(t *testing.T, raw string, expect int) *FoundationResult {
	t.Helper()
	fr, err := parseFoundationOutput(raw, expect)
	if err != nil {
		t.Fatalf("parse helper: %v", err)
	}
	return fr
}
