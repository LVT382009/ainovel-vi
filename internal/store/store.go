package store

import (
	"fmt"
	"os"
	"sync"

	"github.com/voocel/ainovel-cli/internal/domain"
)

// Store la trang thai quan ly goc, giu tat ca cay con luu tru.
type Store struct {
	dir string

	Progress *ProgressStore
	Outline *OutlineStore
	Drafts *DraftStore
	Summaries *SummaryStore
	RunMeta *RunMetaStore
	Directives *DirectivesStore
	Signals *SignalStore
	Runtime *RuntimeStore
	Characters *CharacterStore
	Cast *CastStore
	World *WorldStore
	Checkpoints *CheckpointStore
	Sessions *SessionStore
	Usage *UsageStore
	Simulation *SimulationStore

	crossMu sync.Mutex // bao ve thao tac lien mien nguyen tu
}

// NewStore tao bo quan ly trang thai, dir la thu muc goc xuat truyen.
func NewStore(dir string) *Store {
	io := newIO(dir)
	outline := NewOutlineStore(io)
	return &Store{
		dir: dir,
		Progress: NewProgressStore(newIO(dir)),
		Outline: outline,
		Drafts: NewDraftStore(newIO(dir)),
		Summaries: NewSummaryStore(newIO(dir), outline),
		RunMeta: NewRunMetaStore(newIO(dir)),
		Directives: NewDirectivesStore(newIO(dir)),
		Signals: NewSignalStore(newIO(dir)),
		Runtime: NewRuntimeStore(newIO(dir)),
		Characters: NewCharacterStore(newIO(dir), outline),
		Cast: NewCastStore(newIO(dir)),
		World: NewWorldStore(newIO(dir)),
		Checkpoints: NewCheckpointStore(io),
		Sessions: NewSessionStore(newIO(dir)),
		Usage: NewUsageStore(newIO(dir)),
		Simulation: NewSimulationStore(newIO(dir)),
	}
}

// Dir tra ve thu muc goc xuat truyen.
func (s *Store) Dir() string { return s.dir }

// CheckConsistency kiem tra ngam lop su thuc mot lan, dung khi khoi dong/khoi phuc de tao canh bao.
// Chi doc thoi: khong sua du lieu, chi tra ve mo ta van de co the doc. Bo goi quyet dinh cach hien thi (log / UI).
// De tranh quet toan thu muc gay tang IO, chi kiem tra cac diem quan trong cua Progress:
// - Chuong hoan thanh cuoi cung phai ton tai ban chinh trong chapters/
// - Trong che do Layered, Volume/Arc hien tai phai tim thay trong layered_outline
func (s *Store) CheckConsistency() []string {
	var warnings []string
	progress, err := s.Progress.Load()
	if err != nil || progress == nil {
		return warnings
	}
	if n := len(progress.CompletedChapters); n > 0 {
		lastCh := progress.CompletedChapters[n-1]
		if text, err := s.Drafts.LoadChapterText(lastCh); err == nil && text == "" {
			warnings = append(warnings, fmt.Sprintf("progress danh dau chuong %d da hoan thanh, nhung chapters/%02d.md khong ton tai hoac trong", lastCh, lastCh))
		}
	}
	if progress.Layered && progress.CurrentVolume > 0 && progress.CurrentArc > 0 {
		volumes, err := s.Outline.LoadLayeredOutline()
		if err == nil && len(volumes) > 0 {
			found := false
			for _, v := range volumes {
				if v.Index != progress.CurrentVolume {
					continue
				}
				for _, a := range v.Arcs {
					if a.Index == progress.CurrentArc {
						found = true
						break
					}
				}
				break
			}
			if !found {
				warnings = append(warnings, fmt.Sprintf("progress hien tai V%d A%d khong tim thay muc tuong ung trong dai cuong phan lop", progress.CurrentVolume, progress.CurrentArc))
			}
		}
	}
	return warnings
}

// FoundationMissing tra ve cac muc con thieu trong co ban, sap xep theo thu tu on dinh dung cho Prompt/Reminder.
// Che do truyen dai (da co layered_outline) yeu cau them compass.
func (s *Store) FoundationMissing() []string {
	var missing []string
	if p, _ := s.Outline.LoadPremise(); p == "" {
		missing = append(missing, "premise")
	}
	if o, _ := s.Outline.LoadOutline(); len(o) == 0 {
		missing = append(missing, "outline")
	}
	if c, _ := s.Characters.Load(); len(c) == 0 {
		missing = append(missing, "characters")
	}
	if r, _ := s.World.LoadWorldRules(); len(r) == 0 {
		missing = append(missing, "world_rules")
	}
	if layered, _ := s.Outline.LoadLayeredOutline(); len(layered) > 0 {
		if c, _ := s.Outline.LoadCompass(); c == nil {
			missing = append(missing, "compass")
		}
	}
	return missing
}

// Init tao cau truc thu muc con can thiet.
func (s *Store) Init() error {
	return s.Progress.io.EnsureDirs([]string{
		"chapters", "summaries", "drafts", "reviews", "meta", "meta/runtime", "meta/runtime/tasks", "meta/sessions", "meta/sessions/agents",
	})
}

// ── liên miềnđiều phốiphương thức ──

// ExpandArc sẽ骨架chuỗimở为chi tiếtchương(Outline + Progress 联动).
func (s *Store) ExpandArc(volumeIdx, arcIdx int, chapters []domain.OutlineEntry) error {
	s.crossMu.Lock()
	defer s.crossMu.Unlock()

	s.Outline.io.mu.Lock()
	defer s.Outline.io.mu.Unlock()

	volumes, err := s.Outline.expandArcUnlocked(volumeIdx, arcIdx, chapters)
	if err != nil {
		return err
	}

	s.Progress.io.mu.Lock()
	defer s.Progress.io.mu.Unlock()

	p, err := s.Progress.loadUnlocked()
	if err != nil {
		return err
	}
	if p == nil {
		p = &domain.Progress{}
	}
	p.TotalChapters = domain.TotalChapters(volumes)
	return s.Progress.saveUnlocked(p)
}

// AppendVolume thêm vào新tập到分层đại cương末尾(Outline + Progress 联动).
func (s *Store) AppendVolume(vol domain.VolumeOutline) error {
	s.crossMu.Lock()
	defer s.crossMu.Unlock()

	s.Outline.io.mu.Lock()
	defer s.Outline.io.mu.Unlock()

	volumes, err := s.Outline.appendVolumeUnlocked(vol)
	if err != nil {
		return err
	}

	s.Progress.io.mu.Lock()
	defer s.Progress.io.mu.Unlock()

	p, err := s.Progress.loadUnlocked()
	if err != nil {
		return err
	}
	if p == nil {
		p = &domain.Progress{}
	}
	p.TotalChapters = domain.TotalChapters(volumes)
	return s.Progress.saveUnlocked(p)
}

// ClearHandledSteer nguyên tử性清除 PendingSteer 并đặt lại FlowSteering trạng thái
// (RunMeta + Progress 联动).
func (s *Store) ClearHandledSteer() error {
	s.crossMu.Lock()
	defer s.crossMu.Unlock()

	s.RunMeta.io.mu.Lock()
	defer s.RunMeta.io.mu.Unlock()

	meta, err := s.RunMeta.loadUnlocked()
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if meta != nil && meta.PendingSteer != "" {
		meta.PendingSteer = ""
		if err := s.RunMeta.saveUnlocked(*meta); err != nil {
			return err
		}
	}

	s.Progress.io.mu.Lock()
	defer s.Progress.io.mu.Unlock()

	p, err := s.Progress.loadUnlocked()
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if p != nil && p.Flow == domain.FlowSteering {
		if err := domain.ValidateFlowTransition(p.Flow, domain.FlowWriting); err != nil {
			return err
		}
		p.Flow = domain.FlowWriting
		if err := s.Progress.saveUnlocked(p); err != nil {
			return err
		}
	}
	return nil
}
