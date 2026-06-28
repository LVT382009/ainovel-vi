// Package models cung cap bang dang ky du lieu yuan mo hinh LLM (cua so ngu canh, gioi han xuat, gia ca),
// nguon du lieu OpenRouter API, duong co san bien dich + lam moi thoi diem chay.
package models

//go:generate go run gen_models.go

import (
	"strings"
	"sync"
)

// ModelEntry mo ta mot mo hinh LLM da biet.
type ModelEntry struct {
	Provider            string  `json:"provider"`                // Ten nha cung cap chuan hoa OpenRouter (anthropic/openai/gemini/...)
	ID                  string  `json:"id"`                      // ID mo hinh (khong chua tien to nha cung cap)
	Name                string  `json:"name"`                    // Ten hien thi
	ContextWindow       int     `json:"context_window"`          // Cua so nhap vao
	MaxTokens           int     `json:"max_tokens"`             // Gioi han xuat don lan
	InputCostPer1M      float64 `json:"input_cost_per_1m"`      // Gia nhap vao (USD/1M tokens)
	OutputCostPer1M     float64 `json:"output_cost_per_1m"`     // Gia xuat
	CacheReadCostPer1M  float64 `json:"cache_read_cost_per_1m"` // Gia doc bo nho dem
	CacheWriteCostPer1M float64 `json:"cache_write_cost_per_1m"`
}

// ModelRegistry luu tru mo hinh da biet, ho tro phan tich mo va hop nhat thoi diem chay.
type ModelRegistry struct {
	mu     sync.RWMutex
	models []ModelEntry
}

// NewModelRegistry tra ve bang dang ky da tai duong co san thoi diem bien dich.
func NewModelRegistry() *ModelRegistry {
	r := &ModelRegistry{}
	r.models = append(r.models, generatedModels...)
	return r
}

var (
	defaultRegistry     *ModelRegistry
	defaultRegistryOnce sync.Once
)

// DefaultRegistry tra ve bang dang ky toan cuc (tai xuoi, an toan tien trinh).
// Goi StartPricingRefresh o giai doan khoi dong co de nen tang lam moi thong tin gia/cua so.
func DefaultRegistry() *ModelRegistry {
	defaultRegistryOnce.Do(func() {
		defaultRegistry = NewModelRegistry()
	})
	return defaultRegistry
}

// Resolve tim kiem muc theo mot dinh danh mo hinh (co the la "provider/model", ID day du, hoac ten cuc bo).
//
// Thu tu khop:
//  1. Neu chua "/", tim "provider/model" chinh xac
//  2. Khop chinh xac/hau to ngay
//  3. Khop chuoi con (ID hoac Name chua pattern)
//
// Khi nhieu ket qua, uu tien tra ve biet danh khong chua hau to ngay (vi du claude-sonnet-4 uu tien hon claude-sonnet-4-20250514).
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
		// Tien to nha cung cap OpenRouter (google/, x-ai/) khong nhat thiet bang ten Provider noi bo,
		// thoai ve chi dung modelID de tim, dam bao "google/gemini-2.5-pro" co the khop voi muc gemini.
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

// ResolveContextWindow tra ve cua so ngu canh cua mot mo hinh; khong tim thay tra ve 0.
func (r *ModelRegistry) ResolveContextWindow(pattern string) int {
	if e, ok := r.Resolve(pattern); ok {
		return e.ContextWindow
	}
	return 0
}

// List tra ve tat ca mo hinh (co loc filter, chuoi rong la toan bo).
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

// MergeModels hop nhat khong phan biet chu hoa chu thuong theo provider+id.
// Gia/cua so/MaxTokens/Name khac 0 se ghi de muc da co; muc moi them truc tiep.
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
