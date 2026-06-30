package domain

import "time"

// RuntimeQueuePriority 表示đang chạy时hàng đợiưu tiên.
type RuntimeQueuePriority string

const (
	RuntimePriorityControl RuntimeQueuePriority = "control"
	RuntimePriorityBackground RuntimeQueuePriority = "background"
)

// RuntimeQueueKind 表示đang chạy时hàng đợi项kiểu.
type RuntimeQueueKind string

const (
	RuntimeQueueUIEvent RuntimeQueueKind = "ui_event"
	RuntimeQueueStreamDelta RuntimeQueueKind = "stream_delta"
	RuntimeQueueStreamClear RuntimeQueueKind = "stream_clear"
	RuntimeQueueControl RuntimeQueueKind = "control"
)

// RuntimeQueueItem 是thống nhấtđang chạy时hàng đợibền化ghi chép.
type RuntimeQueueItem struct {
	Seq int64 `json:"seq"`
	Time time.Time `json:"time"`
	Kind RuntimeQueueKind `json:"kind"`
	Priority RuntimeQueuePriority `json:"priority"`
	TaskID string `json:"task_id,omitempty"`
	Agent string `json:"agent,omitempty"`
	Category string `json:"category,omitempty"`
	Summary string `json:"summary,omitempty"`
	Payload any `json:"payload,omitempty"`
}

// RuntimeTaskLogEntry 是单nhiệm vụđang chạynhật kýbền化ghi chép.
type RuntimeTaskLogEntry struct {
	Time time.Time `json:"time"`
	TaskID string `json:"task_id,omitempty"`
	Agent string `json:"agent,omitempty"`
	Event string `json:"event"`
	Tool string `json:"tool,omitempty"`
	Summary string `json:"summary,omitempty"`
	Payload any `json:"payload,omitempty"`
}
