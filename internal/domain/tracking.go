package domain

// StateChange nhân vật/实体trạng thái变化ghi chép.
type StateChange struct {
	Chapter  int    `json:"chapter"`
	Entity   string `json:"entity"`              // nhân vật名或实体名
	Field    string `json:"field"`               // 变化属性:realm/location/status/power/relation 等
	OldValue string `json:"old_value,omitempty"` // 变化trước（首次出现可空）
	NewValue string `json:"new_value"`           // 变化sau
	Reason   string `json:"reason,omitempty"`    // 变化原因
}
