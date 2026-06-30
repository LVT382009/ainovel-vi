package domain

import "time"

// UsageSchemaVersion 是 meta/usage.json tương thíchsố phiên bản.
// chưa来若 AgentUsageTotals trường语义thay đổi，tăng dần此值;UsageStore.Load 见到không同phiên bản应phớt lờ并kích hoạt replay 重建.
const UsageSchemaVersion = 2

// UsageState 是tích lũy token / cost 用量可bền化ảnh chụp nhanh.
// bộ nhớtrong由 UsageTracker duy trì，定期 debounce ghi xuống到 meta/usage.json.
//
// 注意:UsageTracker nội bộvuốt窗 samples("近 N 次命trong率")**khôngbền化** — — 
// 它只dịch vụ UI 短期诊断，tiến trình重启từ空bắt đầu重新积累几轮即可khôi phục语义.
// MissingAssistantUsage 保留bền化，跨重启累积更有诊断giá trị.
type UsageState struct {
	Schema int `json:"schema"`
	UpdatedAt time.Time `json:"updated_at"`
	Overall AgentUsageTotals `json:"overall"`
	PerAgent map[string]AgentUsageTotals `json:"per_agent"`
	PerModel map[string]AgentUsageTotals `json:"per_model,omitempty"`
	MissingUsage int `json:"missing_assistant_usage"`
}

// AgentUsageTotals 是单个nhân vật(或 overall)tích lũysố可bền化形态.
type AgentUsageTotals struct {
	Input int `json:"input"`
	Output int `json:"output"`
	CacheRead int `json:"cache_read"`
	CacheWrite int `json:"cache_write"`
	Cost float64 `json:"cost_usd"`
	Saved float64 `json:"saved_usd"`
	CacheCapable bool `json:"cache_capable"`
}
