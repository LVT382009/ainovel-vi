package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

const configDirName = ".ainovel"

// DefaultConfigPath trả vềtoàn cụccấu hìnhtệpđường dẫn ~/.ainovel/config.json.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, configDirName, "config.json")
}

// DefaultConfigDir trả về ~/.ainovel thư mụcđường dẫn;取không到家thư mục时trả về空chuỗi ký tự.
// 仅用于读/写khôngcưỡng bức存在tệp(如modelbộ đệm)，không会tự độngtạothư mục.
func DefaultConfigDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, configDirName)
}

// configDir trả về ~/.ainovel thư mụcđường dẫn，không存在时tạo.
func configDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dir := filepath.Join(home, configDirName)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}
	return dir, nil
}

// projectConfigPath trả vềdự án级cấu hìnhtệp相对đường dẫn ./.ainovel/config.json.
// dự án级 dotdir phản chiếutoàn cục ~/.ainovel/，复用同一个 configDirName;相对 cwd phân tích.
func projectConfigPath() string {
	return filepath.Join(configDirName, "config.json")
}

// LoadConfig 按ưu tiêntải并hợp nhấtcấu hình:
// 1. ~/.ainovel/config.json(toàn cục)
// 2. ./.ainovel/config.json(dự án级覆盖)
// 3. flagPath 指定đường dẫn(cao nhấtưu tiên)
func LoadConfig(flagPath string) (Config, error) {
	var cfg Config

	// 1. toàn cụccấu hình.它是thấp nhấtưu tiên基底，坏tệphạ cấp为cảnh báo而非阻断 — — 可đượcdự án级
	// / --config 覆盖;硬thất bại会把"坏toàn cục + có hiệu lực --config"用户挡在门外，
	// vi phạm --config"我minh bạch指定这个"语义.
	if p := DefaultConfigPath(); p != "" {
		global, found, err := loadOptionalJSON(p)
		switch {
		case err != nil:
			slog.Warn("toàn cụccấu hìnhphân tíchthất bại，đãphớt lờ(可đượcdự án级/--config 覆盖)", "module", "config", "path", p, "err", err)
		case found:
			cfg = global
		}
	}

	// 2. dự án级覆盖.坏tệp fail loud:用户在hiện tạithư mụcchủ động放cấu hình，静默吞掉会让
	// "配了không生效"không cótừ排查(issue #37).
	project, found, err := loadOptionalJSON(projectConfigPath())
	if err != nil {
		return cfg, fmt.Errorf("dự án级cấu hình ./.ainovel/config.json phân tíchthất bại(请kiểm tra JSON 语法): %w", err)
	}
	if found {
		cfg = mergeConfig(cfg, project)
	}

	// 3. CLI flag 覆盖
	if flagPath != "" {
		override, err := loadJSONFile(flagPath)
		if err != nil {
			return cfg, fmt.Errorf("load config %s: %w", flagPath, err)
		}
		cfg = mergeConfig(cfg, override)
	}

	return cfg, nil
}

// loadOptionalJSON đọc一个tùy chọncấu hìnhtệp:
// - tệpkhông存在 → (zero, false, nil)，由调用方决定用mặc định/tầng trên值
// - tệp存在但phân tíchthất bại → trả vềlỗi(không再静默吞掉 — — 否则用户cấu hình"配了không生效"
// 却không cótừ排查，正是 issue #37 根因)
func loadOptionalJSON(path string) (Config, bool, error) {
	cfg, err := loadJSONFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, false, nil
		}
		return Config{}, false, err
	}
	return cfg, true, nil
}

// LoadConfigFile đọc单个 JSON cấu hìnhtệp，ủng hộ // 行chú thích.
// không做任何hợp nhất，仅trả về该tệp自身cấu hình.tệpkhông存在时trả vềlỗi.
func LoadConfigFile(path string) (Config, error) {
	return loadJSONFile(path)
}

// loadJSONFile đọc JSON cấu hìnhtệp，ủng hộ // 行chú thích.
// tệpkhông存在时trả vềlỗi(由调用方决定是否phớt lờ).
func loadJSONFile(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	cleaned := stripJSONComments(data)
	var cfg Config
	if err := json.Unmarshal(cleaned, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", path, err)
	}
	return cfg, nil
}

// mergeConfig sẽ overlay hợp nhất到 base 上.非零值trường覆盖，map 按 key hợp nhất.
func mergeConfig(base, overlay Config) Config {
	if overlay.Provider != "" {
		base.Provider = overlay.Provider
	}
	if overlay.ModelName != "" {
		base.ModelName = overlay.ModelName
	}
	if overlay.Thinking != "" {
		base.Thinking = overlay.Thinking
	}
	if overlay.Style != "" {
		base.Style = overlay.Style
	}
	if overlay.ContextWindow > 0 {
		base.ContextWindow = overlay.ContextWindow
	}

	// Providers: overlay key 覆盖 base 同名 key
	if len(overlay.Providers) > 0 {
		if base.Providers == nil {
			base.Providers = make(map[string]ProviderConfig)
		}
		for k, v := range overlay.Providers {
			existing := base.Providers[k]
			if v.Type != "" {
				existing.Type = v.Type
			}
			if v.APIKey != "" {
				existing.APIKey = v.APIKey
			}
			if v.BaseURL != "" {
				existing.BaseURL = v.BaseURL
			}
			if len(v.Models) > 0 {
				existing.Models = append([]string(nil), v.Models...)
			}
			if len(v.ExtraBody) > 0 {
				existing.ExtraBody = cloneMap(v.ExtraBody)
			}
			if len(v.Extra) > 0 {
				existing.Extra = cloneMap(v.Extra)
			}
			base.Providers[k] = existing
		}
	}

	// Roles: overlay key 覆盖 base 同名 key
	if len(overlay.Roles) > 0 {
		if base.Roles == nil {
			base.Roles = make(map[string]RoleConfig)
		}
		for k, v := range overlay.Roles {
			existing := base.Roles[k]
			if v.Provider != "" {
				existing.Provider = v.Provider
			}
			if v.Model != "" {
				existing.Model = v.Model
			}
			if len(v.Fallbacks) > 0 {
				existing.Fallbacks = append([]ModelRef(nil), v.Fallbacks...)
			}
			if v.Thinking != "" {
				existing.Thinking = v.Thinking
			}
			base.Roles[k] = existing
		}
	}

	// Budget / Notify:整块覆盖(dự án级预算/cảnh báo是độc lậpchính sáchkhai báo，khôngvớitoàn cục逐trườngnối)
	if overlay.Budget != (BudgetConfig{}) {
		base.Budget = overlay.Budget
	}
	if overlay.Notify.Enabled != nil || overlay.Notify.Command != "" || len(overlay.Notify.Events) > 0 {
		base.Notify = overlay.Notify
	}

	return base
}

func cloneMap(m map[string]any) map[string]any {
	if len(m) == 0 {
		return nil
	}
	c := make(map[string]any, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

// stripJSONComments 去除 JSON trong // 行chú thích，跟踪引号trạng thái避免误删chuỗi ký tự内容.
func stripJSONComments(data []byte) []byte {
	out := make([]byte, 0, len(data))
	inString := false
	escaped := false

	for i := 0; i < len(data); i++ {
		b := data[i]

		if escaped {
			out = append(out, b)
			escaped = false
			continue
		}

		if inString {
			out = append(out, b)
			if b == '\\' {
				escaped = true
			} else if b == '"' {
				inString = false
			}
			continue
		}

		// không在chuỗi ký tự内
		if b == '"' {
			inString = true
			out = append(out, b)
			continue
		}

		// phát hiện // chú thích
		if b == '/' && i+1 < len(data) && data[i+1] == '/' {
			// 跳到行尾
			for i < len(data) && data[i] != '\n' {
				i++
			}
			if i < len(data) {
				out = append(out, '\n')
			}
			continue
		}

		out = append(out, b)
	}

	return out
}

// WriteStartupError 把khởi động期致命lỗithêm vàoghi ~/.ainovel/last-error.log，并trả về
// 该tệpđường dẫn(best-effort，thất bại时trả về空chuỗi ký tự).nhấp đôikhởi động时控制台窗口会随tiến trình
// thoát立即đóng,lỗi一闪而过，ghi xuống是这类用户事sau追溯唯一途径.
func WriteStartupError(msg string) string {
	dir := DefaultConfigDir()
	if dir == "" {
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	path := filepath.Join(dir, "last-error.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err := fmt.Fprintf(f, "[%s] %s\n", time.Now().Format(time.RFC3339), msg); err != nil {
		return ""
	}
	return path
}

// SaveConfig sẽcấu hìnhghi指定đường dẫn(JSON định dạng，thụt lề美化).
func SaveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
