package store

import (
	"os"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
)

// UsageStore lưu trữ bền vững token / chi phí tích lũy vào meta/usage.json.
// Ghi qua atomic write của IO (tmp + rename), Save mỗi lần ghi đè toàn bộ state.
type UsageStore struct{ io *IO }

func NewUsageStore(io *IO) *UsageStore { return &UsageStore{io: io} }

// Load đọc usage.json. Khi tệp không tồn tại hoặc phiên bản schema không khớp thì trả về (nil, nil),
// bên gọi quyết định có dùng session replay để hồi phục hay không.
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

// Save ghi đè toàn bộ state xuống đĩa. Bên gọi chịu trách nhiệm debounce / tiết lưu.
func (s *UsageStore) Save(state domain.UsageState) error {
	state.Schema = domain.UsageSchemaVersion
	return s.io.WriteJSON("meta/usage.json", state)
}
