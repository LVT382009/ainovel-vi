package domain

import (
	"fmt"
	"time"
)

// ScopeKind nhận dạng checkpoint vai trò域kiểu.
type ScopeKind string

const (
	ScopeChapter ScopeKind = "chapter"
	ScopeArc ScopeKind = "arc"
	ScopeVolume ScopeKind = "volume"
	ScopeGlobal ScopeKind = "global"
)

// Scope 定位一条 checkpoint 所属sáng tácphạm vi.
type Scope struct {
	Kind ScopeKind `json:"kind"`
	Chapter int `json:"chapter,omitempty"`
	Volume int `json:"volume,omitempty"`
	Arc int `json:"arc,omitempty"`
}

// ChapterScope 构造一个chương级 Scope.
func ChapterScope(chapter int) Scope {
	return Scope{Kind: ScopeChapter, Chapter: chapter}
}

// ArcScope 构造一个chuỗi级 Scope.
func ArcScope(volume, arc int) Scope {
	return Scope{Kind: ScopeArc, Volume: volume, Arc: arc}
}

// VolumeScope 构造一个tập级 Scope.
func VolumeScope(volume int) Scope {
	return Scope{Kind: ScopeVolume, Volume: volume}
}

// GlobalScope 构造一个toàn cục Scope.
func GlobalScope() Scope {
	return Scope{Kind: ScopeGlobal}
}

func (s Scope) String() string {
	switch s.Kind {
	case ScopeChapter:
		return fmt.Sprintf("chapter:%d", s.Chapter)
	case ScopeArc:
		return fmt.Sprintf("arc:v%da%d", s.Volume, s.Arc)
	case ScopeVolume:
		return fmt.Sprintf("volume:%d", s.Volume)
	default:
		return "global"
	}
}

// Matches 判断两个 Scope 是否giống.
func (s Scope) Matches(other Scope) bool {
	if s.Kind != other.Kind {
		return false
	}
	switch s.Kind {
	case ScopeChapter:
		return s.Chapter == other.Chapter
	case ScopeArc:
		return s.Volume == other.Volume && s.Arc == other.Arc
	case ScopeVolume:
		return s.Volume == other.Volume
	default:
		return true
	}
}

// Checkpoint ghi chép某个 step thành cônghoàn thành事实.
// 由công cụ在nguyên tửghi xuốngsauthêm vào到 JSONL，是khôi phục和quan sát唯一事实来源.
type Checkpoint struct {
	Seq int64 `json:"seq"`
	Scope Scope `json:"scope"`
	Step string `json:"step"`
	Artifact string `json:"artifact,omitempty"`
	Digest string `json:"digest,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
}
