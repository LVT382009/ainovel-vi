package bootstrap

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/errs"
)

const validGlobal = `{
  "provider": "openrouter",
  "model": "google/gemini-2.5-flash",
  "providers": { "openrouter": { "api_key": "sk-test-123456" } }
}`

// writeGlobal ghi cấu hình toàn cục dưới HOME cách ly, và trả về HOME đó.
func writeGlobal(t *testing.T, content string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".ainovel")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(content), 0o644); err != nil {
			t.Fatalf("ghi toàn cục: %v", err)
		}
	}
	return home
}

// writeProjectConfig ghi cấu hình cấp dự án dưới ./.ainovel/ của thư mục làm việc hiện tại.
// Cần t.Chdir đến thư mục mục tiêu trước khi gọi.
func writeProjectConfig(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(".ainovel", 0o755); err != nil {
		t.Fatalf("mkdir .ainovel: %v", err)
	}
	if err := os.WriteFile(filepath.Join(".ainovel", "config.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("ghi dự án: %v", err)
	}
}

// Nguyên nhân gốc 3: ./.ainovel/config.json cấp dự án tồn tại nhưng JSON hỏng, phải báo lỗi, không được nuốt im lặng rồi trở về toàn cục.
func TestLoadConfig_CorruptProjectFailsLoud(t *testing.T) {
	writeGlobal(t, validGlobal)
	proj := t.TempDir()
	t.Chdir(proj)
	// Viết tay ví dụ thiếu dấu phẩy——JSON hỏng phổ biến nhất.
	writeProjectConfig(t, `{ "model": "x", }`)

	if _, err := LoadConfig(""); err == nil {
		t.Fatal(". ./.ainovel/config.json hỏng đáng lẽ phải báo lỗi, nhưng lại bị nuốt im lặng")
	}
}

// Toàn cục là nền tảng ưu tiên thấp nhất: tệp hỏng không được chặn --config ghi đè ưu tiên cao hơn (bảo vệ hồi quy——
// phiên trước nhầm đưa toàn cục cũng fail-loud, khiến người dùng "toàn cục hỏng + --config hợp lệ" bị tệp không liên quan cản trở).
func TestLoadConfig_CorruptGlobalDoesNotBlockOverride(t *testing.T) {
	writeGlobal(t, `{ not json`)
	proj := t.TempDir()
	t.Chdir(proj)
	good := filepath.Join(proj, "good.json")
	if err := os.WriteFile(good, []byte(validGlobal), 0o644); err != nil {
		t.Fatalf("ghi ghi đè: %v", err)
	}

	cfg, err := LoadConfig(good)
	if err != nil {
		t.Fatalf("Toàn cục hỏng không nên chặn --config hợp lệ, nhận được: %v", err)
	}
	if cfg.Provider != "openrouter" {
		t.Errorf("Nên dùng giá trị --config, nhận được provider=%q", cfg.Provider)
	}
}

// Tệp không tồn tại là tình huống bình thường (xách tay/lần đầu), không được báo lỗi.
func TestLoadConfig_MissingFilesNoError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // ~/.ainovel/config.json không tồn tại
	t.Chdir(t.TempDir())   // Cũng không có ./.ainovel/config.json

	if _, err := LoadConfig(""); err != nil {
		t.Fatalf("Thiếu tệp cấu hình không nên báo lỗi, nhận được: %v", err)
	}
}

// Đường bình thường: toàn cục + cấp dự án hợp nhất có hiệu lực.
func TestLoadConfig_ValidMergeWorks(t *testing.T) {
	writeGlobal(t, validGlobal)
	proj := t.TempDir()
	t.Chdir(proj)
	writeProjectConfig(t, `{ "model": "google/gemini-2.5-pro" }`)

	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("Cấu hình hợp lệ không nên báo lỗi: %v", err)
	}
	if cfg.Provider != "openrouter" {
		t.Errorf("provider cần giữ giá trị toàn cục openrouter, nhận được %q", cfg.Provider)
	}
	if cfg.ModelName != "google/gemini-2.5-pro" {
		t.Errorf("model cần bị cấp dự án ghi đè, nhận được %q", cfg.ModelName)
	}
}

func TestMergeConfig_ProviderExtraFields(t *testing.T) {
	base := Config{
		Provider:  "openrouter",
		ModelName: "google/gemini-2.5-flash",
		Providers: map[string]ProviderConfig{
			"openrouter": {
				APIKey: "sk-test-123456",
				ExtraBody: map[string]any{
					"temperature": 0.8,
				},
				Extra: map[string]any{
					"user_agent": "base-client/1.0",
				},
			},
		},
	}
	overlay := Config{
		Providers: map[string]ProviderConfig{
			"openrouter": {
				BaseURL: "https://proxy.example.com/v1",
				ExtraBody: map[string]any{
					"min_p": 0.05,
				},
				Extra: map[string]any{
					"user_agent": "override-client/1.0",
					"headers": map[string]any{
						"X-Custom-Client": "ainovel",
					},
				},
			},
		},
	}

	cfg := mergeConfig(base, overlay)
	pc := cfg.Providers["openrouter"]
	if pc.APIKey != "sk-test-123456" {
		t.Fatalf("APIKey = %q, cần key kế thừa", pc.APIKey)
	}
	if pc.BaseURL != "https://proxy.example.com/v1" {
		t.Fatalf("BaseURL = %q, cần URL overlay", pc.BaseURL)
	}
	if _, ok := pc.ExtraBody["temperature"]; ok {
		t.Fatalf("ExtraBody đáng lẽ bị overlay thay thế, nhận được %#v", pc.ExtraBody)
	}
	if got := pc.ExtraBody["min_p"]; got != 0.05 {
		t.Fatalf("ExtraBody[min_p] = %#v, cần 0.05", got)
	}
	if got := pc.Extra["user_agent"]; got != "override-client/1.0" {
		t.Fatalf("Extra[user_agent] = %#v, cần override-client/1.0", got)
	}
	headers, ok := pc.Extra["headers"].(map[string]any)
	if !ok {
		t.Fatalf("Extra[headers] thiếu hoặc không hợp lệ: %#v", pc.Extra["headers"])
	}
	if got := headers["X-Custom-Client"]; got != "ainovel" {
		t.Fatalf("Extra.headers[X-Custom-Client] = %#v, cần ainovel", got)
	}
}

// Nguyên nhân gốc 2 (nhân tố tái hiện lõi issue #37): cấp dự án ghi đè provider nhưng không khai báo chứng nhận providers tương ứng,
// ValidateBase phải báo lỗi config (chứ không phải cho qua rồi sập sâu hơn).
func TestValidateBase_ProviderOverrideWithoutCredentials(t *testing.T) {
	cfg := Config{
		Provider:  "mimo",
		ModelName: "mimo-v2.5-pro",
		Providers: map[string]ProviderConfig{
			"openrouter": {APIKey: "sk-test-123456"},
		},
	}
	cfg.FillDefaults()
	err := cfg.ValidateBase()
	if err == nil {
		t.Fatal("Provider thiếu chứng nhận đáng lẽ phải báo lỗi")
	}
	if !errors.Is(err, errs.ErrConfig) {
		t.Errorf("Cần bọc errs.ErrConfig, nhận được: %v", err)
	}
}

// Ví dụ tích hợp sẵn (go:embed config.example.jsonc) phải tự xếp: bỏ chú thích là JSON hợp lệ,
// provider tầng đầu chỉ tới không lơ lửng, và phá vỡ "con trỏ" tâm lý——nó là khuôn người dùng sao chép,
// tự hỏng thì hại người.
func TestExampleConfigIsValidAndSelfConsistent(t *testing.T) {
	if exampleConfig == "" {
		t.Fatal("go:embed chưa có hiệu lực, exampleConfig rỗng")
	}
	var cfg Config
	if err := json.Unmarshal(stripJSONComments([]byte(exampleConfig)), &cfg); err != nil {
		t.Fatalf("Ví dụ tích hợp bỏ chú thích không phải JSON hợp lệ (người dùng sao chép là hỏng): %v", err)
	}
	if cfg.Provider == "" || cfg.ModelName == "" {
		t.Fatal("Ví dụ cần đưa ra provider/model mặc định")
	}
	if _, ok := cfg.Providers[cfg.Provider]; !ok {
		t.Errorf("Provider tầng đầu ví dụ %q không trỏ vào mục trong providers——con trỏ khuôn tự lơ lửng", cfg.Provider)
	}
	if !contains(exampleConfig, "con trỏ") && !contains(exampleConfig, "pointer") {
		t.Error("Ví dụ cần phá vỡ \"provider là con trỏ\"——đừng để bẫy nhận thức #37 quay lại")
	}
}

func TestWriteStartupError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := WriteStartupError("boom: provider not configured")
	if path == "" {
		t.Fatal("Cần trả về đường dẫn ghi xuống đĩa")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("Đọc last-error.log: %v", err)
	}
	if want := "boom: provider not configured"; !contains(string(data), want) {
		t.Errorf("Nhật ký cần chứa %q, thực tế: %s", want, data)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
