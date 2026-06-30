package bootstrap

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/voocel/ainovel-cli/internal/errs"
)

const validGlobal = `{
 "provider": "openrouter",
 "model": "google/gemini-2.5-flash",
 "providers": { "openrouter": { "api_key": "sk-test-123456" } }
}`

// writeGlobal 在cách ly HOME 下ghitoàn cụccấu hình，并trả về该 HOME.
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
			t.Fatalf("write global: %v", err)
		}
	}
	return home
}

// writeProjectConfig 在hiện tại工作thư mục ./.ainovel/ 下ghidự án级cấu hình.
// 调用trước需先 t.Chdir 到mục tiêuthư mục.
func writeProjectConfig(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(".ainovel", 0o755); err != nil {
		t.Fatalf("mkdir .ainovel: %v", err)
	}
	if err := os.WriteFile(filepath.Join(".ainovel", "config.json"), []byte(content), 0o644); err != nil {
		t.Fatalf("write project: %v", err)
	}
}

// 根因 3:dự án级 ./.ainovel/config.json 存在但是坏 JSON，phải报错，không能静默吞掉trả lạitoàn cục.
func TestLoadConfig_CorruptProjectFailsLoud(t *testing.T) {
	writeGlobal(t, validGlobal)
	proj := t.TempDir()
	t.Chdir(proj)
	// 手抄示例多了个尾逗号 — — 最常见坏 JSON.
	writeProjectConfig(t, `{ "model": "x", }`)

	if _, err := LoadConfig(""); err == nil {
		t.Fatal("坏 ./.ainovel/config.json 应当报错，却được静默phớt lờ了")
	}
}

// toàn cục是thấp nhấtưu tiên基底:坏tệpkhông得阻断更高ưu tiên --config 覆盖(hồi quy守卫 — — 
// 上一版误把toàn cục也 fail-loud，导致"坏toàn cục + có hiệu lực --config"用户đượckhông có关tệp挡住).
func TestLoadConfig_CorruptGlobalDoesNotBlockOverride(t *testing.T) {
	writeGlobal(t, `{ not json`)
	proj := t.TempDir()
	t.Chdir(proj)
	good := filepath.Join(proj, "good.json")
	if err := os.WriteFile(good, []byte(validGlobal), 0o644); err != nil {
		t.Fatalf("write override: %v", err)
	}

	cfg, err := LoadConfig(good)
	if err != nil {
		t.Fatalf("坏toàn cụckhông应阻断có hiệu lực --config，得到: %v", err)
	}
	if cfg.Provider != "openrouter" {
		t.Errorf("应使用 --config 值，得到 provider=%q", cfg.Provider)
	}
}

// tệpkhông存在是正常情况(便携/首次)，không能报错.
func TestLoadConfig_MissingFilesNoError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home) // ~/.ainovel/config.json không存在
	t.Chdir(t.TempDir()) // 也没有 ./.ainovel/config.json

	if _, err := LoadConfig(""); err != nil {
		t.Fatalf("mấtcấu hìnhtệpkhông应报错，得到: %v", err)
	}
}

// 正常đường dẫn:toàn cục + dự án级hợp nhất生效.
func TestLoadConfig_ValidMergeWorks(t *testing.T) {
	writeGlobal(t, validGlobal)
	proj := t.TempDir()
	t.Chdir(proj)
	writeProjectConfig(t, `{
 "model": "google/gemini-2.5-pro",
 "thinking": "high",
 "roles": {
 "writer": {
 "provider": "openrouter",
 "model": "google/gemini-2.5-flash",
 "thinking": "low"
 }
 }
}`)

	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("có hiệu lựccấu hìnhkhông应报错: %v", err)
	}
	if cfg.Provider != "openrouter" {
		t.Errorf("provider 应保留toàn cục值 openrouter，得到 %q", cfg.Provider)
	}
	if cfg.ModelName != "google/gemini-2.5-pro" {
		t.Errorf("model 应đượcdự án级覆盖，得到 %q", cfg.ModelName)
	}
	if cfg.Thinking != "high" {
		t.Errorf("thinking 应đượcdự án级覆盖，得到 %q", cfg.Thinking)
	}
	if got := cfg.Roles["writer"].Thinking; got != "low" {
		t.Errorf("roles.writer.thinking 应đượcdự án级覆盖，得到 %q", got)
	}
}

func TestMergeConfig_ProviderExtraFields(t *testing.T) {
	base := Config{
		Provider: "openrouter",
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
		t.Fatalf("APIKey = %q, want inherited key", pc.APIKey)
	}
	if pc.BaseURL != "https://proxy.example.com/v1" {
		t.Fatalf("BaseURL = %q, want overlay URL", pc.BaseURL)
	}
	if _, ok := pc.ExtraBody["temperature"]; ok {
		t.Fatalf("ExtraBody should be replaced by overlay, got %#v", pc.ExtraBody)
	}
	if got := pc.ExtraBody["min_p"]; got != 0.05 {
		t.Fatalf("ExtraBody[min_p] = %#v, want 0.05", got)
	}
	if got := pc.Extra["user_agent"]; got != "override-client/1.0" {
		t.Fatalf("Extra[user_agent] = %#v, want override-client/1.0", got)
	}
	headers, ok := pc.Extra["headers"].(map[string]any)
	if !ok {
		t.Fatalf("Extra[headers] missing or invalid: %#v", pc.Extra["headers"])
	}
	if got := headers["X-Custom-Client"]; got != "ainovel" {
		t.Fatalf("Extra.headers[X-Custom-Client] = %#v, want ainovel", got)
	}
}

// 根因 2(issue #37 lõi复现):dự án级覆盖 provider 但没khai báo对应 providers 凭证，
// ValidateBase phải报 config lỗi(而非放行sau在更深处sập).
func TestValidateBase_ProviderOverrideWithoutCredentials(t *testing.T) {
	cfg := Config{
		Provider: "mimo",
		ModelName: "mimo-v2.5-pro",
		Providers: map[string]ProviderConfig{
			"openrouter": {APIKey: "sk-test-123456"},
		},
	}
	cfg.FillDefaults()
	err := cfg.ValidateBase()
	if err == nil {
		t.Fatal("provider 缺凭证应报错")
	}
	if !errors.Is(err, errs.ErrConfig) {
		t.Errorf("应包装 errs.ErrConfig，得到: %v", err)
	}
}

// 内置示例(go:embed config.example.jsonc)phải自洽:去chú thíchsau是hợp pháp JSON,
// 顶层 provider con trỏkhông悬空,且点破了“con trỏ”心智 — — 它是用户照抄样板，自己坏了就坑人.
func TestExampleConfigIsValidAndSelfConsistent(t *testing.T) {
	if exampleConfig == "" {
		t.Fatal("go:embed chưa生效，exampleConfig 为空")
	}
	var cfg Config
	if err := json.Unmarshal(stripJSONComments([]byte(exampleConfig)), &cfg); err != nil {
		t.Fatalf("内置示例去chú thíchsaukhông是hợp pháp JSON(用户照抄即坑): %v", err)
	}
	if cfg.Provider == "" || cfg.ModelName == "" {
		t.Fatal("示例应给出mặc định provider/model")
	}
	if _, ok := cfg.Providers[cfg.Provider]; !ok {
		t.Errorf("示例顶层 provider %q chưa指向 providers trong条目 — — con trỏmặt trước样板自己悬空了", cfg.Provider)
	}
	if !contains(exampleConfig, "con trỏ") {
		t.Error("示例应点破“provider 是con trỏ” — — 别让 #37 认知陷阱回潮")
	}
}

func TestWriteStartupError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	path := WriteStartupError("boom: provider not configured")
	if path == "" {
		t.Fatal("应trả vềghi xuốngđường dẫn")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("đọc last-error.log: %v", err)
	}
	if want := "boom: provider not configured"; !contains(string(data), want) {
		t.Errorf("nhật ký应chứa %q，实际: %s", want, data)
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
