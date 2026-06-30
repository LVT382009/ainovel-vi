package domain

// StateChange nhân vật/实体trạng tháithay đổighi chép.
type StateChange struct {
	Chapter int `json:"chapter"`
	Entity string `json:"entity"` // nhân vật名或实体名
	Field string `json:"field"` // thay đổithuộc tính:realm/location/status/power/relation 等
	OldValue string `json:"old_value,omitempty"` // thay đổitrước(首次出现可空)
	NewValue string `json:"new_value"` // thay đổisau
	Reason string `json:"reason,omitempty"` // thay đổinguyên nhân
}
