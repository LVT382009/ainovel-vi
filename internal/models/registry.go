// Package models 提供 LLM model元dữ liệu注册表（上下文窗口,xuất上限,价格），
// dữ liệu源 OpenRouter API，编译期基线 + 运行期刷新.
package models

//go:generate go run gen_models.go

import (
	"strings"
	"sync"
)

// ModelEntry mô tả一个đã知 LLM model.
type ModelEntry struct {
	Provider            string  `json:"provider"`               // OpenRouter 规范化sau厂商名 (anthropic/openai/gemini/...)
	ID                  string  `json:"id"`                     // model ID (không含厂商trước缀)
	Name                string  `json:"name"`                   // 展示名
	ContextWindow       int     `json:"context_window"`         // nhập窗口
	MaxTokens           int     `json:"max_tokens"`             // 单次xuất上限
	InputCostPer1M      float64 `json:"input_cost_per_1m"`      // nhập价格 (USD/1M tokens)
	OutputCostPer1M     float64 `json:"output_cost_per_1m"`     // xuất价格
	CacheReadCostPer1M  float64 `json:"cache_read_cost_per_1m"` // bộ đệmđọc价格
	CacheWriteCostPer1M float64 `json:"cache_write_cost_per_1m"`
}

// ModelRegistry lưuđã知model，支持模糊解析với运行期合并.
type ModelRegistry struct {
	mu     sync.RWMutex
	models []ModelEntry
}

// NewModelRegistry trả về一个đãtải编译期基线注册表.
func NewModelRegistry() *ModelRegistry {
	r := &ModelRegistry{}
	r.models = append(r.models, generatedModels...)
	return r
}

var (
	defaultRegistry     *ModelRegistry
	defaultRegistryOnce sync.Once
)

// DefaultRegistry trả về全局注册表（懒tải，线程an toàn）.
// khởi động阶段调用 StartPricingRefresh 可让sau台刷新价格/窗口信息.
func DefaultRegistry() *ModelRegistry {
	defaultRegistryOnce.Do(func() {
		defaultRegistry = NewModelRegistry()
	})
	return defaultRegistry
}

// Resolve 按照一个model标识（可能是 "provider/model",完整 ID,或局部名）查找条目.
//
// khớp顺序:
//  1. 若chứa "/"，按 "provider/model" 精确查找
//  2. 精确/日期sau缀khớp
//  3. 子串khớp（ID 或 Name chứa pattern）
//
// 命trong多个时，优先trả vềkhông含日期sau缀别名（例如 claude-sonnet-4 优先于 claude-sonnet-4-20250514）.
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
		// OpenRouter  vendor trước缀（google/,x-ai/）không一定等于本地 Provider 名，
		// 退回仅用 modelID 查，保证 "google/gemini-2.5-pro" 能命trong gemini 条目.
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

// ResolveContextWindow trả về某个model上下文窗口;chưa命trongtrả về 0.
func (r *ModelRegistry) ResolveContextWindow(pattern string) int {
	if e, ok := r.Resolve(pattern); ok {
		return e.ContextWindow
	}
	return 0
}

// List trả về所有model（可选 filter，空字符串表示全量）.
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

// MergeModels 按 provider+id 大小写không敏感合并.
// 非零价格/窗口/MaxTokens/Name 会覆盖đã有条目;新增条目直接追加.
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
