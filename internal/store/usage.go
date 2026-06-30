package store

import (
	"os"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// UsageStore bền化 token / cost tích lũy用量到 meta/usage.json.
// ghi走 IO atomic write(tmp + rename)，Save đường dẫn每次đầy đủ覆盖整个 state.
type UsageStore struct{ io *IO }

func NewUsageStore(io *IO) *UsageStore { return &UsageStore{io: io} }

// Load đọc usage.json.tệpkhông存在或 schema phiên bảnkhôngkhớp时trả về (nil, nil)，
// 由调用方决定是否走 session replay 一次性回填.
func (s *UsageStore) Load() (*domain.UsageState, error) {
	var state domain.UsageState
	if err := s.io.ReadJSON("meta/usage.json", &state); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if state.Schema != domain.UsageSchemaVersion {
		return nil, nil
	}
	return &state, nil
}

// Save 把 state đầy đủ覆盖ghi xuống.调用方负责 debounce / 节流.
func (s *UsageStore) Save(state domain.UsageState) error {
	state.Schema = domain.UsageSchemaVersion
	return s.io.WriteJSON("meta/usage.json", state)
}
