package imp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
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
			Role:      agentcore.RoleAssistant,
			Content:   []agentcore.ContentBlock{agentcore.TextBlock(m.out)},
			Timestamp: time.Now(),
		},
	}, nil
}

const validEnvelope = `=== PREMISE ===
	# Sach Thu Cong Do

	## The loai va sac thai
	Hien dai do thi suy an

	## Xung dot cot loi
	Nha bao truy vet vu mat tich lien hoan

	## Muc tieu nhan vat chinh
	Tim ra thu pham va tu chung minh su trong sach

	## Huong ket
	Su ton phan tich, nhan vat quyet doan

	## Khu vuc cam viet
	Hiem huyet tim kiem, vuot thuc te

	## Diem ban khac biet
	- Ke tu lay chung truyen thuy
	- Goc nhin phu nu

	## Loi thoai khac biet
	Tat ca nguoi mat tich deu ho "Tran"

	## Loi hua cot loi thanh toan
	Theo doi den cuoi co the trai nghim toan bo giai doan suy an giai ma

	=== CHARACTERS ===
	[
	  {"name":"Lam Van","role":"nhan vat chinh","description":"nha bao doc lap","arc":"giai doan dau bi dong truy an, giai doan sau chu dong xuat kich","traits":["nhay ben","kien tri"]},
	  {"name":"Tran Cam","role":"phan dien","description":"thu pham tham hau","arc":"giai doan dau an giau, giai doan sau lo len","traits":["lanh lung","tan bao"]}
	]

	=== WORLD_RULES ===
	[
	  {"category":"society","rule":"boi canh do thi hien dai, he thong canh sat day du","boundary":"khong sieu nhien"}
	]

	=== LAYERED_OUTLINE ===
	[
	  {
	    "index":1,
	    "title":"Nghi Van Mat Tich",
	    "theme":"nha bao truy vet vu mat tich lien hoan",
	    "arcs":[
	      {
	        "index":1,
	        "title":"Khoi Dieu Tra",
	        "goal":"Lam Van nhan an va khoa dinh dau vet Tran",
	        "chapters":[
	          {"title":"Xuat An","core_event":"Lam Van nhan duoc cuoc tiep an danh","hook":"dau vet chi ve gia toc Tran","scenes":["toa soan","quan ca phe"]},
	          {"title":"Theo Dau Vet","core_event":"Lam Van tham gia dinh nguoi mat tich","hook":"phat hien ky hieu te chung giong nhau","scenes":["nha cu","luu tru tu lieu"]}
	        ]
	      }
	    ]
	  }
	]

	=== COMPASS ===
	open_threads:
	  - Lam Van nhan duoc thu an danh tu ai?
	  - Tai sao tat ca nguoi mat tich deu ho Tran?
	`

func TestReverseFoundation_ParsesValid(t *testing.T) {
	llm := &mockLLM{out: validEnvelope}
	chapters := []Chapter{
		{Title: "Xuat An", Content: "Lam Van mo thu an danh..."},
		{Title: "Theo Dau Vet", Content: "Coc a thi va canh cua ngoi nha cu..."},
	}
	got, err := ReverseFoundation(context.Background(), llm, "system prompt with ${chapter_count}", chapters)
	if err != nil {
		t.Fatalf("ReverseFoundation: %v", err)
	}
	if !strings.HasPrefix(got.Premise, "# Sach Thu Cong Do") {
		t.Errorf("premise head: %q", got.Premise[:20])
	}
	if len(got.Characters) != 2 || got.Characters[0].Name != "Lam Van" {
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
	if !strings.Contains(llm.got[1].TextContent(), "Lam Van mo thu an danh") {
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
	if prog.NovelName != "Sach Thu Cong Do" {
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
