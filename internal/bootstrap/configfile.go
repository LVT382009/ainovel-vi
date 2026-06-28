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

// DefaultConfigPath trả về全局cấu hìnhtệpđường dẫn ~/.ainovel/config.json.
func DefaultConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, configDirName, "config.json")
}

// DefaultConfigDir trả về ~/.ainovel thư mụcđường dẫn;取không到家thư mục时trả về空字符串.
// 仅用于读/写không强制存在tệp（如modelbộ đệm），không会自动tạothư mục.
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

// projectConfigPath trả về项目级cấu hìnhtệp相对đường dẫn ./.ainovel/config.json.
// 项目级 dotdir 镜像全局 ~/.ainovel/，复用同一个 configDirName;相对 cwd 解析.
func projectConfigPath() string {
	return filepath.Join(configDirName, "config.json")
}

// LoadConfig 按ưu tiêntải并合并cấu hình:
//  1. ~/.ainovel/config.json（全局）
//  2. ./.ainovel/config.json（项目级覆盖）
//  3. flagPath 指定đường dẫn（最高ưu tiên）
func LoadConfig(flagPath string) (Config, error) {
	var cfg Config

	// 1. 全局cấu hình.它是最低ưu tiên基底，坏tệp降级为告警而非阻断——可được项目级
	//    / --config 覆盖;硬失败会把"坏全局 + 有效 --config"用户挡在门外，
	//    违反 --config"我明确指定这个"语义.
	if p := DefaultConfigPath(); p != "" {
		global, found, err := loadOptionalJSON(p)
		switch {
		case err != nil:
			slog.Warn("全局cấu hình解析失败，đã忽略（可được项目级/--config 覆盖）", "module", "config", "path", p, "err", err)
		case found:
			cfg = global
		}
	}

	// 2. 项目级覆盖.坏tệp fail loud:用户在hiện tạithư mục主动放cấu hình，静默吞掉会让
	//    "配了không生效"không cótừ排查（issue #37）.
	project, found, err := loadOptionalJSON(projectConfigPath())
	if err != nil {
		return cfg, fmt.Errorf("项目级cấu hình ./.ainovel/config.json 解析失败（请kiểm tra JSON 语法）: %w", err)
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

// loadOptionalJSON đọc一个可选cấu hìnhtệp:
//   - tệpkhông存在 → (zero, false, nil)，由调用方决定用mặc định/上层值
//   - tệp存在但解析失败 → trả vềlỗi（không再静默吞掉——否则用户cấu hình"配了không生效"
//     却không cótừ排查，正是 issue #37 根因）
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

// LoadConfigFile đọc单个 JSON cấu hìnhtệp，支持 // 行注释.
// không做任何合并，仅trả về该tệp自身cấu hình.tệpkhông存在时trả vềlỗi.
func LoadConfigFile(path string) (Config, error) {
	return loadJSONFile(path)
}

// loadJSONFile đọc JSON cấu hìnhtệp，支持 // 行注释.
// tệpkhông存在时trả vềlỗi（由调用方决定是否忽略）.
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

// mergeConfig sẽ overlay 合并到 base 上.非零值字段覆盖，map 按 key 合并.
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

	// Providers: overlay  key 覆盖 base 同名 key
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

	// Roles: overlay  key 覆盖 base 同名 key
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

	// Budget / Notify:整块覆盖（项目级预算/告警是独立政策声明，khôngvới全局逐字段nối）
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

// stripJSONComments 去除 JSON trong // 行注释，跟踪引号trạng thái避免误删字符串内容.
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

		// không在字符串内
		if b == '"' {
			inString = true
			out = append(out, b)
			continue
		}

		// 检测 // 注释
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

// WriteStartupError 把khởi động期致命lỗi追加ghi ~/.ainovel/last-error.log，并trả về
// 该tệpđường dẫn（best-effort，失败时trả về空字符串）.双击khởi động时控制台窗口会随进程
// 退出立即đóng,lỗi一闪而过，ghi xuống是这类用户事sau追溯唯一途径.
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

// SaveConfig sẽcấu hìnhghi指定đường dẫn（JSON 格式，缩进美化）.
func SaveConfig(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
