package bootstrap

import (
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"

	"github.com/voocel/agentcore/llm"
	"github.com/voocel/ainovel-cli/internal/errs"
	"github.com/voocel/ainovel-cli/internal/models"
	"github.com/voocel/ainovel-cli/internal/utils"
)

// DefaultContextWindow modelchưa在 registry 登记时phòng hờ窗口大小.
const DefaultContextWindow = 200000

// CompactRatio kích hoạtngữ cảnhnén相对ngưỡng:tokens >= window * CompactRatio 时nén.
// 0.85 是经验值，给"下一轮 prompt + 大công cụkết quả"留 15% phần đầu空间，同时让大窗口
// model也能在 85% chủ độngnén，避免在 1M 名义窗口下吃满才压(注意力suy giảm区).
//
// không暴露给用户cấu hình:vớiđãxóa context_window 同源 — — 多modelkiến trúc下让用户调
// 数字旋钮反复横跳，không如代码内固定一个合理值.
const CompactRatio = 0.85

// MinCompactReserve 是 ReserveTokens giới hạn dưới.小窗口model(如 32k cục bộ qwen3:8b)
// 按 0.15 tỷ lệ算 reserve 仅 4800，单次 commit_chapter công cụđáp ứng就能塞 5-8k，
// 一章nội dung chính 8-15k — — 会出现"压完立刻又超".8000 phòng hờbảo đảm最坏cảnh下还有半轮缓冲.
const MinCompactReserve = 8000

// CompactReserveTokens 按 CompactRatio 反算 ReserveTokens 并应用 MinCompactReserve floor:
//
//	threshold = window - reserve = window * CompactRatio
//	reserve = max(MinCompactReserve, window * (1 - CompactRatio))
//
// 给 agentcore.context.Engine EngineConfig.ReserveTokens 用.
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

// ProviderConfig định nghĩa单个 LLM 提供商凭证.
type ProviderConfig struct {
	Type string `json:"type,omitempty"` // API giao ướckiểu(openai/anthropic/gemini)，自định nghĩađại diện时指定
	APIKey string `json:"api_key,omitempty"` // API Key
	BaseURL string `json:"base_url,omitempty"` // API Base URL
	Models []string `json:"models,omitempty"` // tùy chọnmodel列表，供 TUI chuyển时展示
	// ExtraBody 透传给该 provider 每次yêu cầu额外tham số(如 temperature/top_p/min_p/
	// presence_penalty，或厂商特有键如 nvidia 开 think chat_template_kwargs).
	// OpenAI tương thích端逐字并入yêu cầu体(即 extra_body thỏa thuận);值由用户自负其责.
	ExtraBody map[string]any `json:"extra_body,omitempty"`
	// Extra 透传给 provider 级cấu hình(litellm.ProviderConfig.Extra)，用于 HTTP
	// headers,user_agent,anthropic_beta 等máy khách/truyền层tùy chọn.
	Extra map[string]any `json:"extra,omitempty"`
}

// RequiresAPIKey trả về该 provider 是否phảirõcấu hình api_key.
// thỏa thuận:
// 1. ollama / bedrock cho phépkhông có key;
// 2. rõ指定 Type cấu hình视为自định nghĩađại diện，cho phépkhông có key;
// 3. 其他 provider mặc định要求 key，保持对官方托管giao diện保守kiểm chứng.
func (pc ProviderConfig) RequiresAPIKey(name string) bool {
	switch name {
	case "ollama", "bedrock":
		return false
	}
	return pc.Type == ""
}

// ProviderType trả vềcó hiệu lực API giao ướckiểu.
// ưu tiên使用rõ Type;否则要求 provider 名本身đã在 litellm đăng ký表trong.
func (pc ProviderConfig) ProviderType(name string) (string, error) {
	if pc.Type != "" {
		return pc.Type, nil
	}
	if llm.IsProviderRegistered(name) {
		return name, nil
	}
	return "", fmt.Errorf("provider %q thiếu type，且không在 litellm đã知 provider 列表trong: %w", name, errs.ErrConfig)
}

// ModelRef 表示一个 provider/model tổ hợp.
type ModelRef struct {
	Provider string `json:"provider"` // provider tên(Providers map trong key)
	Model string `json:"model"` // model名(原样透传，không做任何phân tích)
}

// RoleConfig định nghĩa单个nhân vậtmodel覆盖.
type RoleConfig struct {
	Provider string `json:"provider"` // 主 provider tên(Providers map trong key)
	Model string `json:"model"` // 主model名(原样透传，không做任何phân tích)
	Fallbacks []ModelRef `json:"fallbacks,omitempty"` // rõ备用 provider/model 列表
	// Thinking 该nhân vật思考强度(off/minimal/low/medium/high/xhigh/max)，空=kế thừa顶层mặc định.
	// 由 agents.ParseThinkingLevel kiểm chứngsau应用，越级值视为空.
	Thinking string `json:"thinking,omitempty"`
}

// knownRoles ủng hộnhân vật名.
var knownRoles = map[string]bool{
	"coordinator": true,
	"architect": true,
	"writer": true,
	"editor": true,
}

// Config tiểu thuyết应用cấu hình.
type Config struct {
	// đang chạy时trường(khôngtuần tự hóa到 JSON)
	OutputDir string `json:"-"` // xuất根thư mục

	// mặc định LLM cấu hình
	Provider string `json:"provider"` // mặc định provider(Providers map trong key)
	ModelName string `json:"model"` // mặc địnhmodel名
	// Thinking 顶层mặc định思考强度(off/minimal/low/medium/high/xhigh/max)，空=không覆盖(沿用model/provider mặc định).
	// nhân vậtchưađộc lậpcấu hình thinking 时回落到此值.
	Thinking string `json:"thinking,omitempty"`

	// Provider 凭证库
	Providers map[string]ProviderConfig `json:"providers,omitempty"`

	// nhân vật级model覆盖
	Roles map[string]RoleConfig `json:"roles,omitempty"`

	// sáng táctham số
	Style string `json:"style,omitempty"`

	// ContextWindow ngữ cảnhnén使用窗口大小.留空(0)时按model名tự độngphân tích:
	// registry 命trong用modelthật窗口，chưa命trongphòng hờ DefaultContextWindow.
	// rõcấu hình则ưu tiên生效 — — 用于给 registry 查không到自định nghĩamodel指定thật窗口，
	// 或把大窗口model钉在更小值上提trướckích hoạtnén(1M 名义窗口在 200k+ 通常đã注意力suy giảm).
	// 仅tác độngnénngưỡng，không改变 LLM API 实际yêu cầuđộ dài;cấu hình值由用户自负其责.
	ContextWindow int `json:"context_window,omitempty"`

	// Budget 单本书chi phí预算chính sách;book_usd > 0 才启用.
	Budget BudgetConfig `json:"budget,omitzero"`

	// Notify không có人值守cảnh báocấu hình;缺省启用(system 通道phòng hờ).
	Notify NotifyConfig `json:"notify,omitzero"`
}

// BudgetConfig 是用户对单本书钱包chính sáchkhai báo.越线停机等同于用户在那一刻
// thủ công Abort — — Host 只代为thực thi，khôngđánh giámodel行为(kiến trúc §10 合宪biên giới).
type BudgetConfig struct {
	BookUSD float64 `json:"book_usd,omitempty"` // 必填才启用;0/缺省 = không限
	WarnRatio float64 `json:"warn_ratio,omitempty"` // cảnh báo水位，mặc định 0.8
	HardStop bool `json:"hard_stop,omitempty"` // true=越线立即停;mặc định等hiện tại子đại diệnnhiệm vụkết thúc
}

// Enabled trả về预算chính sách是否启用.
func (b BudgetConfig) Enabled() bool { return b.BookUSD > 0 }

// NotifyConfig không có人值守cảnh báo通道cấu hình.
type NotifyConfig struct {
	Enabled *bool `json:"enabled,omitempty"` // 缺省 true(system 通道零cấu hìnhkhả dụng)
	Command string `json:"command,omitempty"` // tùy chọn，cấu hìnhsau替代 system 通道(手机đẩy走这里)
	Events []string `json:"events,omitempty"` // tùy chọn，lọc kind(run_end/repeat/budget)，缺省全开
}

// IsEnabled trả vềcảnh báo是否启用(缺省 true).
func (n NotifyConfig) IsEnabled() bool { return n.Enabled == nil || *n.Enabled }

// ValidateBase kiểm chứngcơ bảncấu hình.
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

	// mặc định provider phải有凭证
	pc, ok := c.Providers[c.Provider]
	if !ok {
		return fmt.Errorf("provider %q chưa在 providers trongcấu hình凭证;若在 ./.ainovel/config.json 里覆盖了 provider，需同时khai báo providers.%s(含 api_key/base_url)，không能只改顶层 provider: %w", c.Provider, c.Provider, errs.ErrConfig)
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

	// kiểm chứngnhân vật覆盖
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

	// kiểm chứng预算chính sách
	if c.Budget.BookUSD < 0 {
		return fmt.Errorf("budget.book_usd must be >= 0: %w", errs.ErrConfig)
	}
	if c.Budget.Enabled() && (c.Budget.WarnRatio <= 0 || c.Budget.WarnRatio >= 1) {
		return fmt.Errorf("budget.warn_ratio must be in (0, 1): %w", errs.ErrConfig)
	}

	// kiểm chứngcảnh báocấu hình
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

// DefaultProviderConfig trả vềmặc định provider 凭证cấu hình.
func (c *Config) DefaultProviderConfig() ProviderConfig {
	if c.Providers == nil {
		return ProviderConfig{}
	}
	return c.Providers[c.Provider]
}

// FillDefaults đệmmặc định值.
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

// ContextWindowSource đánh dấu窗口取值来源，供nhật ký/诊断使用.
type ContextWindowSource string

const (
	CtxWindowConfig ContextWindowSource = "config" // cấu hìnhtệp context_window rõ指定
	CtxWindowRegistry ContextWindowSource = "registry" // OpenRouter 基线命trong
	CtxWindowDefault ContextWindowSource = "default" // phòng hờ(自định nghĩađại diện/chưa知model)
)

// ResolveContextWindow phân tíchngữ cảnhnén使用có hiệu lực窗口，按ưu tiên:
// 1. cấu hìnhtệp ContextWindow > 0 → trực tiếp用(cao nhấtưu tiên，可超过model真窗口)
// 2. models.DefaultRegistry 按model名查询(OpenRouter 基线 + 24h làm mới)
// 3. phòng hờ DefaultContextWindow(自định nghĩađại diện / chưa知model)
//
// 注意:trả về值仅用于nénngưỡng计算，không会thu nhỏ LLM API thật可发yêu cầuđộ dài.
func (c Config) ResolveContextWindow(modelName string) (int, ContextWindowSource) {
	if c.ContextWindow > 0 {
		return c.ContextWindow, CtxWindowConfig
	}
	if rw := models.DefaultRegistry().ResolveContextWindow(modelName); rw > 0 {
		return rw, CtxWindowRegistry
	}
	return DefaultContextWindow, CtxWindowDefault
}

// ResolveThinking trả về某nhân vật生效思考强度gốc串(off/minimal/low/medium/high/xhigh/max 或空).
// ưu tiên:nhân vật级 Roles[role].Thinking → 顶层mặc định Thinking → ""(không覆盖，沿用model/provider mặc định).
// role 为空或 "default" 时trực tiếp取顶层mặc định.值hợp pháp性由 agents.ParseThinkingLevel 把关.
func (c Config) ResolveThinking(role string) string {
	if role != "" && role != "default" {
		if rc, ok := c.Roles[role]; ok && rc.Thinking != "" {
			return rc.Thinking
		}
	}
	return c.Thinking
}

// LogContextWindowChoice in某个nhân vật窗口quyết định.source=default 时发 Warn gợi ý
// 该modelchưa在 registry 命trong(OpenRouter 也chưa收录)，tiếp theongữ cảnhnén会按phòng hờ窗口
// kích hoạt — — 若model实际窗口更大，可在cấu hìnhtệp用 context_window rõ指定，避免được提trướcnén,丢史.
func LogContextWindowChoice(role, model string, window int, source ContextWindowSource) {
	attrs := []any{"module", "context", "role", role, "model", model, "window", window, "source", source}
	switch source {
	case CtxWindowDefault:
		slog.Warn("chưa识别model，使用phòng hờ窗口(自định nghĩađại diện或 OpenRouter chưa收录，khả dụng context_window rõ指定)", attrs...)
	case CtxWindowConfig:
		slog.Info("ngữ cảnh窗口(来自cấu hìnhtệp context_window)", attrs...)
	default:
		slog.Info("ngữ cảnh窗口", attrs...)
	}
}

// CandidateModels trả về某个 provider 下可供chuyểnmodel列表.
// ưu tiên使用 provider rõkhai báo models;同时补充hiện tạicấu hìnhtrongđã出现过该 provider model.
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
