package bootstrap

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/voocel/agentcore/llm"
	"github.com/ainovel-vi/ainovel-cli/internal/errs"
	"github.com/ainovel-vi/ainovel-cli/internal/models"
	"github.com/ainovel-vi/ainovel-cli/internal/utils"
)

// DefaultContextWindow kích thước cửa sổ dự phòng khi mô hình chưa đăng ký trong registry.
const DefaultContextWindow = 200000

// CompactRatio ngưỡng tương đối kích hoạt nén ngữ cảnh: tokens >= window * CompactRatio.
// 0.85 là giá trị kinh nghiệm, để 15% đầu cho "prompt vòng tiếp + kết quả công cụ lớn",
// đồng thời để mô hình cửa sổ lớn cũng nén chủ động ở 85%, tránh đợi đầy 1M mới nén (vùng suy giảm chú ý).
//
// Không phơi cho người dùng cấu hình: cùng nguồn với context_window đã xóa —— kiến trúc đa mô hình
// để người dùng xoay số tới lui, thà cố định giá trị hợp lý trong code.
const CompactRatio = 0.85

// MinCompactReserve là hạ hạn của ReserveTokens. Mô hình cửa sổ nhỏ (như 32k qwen3:8b cục bộ)
// theo tỉ lệ 0.15 tính reserve chỉ 4800, một lần commit_chapter response đã chèn 5-8k,
// một chương văn bản 8-15k—sẽ "nén xong ngay lại vượt". 8000 dự phòng đảm bảo trường hợp xấu nhất vẫn còn nửa vòng đệm.
const MinCompactReserve = 8000

// CompactReserveTokens tính ngược ReserveTokens theo CompactRatio và áp dụng sàn MinCompactReserve:
//
//	threshold = window - reserve = window * CompactRatio
//	reserve   = max(MinCompactReserve, window * (1 - CompactRatio))
//
// Dùng cho EngineConfig.ReserveTokens của agentcore.context.Engine.
func CompactReserveTokens(window int) int {
	if window <= 0 {
		return 0
	}
	reserve := window - int(float64(window)*CompactRatio)
	if reserve < MinCompactReserve {
		return MinCompactReserve
	}
	return reserve
}

// ProviderConfig định nghĩa chứng nhận của một nhà cung cấp LLM.
type ProviderConfig struct {
	Type    string   `json:"type,omitempty"`     // Loại giao thức API (openai/anthropic/gemini), chỉ định khi dùng proxy tùy chỉnh
	APIKey  string   `json:"api_key,omitempty"`  // API Key
	BaseURL string   `json:"base_url,omitempty"` // API Base URL
	Models  []string `json:"models,omitempty"`   // Danh sách mô hình tùy chọn, hiển thị khi chuyển đổi TUI
	// ExtraBody truyền tham số bổ sung cho mỗi yêu cầu của provider (như temperature/top_p/min_p/
	// presence_penalty, hoặc khóa đặc biệt nhà cung cấp như chat_template_kwargs bật think của nvidia).
	// Endpoint tương thích OpenAI ghép từng ký tự vào body yêu cầu (tức convention extra_body); giá trị do người dùng tự chịu trách.
	ExtraBody map[string]any `json:"extra_body,omitempty"`
	// Extra truyền cho cấu hình cấp provider (litellm.ProviderConfig.Extra), dùng cho HTTP
	// headers, user_agent, anthropic_beta v.v. tùy chọn client/transport.
	Extra map[string]any `json:"extra,omitempty"`
}

// RequiresAPIKey trả về provider này có bắt buộc cấu hình api_key rõ ràng không.
// Quy ước:
// 1. ollama / bedrock cho phép không có key;
// 2. Cấu hình chỉ định Type rõ ràng được xem như proxy tùy chỉnh, cho phép không có key;
// 3. Provider khác mặc định yêu cầu key, giữ kiểm chứng bảo thủ đối với interface hosted chính thức.
func (pc ProviderConfig) RequiresAPIKey(name string) bool {
	switch name {
	case "ollama", "bedrock":
		return false
	}
	return pc.Type == ""
}

// ProviderType trả về loại giao thức API hợp lệ.
// Ưu tiên dùng Type rõ ràng; nếu không thì yêu cầu tên provider đã có trong bảng đăng ký litellm.
func (pc ProviderConfig) ProviderType(name string) (string, error) {
	if pc.Type != "" {
		return pc.Type, nil
	}
	if llm.IsProviderRegistered(name) {
		return name, nil
	}
	return "", fmt.Errorf("provider %q thiếu type, và không nằm trong danh sách provider đã biết của litellm: %w", name, errs.ErrConfig)
}

// ModelRef biểu thị tổ hợp provider/model.
type ModelRef struct {
	Provider string `json:"provider"` // Tên provider (key trong map Providers)
	Model    string `json:"model"`    // Tên mô hình (truyền nguyên, không phân tích)
}

// RoleConfig định nghĩa ghi đè mô hình cho một vai.
type RoleConfig struct {
	Provider  string     `json:"provider"`            // Tên provider chính (key trong map Providers)
	Model     string     `json:"model"`               // Tên mô hình chính (truyền nguyên, không phân tích)
	Fallbacks []ModelRef `json:"fallbacks,omitempty"` // Danh sách provider/model dự phòng rõ ràng
	// Thinking cường độ suy nghĩ của vai này (off/minimal/low/medium/high/xhigh), rỗng=kế thừa mặc định tầng đầu.
	// Do agents.ParseThinkingLevel kiểm chứng rồi áp dụng, giá trị vượt cấp được xem là rỗng.
	Thinking string `json:"thinking,omitempty"`
}

// knownRoles danh sách tên vai được hỗ trợ.
var knownRoles = map[string]bool{
	"coordinator": true,
	"architect":   true,
	"writer":      true,
	"editor":      true,
}

// Config cấu hình ứng dụng tiểu thuyết.
type Config struct {
	// Trường chạy (không serialize sang JSON)
	OutputDir string `json:"-"` // Thư mục gốc đầu ra

	// Cấu hình LLM mặc định
	Provider  string `json:"provider"` // Provider mặc định (key trong map Providers)
	ModelName string `json:"model"`    // Tên mô hình mặc định
	// Thinking cường độ suy nghĩ mặc định tầng đầu (off/minimal/low/medium/high/xhigh), rỗng=không ghi đè (giữ mặc định model/provider).
	// Vai chưa cấu hình thinking riêng sẽ quay lại giá trị này.
	Thinking string `json:"thinking,omitempty"`

	// Kho chứng nhận Provider
	Providers map[string]ProviderConfig `json:"providers,omitempty"`

	// Ghi đè mô hình cấp vai
	Roles map[string]RoleConfig `json:"roles,omitempty"`

	// Tham số sáng tác
	Style string `json:"style,omitempty"`

	// ContextWindow kích thước cửa sổ dùng cho nén ngữ cảnh. Để trống (0) thì tự phân tích theo tên mô hình:
	// registry trúng dùng cửa sổ thật của mô hình, không trúng dự phòng DefaultContextWindow.
	// Cấu hình rõ ràng thì ưu tiên——dùng để chỉ định cửa sổ thật cho mô hình tùy chỉnh không có trong registry,
	// hoặc ghim mô hình cửa sổ lớn ở giá trị nhỏ hơn để kích nén sớm (cửa sổ danh nghĩa 1M thường đã suy giảm chú ý ở 200k+).
	// Chỉ ảnh hưởng ngưỡng nén, không thay đổi độ dài yêu cầu API LLM thực tế; giá trị cấu hình do người dùng tự chịu trách.
	ContextWindow int `json:"context_window,omitempty"`

	// Budget chính sách ngân sách cho một cuốn sách; chỉ bật khi book_usd > 0.
	Budget BudgetConfig `json:"budget,omitzero"`

	// Notify cấu hình cảnh báo không người trực; mặc định bật (kênh system dự phòng).
	Notify NotifyConfig `json:"notify,omitzero"`
}

// BudgetConfig là tuyên bố chính sách ví của người dùng cho một cuốn sách. Dừng máy khi vượt hạn
// tương đương với việc người dùng Abort thủ công lúc đó——Host chỉ tua xin thay, không đánh giá
// hành vi mô hình (biên giới hợp hiến kiến trúc §10).
type BudgetConfig struct {
	BookUSD   float64 `json:"book_usd,omitempty"`   // Bắt buộc điền mới bật; 0/mặc định = không giới hạn
	WarnRatio float64 `json:"warn_ratio,omitempty"` // Mực nước cảnh báo, mặc định 0.8
	HardStop  bool    `json:"hard_stop,omitempty"`  // true=dừng ngay khi vượt; mặc định đợi nhiệm vụ tiểu tác tử hiện tại kết thúc
}

// Enabled trả về chính sách ngân sách có bật không.
func (b BudgetConfig) Enabled() bool { return b.BookUSD > 0 }

// NotifyConfig cấu hình kênh cảnh báo không người trực.
type NotifyConfig struct {
	Enabled *bool    `json:"enabled,omitempty"` // Mặc định true (kênh system không cần cấu hình vẫn dùng được)
	Command string   `json:"command,omitempty"` // Tùy chọn, sau khi cấu hình sẽ thay thế kênh system (đẩy điện thoại đi qua đây)
	Events  []string `json:"events,omitempty"`  // Tùy chọn, lọc kind (run_end/repeat/budget), mặc định bật hết
}

// IsEnabled trả về cảnh báo có bật không (mặc định true).
func (n NotifyConfig) IsEnabled() bool { return n.Enabled == nil || *n.Enabled }

// ValidateBase kiểm chứng cấu hình cơ sở.
func (c *Config) ValidateBase() error {
	if err := validateConfigText("provider", c.Provider); err != nil {
		return err
	}
	if err := validateConfigText("model", c.ModelName); err != nil {
		return err
	}

	if c.Provider == "" {
		return fmt.Errorf("provider is required: %w", errs.ErrConfig)
	}
	if c.ModelName == "" {
		return fmt.Errorf("model is required: %w", errs.ErrConfig)
	}

	// Provider mặc định phải có chứng nhận
	pc, ok := c.Providers[c.Provider]
	if !ok {
		return fmt.Errorf("provider %q chưa cấu hình chứng nhận trong providers; nếu đã ghi đè provider trong ./.ainovel/config.json, cần đồng thời khai báo providers.%s (gồm api_key/base_url), không được chỉ thay provider tầng đầu: %w", c.Provider, c.Provider, errs.ErrConfig)
	}
	if pc.RequiresAPIKey(c.Provider) && pc.APIKey == "" {
		return fmt.Errorf("provider %q has no api_key configured: %w", c.Provider, errs.ErrConfig)
	}
	if err := validateProviderConfigText(c.Provider, pc); err != nil {
		return err
	}
	for name, provider := range c.Providers {
		if err := validateConfigText("provider name", name); err != nil {
			return err
		}
		if err := validateProviderConfigText(name, provider); err != nil {
			return err
		}
	}

	// Kiểm chứng ghi đè vai
	for role, rc := range c.Roles {
		if err := validateConfigText("role name", role); err != nil {
			return err
		}
		if err := validateConfigText(fmt.Sprintf("role %q provider", role), rc.Provider); err != nil {
			return err
		}
		if err := validateConfigText(fmt.Sprintf("role %q model", role), rc.Model); err != nil {
			return err
		}
		if !knownRoles[role] {
			return fmt.Errorf("unknown role %q in roles config (valid: coordinator/architect/writer/editor): %w", role, errs.ErrConfig)
		}
		if rc.Provider == "" || rc.Model == "" {
			return fmt.Errorf("role %q must have both provider and model: %w", role, errs.ErrConfig)
		}
		if err := c.validateModelRef(
			fmt.Sprintf("role %q", role),
			ModelRef{Provider: rc.Provider, Model: rc.Model},
		); err != nil {
			return err
		}
		for i, fallback := range rc.Fallbacks {
			if err := validateConfigText(fmt.Sprintf("role %q fallback[%d] provider", role, i), fallback.Provider); err != nil {
				return err
			}
			if err := validateConfigText(fmt.Sprintf("role %q fallback[%d] model", role, i), fallback.Model); err != nil {
				return err
			}
			if err := c.validateModelRef(
				fmt.Sprintf("role %q fallback[%d]", role, i),
				fallback,
			); err != nil {
				return err
			}
		}
	}

	// Kiểm chứng chính sách ngân sách
	if c.Budget.BookUSD < 0 {
		return fmt.Errorf("budget.book_usd must be >= 0: %w", errs.ErrConfig)
	}
	if c.Budget.Enabled() && (c.Budget.WarnRatio <= 0 || c.Budget.WarnRatio >= 1) {
		return fmt.Errorf("budget.warn_ratio must be in (0, 1): %w", errs.ErrConfig)
	}

	// Kiểm chứng cấu hình cảnh báo
	if err := validateConfigText("notify.command", c.Notify.Command); err != nil {
		return err
	}
	for _, ev := range c.Notify.Events {
		if !knownNotifyEvents[ev] {
			return fmt.Errorf("unknown notify event %q (valid: run_end/repeat/budget): %w", ev, errs.ErrConfig)
		}
	}

	return nil
}

var knownNotifyEvents = map[string]bool{"run_end": true, "repeat": true, "budget": true}

func validateProviderConfigText(name string, pc ProviderConfig) error {
	fields := []struct {
		label string
		value string
	}{
		{label: fmt.Sprintf("provider %q type", name), value: pc.Type},
		{label: fmt.Sprintf("provider %q api_key", name), value: pc.APIKey},
		{label: fmt.Sprintf("provider %q base_url", name), value: pc.BaseURL},
	}
	for _, field := range fields {
		if err := validateConfigText(field.label, field.value); err != nil {
			return err
		}
	}
	for i, model := range pc.Models {
		if err := validateConfigText(fmt.Sprintf("provider %q models[%d]", name, i), model); err != nil {
			return err
		}
	}
	return nil
}

func validateConfigText(name, value string) error {
	if utils.ContainsControl(value) {
		return fmt.Errorf("%s contains control character: %w", name, errs.ErrConfig)
	}
	return nil
}

// DefaultProviderConfig trả về cấu hình chứng nhận của provider mặc định.
func (c *Config) DefaultProviderConfig() ProviderConfig {
	if c.Providers == nil {
		return ProviderConfig{}
	}
	return c.Providers[c.Provider]
}

// FillDefaults điền giá trị mặc định.
func (c *Config) FillDefaults() {
	if c.OutputDir == "" {
		c.OutputDir = filepath.Join("output", "novel")
	}
	if c.Providers == nil {
		c.Providers = make(map[string]ProviderConfig)
	}
	if c.Roles == nil {
		c.Roles = make(map[string]RoleConfig)
	}
	if c.Style == "" {
		c.Style = "default"
	}
	if c.Budget.Enabled() && c.Budget.WarnRatio == 0 {
		c.Budget.WarnRatio = 0.8
	}
}

// ContextWindowSource đánh dấu nguồn lấy giá trị cửa sổ, dùng cho log/chẩn đoán.
type ContextWindowSource string

const (
	CtxWindowConfig   ContextWindowSource = "config"   // Chỉ định rõ ràng context_window trong tệp cấu hình
	CtxWindowRegistry ContextWindowSource = "registry" // Trúng đường cơ sở OpenRouter
	CtxWindowDefault  ContextWindowSource = "default"  // Dự phòng (proxy tùy chỉnh/mô hình không rõ)
)

// ResolveContextWindow phân tích cửa sổ hợp lệ dùng cho nén ngữ cảnh, theo ưu tiên:
//  1. ContextWindow cấu hình > 0 → dùng trực tiếp (ưu tiên cao nhất, có thể vượt cửa sổ thật của mô hình)
//  2. models.DefaultRegistry tra theo tên mô hình (đường cơ sở OpenRouter + làm mới 24h)
//  3. Dự phòng DefaultContextWindow (proxy tùy chỉnh / mô hình không rõ)
//
// Chú ý: giá trị trả về chỉ dùng để tính ngưỡng nén, không thu nhỏ độ dài yêu cầu API LLM thực tế.
func (c Config) ResolveContextWindow(modelName string) (int, ContextWindowSource) {
	if c.ContextWindow > 0 {
		return c.ContextWindow, CtxWindowConfig
	}
	if rw := models.DefaultRegistry().ResolveContextWindow(modelName); rw > 0 {
		return rw, CtxWindowRegistry
	}
	return DefaultContextWindow, CtxWindowDefault
}

// ResolveThinking trả về chuỗi cường độ suy nghĩ có hiệu lực của một vai (off/minimal/low/medium/high/xhigh hoặc rỗng).
// Ưu tiên: Roles[role].Thinking cấp vai → Thinking mặc định tầng đầu → "" (không ghi đè, giữ mặc định model/provider).
// Khi role rỗng hoặc "default" lấy trực tiếp mặc định tầng đầu. Tính hợp lệ giá trị do agents.ParseThinkingLevel kiểm soát.
func (c Config) ResolveThinking(role string) string {
	if role != "" && role != "default" {
		if rc, ok := c.Roles[role]; ok && rc.Thinking != "" {
			return rc.Thinking
		}
	}
	return c.Thinking
}

// LogContextWindowChoice in quyết định cửa sổ của một vai. Khi source=default phát Warn nhắc
// mô hình này không trúng trong registry (OpenRouter cũng chưa thu), nén ngữ cảnh tiếp theo sẽ
// kích theo cửa sổ dự phòng——nếu cửa sổ thực tế của mô hình lớn hơn, có thể chỉ định rõ ràng
// context_window trong tệp cấu hình, tránh bị nén sớm, mất lịch sử.
func LogContextWindowChoice(role, model string, window int, source ContextWindowSource) {
	attrs := []any{"module", "context", "role", role, "model", model, "window", window, "source", source}
	switch source {
	case CtxWindowDefault:
		slog.Warn("Mô hình không nhận diện, dùng cửa sổ dự phòng (proxy tùy chỉnh hoặc OpenRouter chưa thu, có thể dùng context_window chỉ định rõ ràng)", attrs...)
	case CtxWindowConfig:
		slog.Info("Cửa sổ ngữ cảnh (từ context_window tệp cấu hình)", attrs...)
	default:
		slog.Info("Cửa sổ ngữ cảnh", attrs...)
	}
}

// CandidateModels trả về danh sách mô hình có thể chuyển đổi dưới một provider.
// Ưu tiên dùng models khai báo rõ ràng của provider; đồng thời bổ sung mô hình của provider đó đã xuất hiện trong cấu hình hiện tại.
func (c Config) CandidateModels(provider string) []string {
	if provider == "" {
		return nil
	}

	seen := make(map[string]bool)
	models := make([]string, 0, 4)
	add := func(model string) {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			return
		}
		seen[model] = true
		models = append(models, model)
	}

	if pc, ok := c.Providers[provider]; ok {
		for _, model := range pc.Models {
			add(model)
		}
	}
	if c.Provider == provider {
		add(c.ModelName)
	}
	for _, rc := range c.Roles {
		if rc.Provider == provider {
			add(rc.Model)
		}
		for _, fallback := range rc.Fallbacks {
			if fallback.Provider == provider {
				add(fallback.Model)
			}
		}
	}
	return models
}

func (c Config) validateModelRef(owner string, ref ModelRef) error {
	if ref.Provider == "" || ref.Model == "" {
		return fmt.Errorf("%s must have both provider and model: %w", owner, errs.ErrConfig)
	}

	pc, ok := c.Providers[ref.Provider]
	if !ok {
		return fmt.Errorf("%s references provider %q which is not configured: %w", owner, ref.Provider, errs.ErrConfig)
	}
	if pc.RequiresAPIKey(ref.Provider) && pc.APIKey == "" {
		return fmt.Errorf("%s references provider %q which has no api_key: %w", owner, ref.Provider, errs.ErrConfig)
	}
	return nil
}
