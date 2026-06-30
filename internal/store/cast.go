package store

import (
	"os"
	"slices"
	"sort"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// CastStore quản lý配角名册(meta/cast_ledger.json).
//
// 配角名册ghi chép"出现过有名字thứ yếunhân vật"，với characters.json(lõinhân vật档案)正交:
// - characters.json:Architect rõthiết kế主角 + th then chốt配角，写作期khôngsửa
// - cast_ledger.json:commit_chapter công cụtự động累加，所有有名字非lõi配角
//
// MergeAppearances 是幂等:同一章lặp lại commit không会lặp lại累加 AppearanceCount.
type CastStore struct{ io *IO }

func NewCastStore(io *IO) *CastStore { return &CastStore{io: io} }

const castLedgerPath = "meta/cast_ledger.json"

// Load đọc配角名册.tệpkhông存在时trả về空lát.
func (s *CastStore) Load() ([]domain.CastEntry, error) {
	var entries []domain.CastEntry
	if err := s.io.ReadJSON(castLedgerPath, &entries); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}

// Save tổng thểlưu配角名册(nguyên tửghi).
func (s *CastStore) Save(entries []domain.CastEntry) error {
	return s.io.WriteJSON(castLedgerPath, entries)
}

// MergeAppearances 把本章xuất hiệnghi chéphợp nhất进名册.
//
// tham số:
// - chapter: 本章号
// - characters: 本章xuất hiện名字mảng(来自 commit_chapter.Characters)
// - intros: Writer rõkhai báo新nhân vật简介(首次xuất hiện或bổ sung BriefRole)
// - knownCore: characters.json trongđã有lõinhân vật名tập hợp(这些bỏ qua ledger ghi)
//
// 行为:
// - 名字在 knownCore trong:bỏ qua(lõinhân vật档案是其唯一ghi chép入口)
// - 名字đã在 ledger 且 chapter đã在 AppearanceChapters:完全bỏ qua(幂等)
// - 名字đã在 ledger 但 chapter 是新:cập nhật LastSeenChapter + thêm vào chapter + count++
// - 名字chưa在 ledger:新增条目
// - intros trong BriefRole 仅在 ledger 条目 BriefRole 仍为空时采用，避免覆盖更早简介
func (s *CastStore) MergeAppearances(
	chapter int,
	characters []string,
	intros []domain.CastIntro,
	knownCore map[string]bool,
) error {
	if chapter <= 0 || len(characters) == 0 {
		return nil
	}
	return s.io.WithWriteLock(func() error {
		var entries []domain.CastEntry
		if err := s.io.ReadJSONUnlocked(castLedgerPath, &entries); err != nil && !os.IsNotExist(err) {
			return err
		}

		introMap := make(map[string]string, len(intros))
		for _, in := range intros {
			if in.Name != "" {
				introMap[in.Name] = in.BriefRole
			}
		}

		index := make(map[string]int, len(entries))
		for i, e := range entries {
			index[e.Name] = i
			for _, alias := range e.Aliases {
				index[alias] = i
			}
		}

		seen := make(map[string]bool, len(characters))
		for _, name := range characters {
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			if knownCore[name] {
				continue
			}
			if i, ok := index[name]; ok {
				entry := &entries[i]
				if !slices.Contains(entry.AppearanceChapters, chapter) {
					entry.AppearanceChapters = append(entry.AppearanceChapters, chapter)
					entry.AppearanceCount = len(entry.AppearanceChapters)
					if chapter > entry.LastSeenChapter {
						entry.LastSeenChapter = chapter
					}
					if chapter < entry.FirstSeenChapter || entry.FirstSeenChapter == 0 {
						entry.FirstSeenChapter = chapter
					}
				}
				if entry.BriefRole == "" {
					if br, ok := introMap[name]; ok && br != "" {
						entry.BriefRole = br
					}
				}
				continue
			}
			entries = append(entries, domain.CastEntry{
				Name: name,
				BriefRole: introMap[name],
				FirstSeenChapter: chapter,
				LastSeenChapter: chapter,
				AppearanceCount: 1,
				AppearanceChapters: []int{chapter},
			})
		}
		return s.io.WriteJSONUnlocked(castLedgerPath, entries)
	})
}

// RecentActive trả về最近hoạt động N 条配角条目(按 LastSeenChapter 倒序).
// 用于 novel_context 召回 Writer 写下一章时可能cần"近期xuất hiện配角".
//
// đã升格到 characters.json 条目(Promoted=true)会đượcbỏ qua，避免vớilõi档案lặp lại召回.
func (s *CastStore) RecentActive(limit int) ([]domain.CastEntry, error) {
	if limit <= 0 {
		return nil, nil
	}
	entries, err := s.Load()
	if err != nil {
		return nil, err
	}
	active := entries[:0:0]
	for _, e := range entries {
		if e.Promoted {
			continue
		}
		active = append(active, e)
	}
	if len(active) == 0 {
		return nil, nil
	}
	sort.Slice(active, func(i, j int) bool {
		if active[i].LastSeenChapter != active[j].LastSeenChapter {
			return active[i].LastSeenChapter > active[j].LastSeenChapter
		}
		return active[i].AppearanceCount > active[j].AppearanceCount
	})
	if len(active) > limit {
		active = active[:limit]
	}
	return active, nil
}
