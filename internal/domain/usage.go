package domain

import "time"

// UsageSchemaVersion là số phiên bản tương thích của meta/usage.json.
// Tương lai nếu ngữ nghĩa trường AgentUsageTotals thay đổi, tăng giá trị này; UsageStore.Load thấy phiên bản khác nên bỏ qua và kích hoạt replay để tái tạo.
const UsageSchemaVersion = 2

// UsageState là ảnh chụp có thể lưu trữ của token / chi phí tích lũy.
// Trong bộ nhớ do UsageTracker duy trì, định kỳ debounce ghi xuống meta/usage.json.
//
// Chú ý: samples cửa sổ trượt bên trong UsageTracker ("tỉ lệ trúng N lần gần đây") **không lưu trữ** ——
// Nó chỉ phục vụ chẩn đoán ngắn hạn UI, tiến trình khởi động lại bắt đầu từ rỗng tích lũy lại vài vòng là phục hồi ngữ nghĩa.
// MissingAssistantUsage giữ lưu trữ, tích lũy xuyên khởi động lại có giá trị chẩn đoán hơn.
type UsageState struct {
	Schema       int                         `json:"schema"`
	UpdatedAt    time.Time                   `json:"updated_at"`
	Overall      AgentUsageTotals            `json:"overall"`
	PerAgent     map[string]AgentUsageTotals `json:"per_agent"`
	PerModel     map[string]AgentUsageTotals `json:"per_model,omitempty"`
	MissingUsage int                         `json:"missing_assistant_usage"`
}

// AgentUsageTotals là hình thái có thể lưu trữ của bộ đếm tích lũy của một vai (hoặc overall).
type AgentUsageTotals struct {
	Input        int     `json:"input"`
	Output       int     `json:"output"`
	CacheRead    int     `json:"cache_read"`
	CacheWrite   int     `json:"cache_write"`
	Cost         float64 `json:"cost_usd"`
	Saved        float64 `json:"saved_usd"`
	CacheCapable bool    `json:"cache_capable"`
}
