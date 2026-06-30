// Package models 提供 LLM model元dữ liệuđăng ký表(ngữ cảnh窗口,xuấtgiới hạn trên,价格)，
// dữ liệu源 OpenRouter API，biên dịch期基线 + đang chạy期làm mới.
package models

//go:generate go run gen_models.go

import (
	"strings"
	"sync"
)

// ModelEntry mô tả一个đã知 LLM model.
type ModelEntry struct {
	Provider string `json:"provider"` // OpenRouter tiêu chuẩn化sau厂商名 (anthropic/openai/gemini/...)
	ID string `json:"id"` // model ID (không含厂商trước缀)
	Name string `json:"name"` // 展示名
	ContextWindow int `json:"context_window"` // nhập窗口
	MaxTokens int `json:"max_tokens"` // 单次xuấtgiới hạn trên
	InputCostPer1M float64 `json:"input_cost_per_1m"` // nhập价格 (USD/1M tokens)
	OutputCostPer1M float64 `json:"output_cost_per_1m"` // xuất价格
	CacheReadCostPer1M float64 `json:"cache_read_cost_per_1m"` // bộ đệmđọc价格
	CacheWriteCostPer1M float64 `json:"cache_write_cost_per_1m"`
}

// ModelRegistry lưuđã知model，ủng hộmờ nhạtphân tíchvớiđang chạy期hợp nhất.
type ModelRegistry struct {
	mu sync.RWMutex
	models []ModelEntry
}

// NewModelRegistry trả về一个đãtảibiên dịch期基线đăng ký表.
func NewModelRegistry() *ModelRegistry {
	r := &ModelRegistry{}
	r.models = append(r.models, generatedModels...)
	return r
}

var (
	defaultRegistry *ModelRegistry
	defaultRegistryOnce sync.Once
)

// DefaultRegistry trả vềtoàn cụcđăng ký表(懒tải，luồngan toàn).
// khởi độngphễu调用 StartPricingRefresh 可让sau台làm mới价格/窗口信息.
func DefaultRegistry() *ModelRegistry {
	defaultRegistryOnce.Do(func() {
		defaultRegistry = NewModelRegistry()
	})
	return defaultRegistry
}

// Resolve 按照一个modelnhận dạng(可能是 "provider/model",đầy đủ ID,或cục bộ名)查找条目.
//
// khớpthứ tự:
// 1. 若chứa "/"，按 "provider/model" chính xác查找
// 2. chính xác/日期sau缀khớp
// 3. 子串khớp(ID 或 Name chứa pattern)
//
// 命trong多个时，ưu tiêntrả vềkhông含日期sau缀tên khác(例如 claude-sonnet-4 ưu tiên于 claude-sonnet-4-20250514).
func (r *ModelRegistry) Resolve(pattern string) (*ModelEntry, bool) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if idx := strings.Index(pattern, "/"); idx > 0 {
		prov := pattern[:idx]
		modelID := pattern[idx+1:]
		if entry, ok := lookupModelEntry(r.models, prov, modelID); ok {
			return &entry, true
		}
		// OpenRouter vendor trước缀(google/,x-ai/)không一定等于cục bộ Provider 名，
		// trả lại仅用 modelID 查，bảo đảm "google/gemini-2.5-pro" 能命trong gemini 条目.
		if entry, ok := lookupModelEntry(r.models, "", modelID); ok {
			return &entry, true
		}
	}

	if entry, ok := lookupModelEntry(r.models, "", pattern); ok {
		return &entry, true
	}

	lower := strings.ToLower(pattern)
	normalized := normalizeModelLookupID(pattern)
	var candidates []int
	for i := range r.models {
		if strings.Contains(normalizeModelLookupID(r.models[i].ID), normalized) ||
			strings.Contains(strings.ToLower(r.models[i].ID), lower) ||
			strings.Contains(strings.ToLower(r.models[i].Name), lower) {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		return nil, false
	}

	best := candidates[0]
	for _, i := range candidates[1:] {
		if !hasDatedSuffix(r.models[i].ID) && hasDatedSuffix(r.models[best].ID) {
			best = i
		}
	}
	entry := r.models[best]
	return &entry, true
}

// ResolveContextWindow trả về某个modelngữ cảnh窗口;chưa命trongtrả về 0.
func (r *ModelRegistry) ResolveContextWindow(pattern string) int {
	if e, ok := r.Resolve(pattern); ok {
		return e.ContextWindow
	}
	return 0
}

// List trả về所有model(tùy chọn filter，空chuỗi ký tự表示toàn bộ).
func (r *ModelRegistry) List(filter string) []ModelEntry {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if filter == "" {
		return append([]ModelEntry{}, r.models...)
	}
	lower := strings.ToLower(filter)
	normalized := normalizeModelLookupID(filter)
	var out []ModelEntry
	for _, m := range r.models {
		if strings.Contains(strings.ToLower(m.Provider), lower) ||
			strings.Contains(normalizeModelLookupID(m.ID), normalized) ||
			strings.Contains(strings.ToLower(m.ID), lower) ||
			strings.Contains(strings.ToLower(m.Name), lower) {
			out = append(out, m)
		}
	}
	return out
}

// MergeModels 按 provider+id 大小写không敏感hợp nhất.
// 非零价格/窗口/MaxTokens/Name 会覆盖đã有条目;新增条目trực tiếpthêm vào.
func (r *ModelRegistry) MergeModels(fetched []ModelEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()

	idx := make(map[string]int, len(r.models))
	for i, m := range r.models {
		idx[strings.ToLower(m.Provider+"/"+m.ID)] = i
	}
	for _, f := range fetched {
		key := strings.ToLower(f.Provider + "/" + f.ID)
		if i, ok := idx[key]; ok {
			if f.InputCostPer1M > 0 || f.OutputCostPer1M > 0 {
				r.models[i].InputCostPer1M = f.InputCostPer1M
				r.models[i].OutputCostPer1M = f.OutputCostPer1M
				r.models[i].CacheReadCostPer1M = f.CacheReadCostPer1M
				r.models[i].CacheWriteCostPer1M = f.CacheWriteCostPer1M
			}
			if f.ContextWindow > 0 {
				r.models[i].ContextWindow = f.ContextWindow
			}
			if f.MaxTokens > 0 {
				r.models[i].MaxTokens = f.MaxTokens
			}
			if f.Name != "" {
				r.models[i].Name = f.Name
			}
		} else {
			r.models = append(r.models, f)
			idx[key] = len(r.models) - 1
		}
	}
}
