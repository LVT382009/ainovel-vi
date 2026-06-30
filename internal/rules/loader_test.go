package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// TestLoad_ThreeLayers xác minh Default + Global + Project 三层在升序trong各就各位.
func TestLoad_ThreeLayers(t *testing.T) {
	rulesFS := fstest.MapFS{
		"default.md": {Data: []byte("---\nchapter_words: 3000-6000\n---\n")},
	}
	tmp := t.TempDir()
	globalDir := filepath.Join(tmp, "rules")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	projectDir := filepath.Join(tmp, "project-rules")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "global.md"), []byte("---\nforbidden_chars:\n - \" — — \"\n---\n# toàn cụcsở thích\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "project.md"), []byte("---\nchapter_words: 4000-8000\n---\n# dự ánsở thích\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	layers := Load(LoadOptions{
		RulesFS: rulesFS,
		HomeRulesDir: globalDir,
		ProjectRulesDir: projectDir,
	})

	if len(layers) != 3 {
		t.Fatalf("expected 3 layers, got %d: %+v", len(layers), layers)
	}
	expectKinds := []SourceKind{SourceDefault, SourceGlobal, SourceProject}
	for i, want := range expectKinds {
		if layers[i].Kind != want {
			t.Errorf("layer[%d].Kind=%v, want %v", i, layers[i].Kind, want)
		}
	}
	// Merge sau project chapter_words 应胜出
	b := Merge(layers)
	if b.Structured.ChapterWords == nil || b.Structured.ChapterWords.Min != 4000 {
		t.Errorf("project chapter_words should win, got %+v", b.Structured.ChapterWords)
	}
	// global 贡献 forbidden_chars 在 project chưakhai báo时保留
	if len(b.Structured.ForbiddenChars) != 1 || b.Structured.ForbiddenChars[0] != " — — " {
		t.Errorf("global forbidden_chars should propagate, got %v", b.Structured.ForbiddenChars)
	}
	if !strings.Contains(b.Preferences, "toàn cụcsở thích") || !strings.Contains(b.Preferences, "dự ánsở thích") {
		t.Errorf("merged preferences missing body: %q", b.Preferences)
	}
}

func TestLoad_GenreFieldIsPassThrough(t *testing.T) {
	// Phase 1.1:genre 仅作trường透传，không再kích hoạt assets/rules/genres/ tải.
	// 即使 fs 里放了 genres/xianxia.md 也không会được读出.
	rulesFS := fstest.MapFS{
		"default.md": {Data: []byte("")},
		"genres/xianxia.md": {Data: []byte("---\nforbidden_chars:\n - \" — — \"\n---\n")},
	}
	tmp := t.TempDir()
	projectDir := filepath.Join(tmp, "project-rules")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "project.md"), []byte("---\ngenre: xianxia\n---\n"), 0644); err != nil {
		t.Fatal(err)
	}

	layers := Load(LoadOptions{
		RulesFS: rulesFS,
		ProjectRulesDir: projectDir,
	})

	// 期望仅 default + project，không có genre 层
	if len(layers) != 2 {
		t.Fatalf("expected 2 layers (no genre loading), got %d: %+v", len(layers), layers)
	}
	b := Merge(layers)
	if b.Structured.Genre != "xianxia" {
		t.Errorf("genre field should be passed through, got %q", b.Structured.Genre)
	}
	// genre tệpchưađượctải → không应有 " — — " 来自题材tệp
	if len(b.Structured.ForbiddenChars) != 0 {
		t.Errorf("genres/*.md must not be auto-loaded in Phase 1.1, got %v", b.Structured.ForbiddenChars)
	}
}

func TestLoad_NilFSDoesNotPanic(t *testing.T) {
	// 入参全空:không崩，trả về空 layers
	layers := Load(LoadOptions{})
	if len(layers) != 0 {
		t.Errorf("expected 0 layers, got %d", len(layers))
	}
}

func TestLoad_OnlyDefault(t *testing.T) {
	// 仅dự án内置mặc địnhquy tắckhả dụng，用户两个tệp都缺
	rulesFS := fstest.MapFS{
		"default.md": {Data: []byte("---\nchapter_words: 3000-6000\n---\n")},
	}
	layers := Load(LoadOptions{RulesFS: rulesFS})
	if len(layers) != 1 || layers[0].Kind != SourceDefault {
		t.Errorf("expected only default layer, got %+v", layers)
	}
}

// TestLoad_GlobalDirScansAllMarkdown xác minh global thư mục下多个 .md 都đượctải，
// 按tệp名字典序hợp nhất(sau者覆盖trước者)，非 .md tệpđượcphớt lờ.
func TestLoad_GlobalDirScansAllMarkdown(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rules")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.md"), []byte("---\nchapter_words: 1000-2000\n---\n# A\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "b.md"), []byte("---\nchapter_words: 3000-4000\n---\n# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 非 .md tệp应đượcphớt lờ
	if err := os.WriteFile(filepath.Join(dir, "ignore.txt"), []byte("not a rule"), 0o644); err != nil {
		t.Fatal(err)
	}

	layers := Load(LoadOptions{HomeRulesDir: dir})
	if len(layers) != 2 {
		t.Fatalf("expected 2 global layers (a.md, b.md), got %d", len(layers))
	}
	for _, p := range layers {
		if p.Kind != SourceGlobal {
			t.Errorf("dir files should be SourceGlobal, got %v", p.Kind)
		}
	}
	// 字典序 a 在trước b 在sau，hợp nhấtsau b 覆盖 a
	b := Merge(layers)
	if b.Structured.ChapterWords == nil || b.Structured.ChapterWords.Min != 3000 {
		t.Errorf("later file (b.md) should win on chapter_words, got %+v", b.Structured.ChapterWords)
	}
	if !strings.Contains(b.Preferences, "# A") || !strings.Contains(b.Preferences, "# B") {
		t.Errorf("both files' preferences should be merged, got %q", b.Preferences)
	}
}

// TestLoad_GlobalDirMissing xác minh global thư mụckhông存在时静默bỏ qua.
func TestLoad_GlobalDirMissing(t *testing.T) {
	layers := Load(LoadOptions{HomeRulesDir: filepath.Join(t.TempDir(), "does-not-exist")})
	if len(layers) != 0 {
		t.Errorf("missing global dir should yield 0 layers, got %d", len(layers))
	}
}

// TestLoad_GlobalDirIgnoresHiddenAndSubdirs 锁死:ẩn/biên tập器tạm thờitệp(. 开头)đượcphớt lờ,
// 子thư mụckhôngđệ quy — — 防止脏tệp二进制内容当sở thíchnội dung chính注入 LLM.
func TestLoad_GlobalDirIgnoresHiddenAndSubdirs(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rules")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "real.md"), []byte("---\nchapter_words: 3000-6000\n---\n# real\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// macOS AppleDouble / emacs 锁 / 普通ẩntệp — — 都该đượcphớt lờ
	for _, dirty := range []string{"._real.md", ".#lock.md", ".hidden.md"} {
		if err := os.WriteFile(filepath.Join(dir, dirty), []byte("\x00binary garbage\x00"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// 子thư mục里 .md không该đượcđệ quy
	if err := os.WriteFile(filepath.Join(dir, "sub", "nested.md"), []byte("---\nchapter_words: 1-2\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	layers := Load(LoadOptions{HomeRulesDir: dir})
	if len(layers) != 1 {
		t.Fatalf("expected only real.md loaded (hidden/dirty/subdir ignored), got %d layers", len(layers))
	}
	if layers[0].Source != filepath.Join(dir, "real.md") {
		t.Errorf("loaded wrong file: %s", layers[0].Source)
	}
	if b := Merge(layers); strings.Contains(b.Preferences, "garbage") || strings.Contains(b.Preferences, "\x00") {
		t.Errorf("dirty file content leaked into preferences: %q", b.Preferences)
	}
}

// TestLoad_GlobalDirIsFileExposesConflict xác minh rules đường dẫn误建成tệp(非thư mục)时
// 暴露 conflict 而非静默吞错 — — với单tệp IO lỗi容错khế ướcnhất quán.
func TestLoad_GlobalDirIsFileExposesConflict(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(p, []byte("oops, should be a dir"), 0o644); err != nil {
		t.Fatal(err)
	}
	layers := Load(LoadOptions{HomeRulesDir: p})
	if len(layers) != 1 || len(layers[0].Conflicts) == 0 {
		t.Fatalf("expected 1 layer carrying a conflict, got %+v", layers)
	}
	if layers[0].Conflicts[0].Kind != ConflictParseError {
		t.Errorf("expected ConflictParseError, got %v", layers[0].Conflicts[0].Kind)
	}
}

// TestEnsureRulesDirAt xác minh备好thư mục + README.txt:ghigiải thích,始终覆盖为mới nhấtbản mẫu，
// 且 README.txt(非 .md)không会được loader 当成quy tắc.
func TestEnsureRulesDirAt(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "rules")
	if err := ensureRulesDirAt(dir); err != nil {
		t.Fatal(err)
	}
	readme := filepath.Join(dir, "README.txt")
	data, err := os.ReadFile(readme)
	if err != nil {
		t.Fatalf("README.txt should be written: %v", err)
	}
	if !strings.Contains(string(data), "front matter") {
		t.Errorf("README.txt missing guidance, got %q", data)
	}

	// 始终覆盖为mới nhấtbản mẫu:旧phiên bản写过时文案(如đường dẫn仍是 ./rules.md)再次 ensure 时đượclàm mới
	if err := os.WriteFile(readme, []byte("旧phiên bản写 ./rules.md 文案"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ensureRulesDirAt(dir); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.ReadFile(readme); string(again) != homeRulesReadme {
		t.Errorf("README.txt should be refreshed to latest template, got %q", again)
	}

	// README.txt khôngđược当quy tắc(loader 只扫 .md)
	if layers := Load(LoadOptions{HomeRulesDir: dir}); len(layers) != 0 {
		t.Errorf("README.txt must not be loaded as a rule, got %d layers", len(layers))
	}
}

// TestDefaultProjectRulesDir 锁死dự án级quy tắcthư mụcphản chiếutoàn cục:./.ainovel/rules/.
func TestDefaultProjectRulesDir(t *testing.T) {
	proj := filepath.Join("/tmp", "demo-book")
	want := filepath.Join(proj, ".ainovel", "rules")
	if got := DefaultProjectRulesDir(proj); got != want {
		t.Errorf("DefaultProjectRulesDir=%q, want %q", got, want)
	}
	if got := DefaultProjectRulesDir(""); got != "" {
		t.Errorf("空dự án根应trả về空串，得到 %q", got)
	}
}

// TestDefaultOptions_LoadsProjectRulesFromDotAinovel đầu-cuốixác minh:
// DefaultOptions 把 cwd 下 ./.ainovel/rules/ 接进 SourceProject 来源.
func TestDefaultOptions_LoadsProjectRulesFromDotAinovel(t *testing.T) {
	proj := t.TempDir()
	t.Chdir(proj)
	rulesDir := filepath.Join(proj, ".ainovel", "rules")
	if err := os.MkdirAll(rulesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rulesDir, "book.md"), []byte("---\nchapter_words: 4000-8000\n---\n# 本书sở thích\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	rulesFS := fstest.MapFS{"default.md": {Data: []byte("---\nchapter_words: 3000-6000\n---\n")}}
	layers := Load(DefaultOptions(rulesFS))

	var got *Parsed
	for i := range layers {
		if layers[i].Kind == SourceProject {
			got = &layers[i]
		}
	}
	if got == nil {
		t.Fatalf("应từ ./.ainovel/rules/ tải到dự ánquy tắc层，得到 %+v", layers)
	}
	if b := Merge(layers); b.Structured.ChapterWords == nil || b.Structured.ChapterWords.Min != 4000 {
		t.Errorf("dự ánquy tắc应覆盖mặc định chapter_words，得到 %+v", b.Structured.ChapterWords)
	}
}
