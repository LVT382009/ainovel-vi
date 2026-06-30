package store

import (
	"fmt"
	"os"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// maxDirectives 是长效指令sức chứagiới hạn trên:防止挂机数月sau信封拖着一长串lịch sử干预
// (大信封撑ngữ cảnh变体).超限由 coordinator 裁定先 remove hợp nhất旧要求.
const maxDirectives = 20

// DirectivesStore quản lý用户长效sáng tác指令(meta/user_directives.json).
type DirectivesStore struct{ io *IO }

func NewDirectivesStore(io *IO) *DirectivesStore { return &DirectivesStore{io: io} }

// Load đọctoàn bộ长效指令.tệpkhông存在时trả về空列表.
func (s *DirectivesStore) Load() ([]domain.UserDirective, error) {
	s.io.mu.RLock()
	defer s.io.mu.RUnlock()
	return s.loadUnlocked()
}

// Add thêm vào一条长效指令并trả vềcập nhậtsautoàn bộ列表.
// Text vớiđã有条目完全giống时khônglặp lạithêm vào(幂等);超过sức chứagiới hạn trên时trả vềlỗi.
func (s *DirectivesStore) Add(d domain.UserDirective) ([]domain.UserDirective, error) {
	var list []domain.UserDirective
	err := s.io.WithWriteLock(func() error {
		existing, err := s.loadUnlocked()
		if err != nil {
			return err
		}
		for _, e := range existing {
			if e.Text == d.Text {
				list = existing
				return nil
			}
		}
		if len(existing) >= maxDirectives {
			return fmt.Errorf("长效指令đã达giới hạn trên %d 条，请先用 remove xóa或hợp nhất旧要求再添加", maxDirectives)
		}
		list = append(existing, d)
		return s.io.WriteJSONUnlocked("meta/user_directives.json", list)
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// Remove 按 1-based 序号xóa一条长效指令并trả vềcập nhậtsautoàn bộ列表.
func (s *DirectivesStore) Remove(index int) ([]domain.UserDirective, error) {
	var list []domain.UserDirective
	err := s.io.WithWriteLock(func() error {
		existing, err := s.loadUnlocked()
		if err != nil {
			return err
		}
		if index < 1 || index > len(existing) {
			return fmt.Errorf("序号 %d 超出phạm vi(hiện tại共 %d 条)", index, len(existing))
		}
		list = append(existing[:index-1], existing[index:]...)
		return s.io.WriteJSONUnlocked("meta/user_directives.json", list)
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (s *DirectivesStore) loadUnlocked() ([]domain.UserDirective, error) {
	var list []domain.UserDirective
	if err := s.io.ReadJSONUnlocked("meta/user_directives.json", &list); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return list, nil
}
