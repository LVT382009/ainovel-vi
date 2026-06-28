package host

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/voocel/agentcore"
	corecontext "github.com/voocel/agentcore/context"
	"github.com/ainovel-vi/ainovel-cli/assets"
	"github.com/ainovel-vi/ainovel-cli/internal/agents"
	"github.com/ainovel-vi/ainovel-cli/internal/agents/ctxpack"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/host/exp"
	"github.com/ainovel-vi/ainovel-cli/internal/host/flow"
	"github.com/ainovel-vi/ainovel-cli/internal/host/imp"
	"github.com/ainovel-vi/ainovel-cli/internal/host/sim"
	modelreg "github.com/ainovel-vi/ainovel-cli/internal/models"
	"github.com/ainovel-vi/ainovel-cli/internal/notify"
	"github.com/ainovel-vi/ainovel-cli/internal/rules"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
	"github.com/ainovel-vi/ainovel-cli/internal/tools"
)

// Host là lớp vỏ mỏng thời gian chạy.
// Trách nhiệm: khởi động/phục hồi/chèn can thiệp/xuất chiếu sự kiện/quản lý mô hình.
// Không ra quyết định điều phối nào, không tự động tiếp tục khi rảnh.
type Host struct {
	cfg               bootstrap.Config
	bundle            assets.Bundle
	store             *storepkg.Store
	models            *bootstrap.ModelSet
	coordinator       *agentcore.Agent
	coordinatorCtxMgr *corecontext.ContextEngine // Khi chuyển mô hình default/coordinator thì liên động SetContextWindow + SetReserveTokens
	thinkingApplier   agents.ApplyThinking       // /model điều chỉnh cường độ suy nghĩ thì liên động live agent (coordinator + sub-agent)
	askUser           *tools.AskUserTool
	writerRestore     *ctxpack.WriterRestorePack
	observer          *observer
	router            *flow.Dispatcher
	routerDetach      func()
	usage             *UsageTracker
	usageCancel       context.CancelFunc // Dừng autoSaveLoop và kích hoạt flush lần cuối
	budget            *BudgetSentinel    // Chính sách ngân sách; nil nếu chưa bật (phương thức nil an toàn)
	budgetDetach      func()
	notifier          *notify.Notifier // Cảnh báo không giám sát; nil nếu chưa bật (Send nil an toàn)

	events   chan Event
	streamCh chan string
	done     chan struct{}

	mu         sync.Mutex
	lifecycle  lifecycle
	cocreating bool // Đánh dấu chiếm đóng đồng sáng tạo giai đoạn: chặn can thiệp đồng thời import/simulate/continue trong cửa sổ paused
	closeOnce  sync.Once
}

type lifecycle string

const (
	lifecycleIdle      lifecycle = "idle"
	lifecycleRunning   lifecycle = "running"
	lifecyclePaused    lifecycle = "paused"
	lifecycleCompleted lifecycle = "completed"
)

// New tạo Host.
func New(cfg bootstrap.Config, bundle assets.Bundle) (*Host, error) {
	cfg.FillDefaults()
	if err := cfg.ValidateBase(); err != nil {
		return nil, err
	}
	slog.Info("khởi động", "module", "boot", "provider", cfg.Provider, "model", cfg.ModelName, "output", cfg.OutputDir)

	// Khởi động goroutine hậu trường làm mới metadata mô hình từ OpenRouter (cửa sổ/giá), cache đĩa 24h.
	modelreg.StartPricingRefresh(modelreg.DefaultRegistry(), bootstrap.DefaultConfigDir())

	store := storepkg.NewStore(cfg.OutputDir)
	if err := store.Init(); err != nil {
		return nil, fmt.Errorf("init store: %w", err)
	}

	models, err := bootstrap.NewModelSet(cfg)
	if err != nil {
		return nil, fmt.Errorf("create models: %w", err)
	}
	slog.Info("mô hình sẵn sàng", "module", "boot", "summary", models.Summary())

	usage := NewUsageTracker(models, store)
	// Ưu tiên đọc meta/usage.json; các trường hợp sau sẽ dùng sessions/*.jsonl hồi_fill một lần:
	//   - Tệp không tồn tại (lần đầu nâng cấp lên phiên bản có lưu trữ)
	//   - Phiên bản schema không khớp (sau nâng cấp tương lai sẽ bỏ định dạng cũ)
	//   - Tệp tồn tại nhưng hỏng / lỗi IO (không để dữ liệu xấu khiến tổng tích lũy vĩnh viễn bằng 0)
	// Hồi_fill xong lập tức SaveNow, cố kết quả, lần khởi động sau Load trúng ngay.
	loaded, loadErr := usage.LoadFromStore()
	if loadErr != nil {
		slog.Warn("tải usage thất bại, sẽ thử hồi_fill từ sessions", "module", "usage", "err", loadErr)
	}
	if !loaded {
		if n, err := usage.ReplaySessions(cfg.OutputDir); err != nil {
			slog.Warn("usage replay thất bại", "module", "usage", "err", err)
		} else if n > 0 {
			slog.Info("usage hồi_fill từ session hoàn thành", "module", "usage", "messages", n)
			if err := usage.SaveNow(); err != nil {
				slog.Warn("lưu usage thất bại sau hồi_fill", "module", "usage", "err", err)
			}
		}
	}
	usageCtx, usageCancel := context.WithCancel(context.Background())
	usage.StartAutoSave(usageCtx)

	coordinator, askUser, restore, coordinatorCtxMgr, applyThinking := agents.BuildCoordinator(cfg, store, models, bundle, usage.Record)
	store.Signals.ClearStaleSignals()

	h := &Host{
		cfg:               cfg,
		bundle:            bundle,
		store:             store,
		models:            models,
		coordinator:       coordinator,
		coordinatorCtxMgr: coordinatorCtxMgr,
		thinkingApplier:   applyThinking,
		askUser:           askUser,
		writerRestore:     restore,
		usage:             usage,
		usageCancel:       usageCancel,
		events:            make(chan Event, 100),
		streamCh:          make(chan string, 256),
		done:              make(chan struct{}, 4),
		lifecycle:         lifecycleIdle,
	}
	h.observer = newObserver(coordinator, store, h.emitEvent, h.emitDelta, h.emitClear)
	if cfg.Notify.IsEnabled() {
		h.notifier = notify.New(cfg.Notify.Command, cfg.Notify.Events)
	}
	// Đăng ký lính gác ngân sách phải trước Dispatcher: cùng một sự kiện ranh giới sub-agent, Abort và FollowUp
	// cạnh tranh, Sentinel đặt Abort trước khiến phân phối của Dispatcher tự nhiên trượt, tầng định tuyến không nhận ngân sách.
	if sentinel := NewBudgetSentinel(cfg.Budget,
		func() float64 { c, _, _, _, _ := usage.Totals(); return c },
		func(reason string) { h.abortWithEvent(reason, "error") },
		func(level, summary string) {
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: level})
			h.notifier.Send(notify.Notification{Kind: "budget", Level: level, Title: "ainovel: ngân sách", Body: summary})
		},
	); sentinel != nil {
		h.budget = sentinel
		usage.SetOnCost(sentinel.OnCost)
		h.budgetDetach = coordinator.Subscribe(sentinel.HandleEvent)
		// Cảnh báo vùng mù tính phí: mô hình không báo usage thì chi phí luôn 0, ngân sách không bao giờ kích hoạt — cầu chì chưa nối phải báo người.
		usage.SetOnMissingUsage(func() {
			const blind = "vùng mù ngân sách: mô hình không trả về dữ liệu usage, thống kê chi phí bằng 0, giới hạn ngân sách không kích hoạt (mô hình tùy chỉnh vui lòng xác nhận giá trong registry hoặc include_usage upstream)"
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: blind, Level: "warn"})
			h.notifier.Send(notify.Notification{Kind: "budget", Level: "warn", Title: "ainovel: ngân sách", Body: blind})
		})
	}
	h.router = flow.NewDispatcher(coordinator, store)
	// Cảnh báo lệnh lặp: thuần telemetry, khi treo máy "mô hình có thể đang quay tại chỗ" đáng báo người xem.
	// Luồng sự kiện và notify phát thành cặp — notify chỉ là bản sao ngoại màn của sự kiện nội màn (kiến trúc §2.3).
	h.router.SetOnRepeat(func(agent, task string, n int) {
		body := fmt.Sprintf("Cùng một lệnh đã được ban hành lần thứ %d (%s): %s", n, agent, task)
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "lệnh lặp: " + body, Level: "warn"})
		h.notifier.Send(notify.Notification{Kind: "repeat", Level: "warn", Title: "ainovel: lệnh lặp", Body: body})
	})
	h.routerDetach = h.router.Attach()

	if err := store.RunMeta.Init(cfg.Style, cfg.Provider, cfg.ModelName); err != nil {
		slog.Error("khởi tạo metadata chạy thất bại", "module", "boot", "err", err)
	}

	return h, nil
}

// ── Vòng đời ──

// Start chế độ mới: khởi tạo tiến độ và khởi động vòng lặp dài coordinator.
func (h *Host) Start(prompt string) error {
	return h.StartPrepared(BuildStartPrompt(prompt))
}

// StartPrepared sử dụng prompt khởi động đã biên soạn hoàn chỉnh để bắt đầu sáng tác.
func (h *Host) StartPrepared(promptText string) error {
	h.mu.Lock()
	if h.lifecycle == lifecycleRunning {
		h.mu.Unlock()
		return fmt.Errorf("already running")
	}
	if h.cocreating {
		h.mu.Unlock()
		return fmt.Errorf("đồng sáng tạo giai đoạn đang diễn ra, vui lòng kết thúc đồng sáng tạo trước")
	}
	h.mu.Unlock()

	promptText = strings.TrimSpace(promptText)
	if promptText == "" {
		return fmt.Errorf("prompt is required")
	}
	if err := h.budget.Refuse(); err != nil {
		return err
	}
	if err := h.store.Checkpoints.Reset(); err != nil {
		return fmt.Errorf("reset checkpoints: %w", err)
	}
	if err := h.store.Progress.Init("", 0); err != nil {
		return fmt.Errorf("init progress: %w", err)
	}

	slog.Info("bắt đầu sáng tác", "module", "host", "prompt_len", len(promptText))
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "bắt đầu sáng tác", Level: "info"})
	h.observer.setAborting(false)
	// Trước tiên đặt lại theo dõi lặp và bật định tuyến, rồi khởi động Prompt, tránh sự kiện vòng đầu đến trước Enable
	h.router.ResetRepeat()
	h.router.Enable()
	if err := h.coordinator.Prompt(context.Background(), promptText); err != nil {
		return fmt.Errorf("prompt: %w", err)
	}
	// Chủ động phân phối lệnh đầu tiên: nếu đã vào giai đoạn viết (Phase=Writing), Host ban hành ngay;
	// Giai đoạn quy hoạch Route trả nil, không tác dụng phụ.
	h.router.Dispatch()

	h.mu.Lock()
	h.lifecycle = lifecycleRunning
	h.mu.Unlock()
	go h.waitDone()
	return nil
}

// Resume chế độ phục hồi: từ checkpoint + progress tạo resume prompt và khởi động.
func (h *Host) Resume() (string, error) {
	h.mu.Lock()
	if h.lifecycle == lifecycleRunning {
		h.mu.Unlock()
		return "", fmt.Errorf("already running")
	}
	if h.cocreating {
		h.mu.Unlock()
		return "", fmt.Errorf("đồng sáng tạo giai đoạn đang diễn ra, vui lòng kết thúc đồng sáng tạo trước")
	}
	h.mu.Unlock()

	prompt, label, err := buildResumePrompt(h.store)
	if err != nil {
		return "", err
	}
	if label == "" {
		return "", nil // chế độ mới, không phục hồi
	}
	if err := h.budget.Refuse(); err != nil {
		return "", err
	}

	slog.Info("phục hồi sáng tác", "module", "host", "label", label)
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "phục hồi sáng tác: " + label, Level: "info"})
	for _, w := range h.store.CheckConsistency() {
		slog.Warn("cảnh báo nhất quán", "module", "host", "detail", w)
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "cảnh báo nhất quán: " + w, Level: "warn"})
	}
	h.refreshWriterRestore()
	h.observer.setAborting(false)
	h.router.ResetRepeat()
	h.router.Enable()
	if err := h.coordinator.Prompt(context.Background(), prompt); err != nil {
		return "", fmt.Errorf("resume prompt: %w", err)
	}
	// Chủ động phân phối lệnh đầu tiên, tránh Coordinator chỉ trả văn bản cho resume prompt và StopGuard chặn lặp lại.
	h.router.Dispatch()

	h.mu.Lock()
	h.lifecycle = lifecycleRunning
	h.mu.Unlock()
	go h.waitDone()
	return label, nil
}

// interventionMsg đóng gói văn bản người dùng thành tin nhắn can thiệp Coordinator có thể nhận diện.
// Steer và Continue dùng chung framing: lệnh người dùng từ cả hai đầu vào đều mang tiền tố `[can thiệp người dùng]`,
// mới kích hoạt ổn định phân loại can thiệp của coordinator.md. Nếu không, văn bản trần của Continue sẽ vượt qua quy tắc định tuyến,
// Coordinator mất neo phân loại và sai lệch điều phối sub-agent (từng dẫn đến "sửa chuong đã viết" bị phân cho writer va chạm bảo vệ edit_chapter).
func interventionMsg(text string) agentcore.Message {
	return agentcore.UserMsg("[can thiệp người dùng] " + text)
}

// Continue tiếp tục với prompt chỉ định. Gọi khi người dùng nhập vào ô nhập sau khi dừng.
func (h *Host) Continue(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("text is required")
	}
	h.mu.Lock()
	if h.cocreating {
		h.mu.Unlock()
		return fmt.Errorf("đồng sáng tạo giai đoạn đang diễn ra, vui lòng kết thúc đồng sáng tạo trước")
	}
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	h.emitEvent(Event{Time: time.Now(), Category: "USER", Summary: "[tiếp tục] " + text, Level: "info"})

	if running {
		h.coordinator.FollowUp(interventionMsg(text))
		return nil
	}
	// Sau khi dừng → chèn và tự phục hồi (phục hồi run cũng bị ràng buộc trước ngân sách)
	if err := h.budget.Refuse(); err != nil {
		return err
	}
	h.refreshWriterRestore()
	h.observer.setAborting(false)
	_, err := h.coordinator.Inject(interventionMsg(text))
	if err != nil {
		return fmt.Errorf("inject: %w", err)
	}
	h.mu.Lock()
	h.lifecycle = lifecycleRunning
	h.mu.Unlock()
	go h.waitDone()
	return nil
}

// Steer gửi can thiệp người dùng.
func (h *Host) Steer(text string) {
	h.mu.Lock()
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	h.emitEvent(Event{Time: time.Now(), Category: "USER", Summary: "[can thiệp người dùng] " + text, Level: "info"})

	msg := interventionMsg(text)
	if running {
		if _, err := h.coordinator.Inject(msg); err != nil {
			slog.Error("steer inject thất bại", "module", "host", "err", err)
		}
		return
	}
	// Dừng máy: lưu trữ cho lần khởi động tiếp theo + phản hồi trạng thái hệ thống ("đã lưu" là gợi ý hệ thống ngoài sự kiện USER)
	_ = h.store.RunMeta.SetPendingSteer(text)
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "can thiệp đã lưu, sẽ hiệu lực khi khởi động lần sau", Level: "info"})
}

// Abort tạm dừng coordinator hiện tại.
func (h *Host) Abort() bool {
	return h.abortWithEvent("người dùng tạm dừng sáng tác hiện tại", "warn")
}

// abortWithEvent thực hiện tạm dừng với sự kiện nguyên nhân chỉ định. Dừng ngân sách và tạm dừng thủ công dùng chung cơ chế dừng,
// chỉ khác văn bản sự kiện (dừng ngân sách = lệnh Abort người dùng đã ký trước, ngữ nghĩa tương đương tạm dừng thủ công).
func (h *Host) abortWithEvent(summary, level string) bool {
	h.mu.Lock()
	running := h.lifecycle == lifecycleRunning
	if running {
		h.lifecycle = lifecyclePaused
	}
	h.mu.Unlock()
	if !running {
		return false
	}
	// Đặt cờ phải trước coordinator.Abort: cancel truyền sẽ lập tức gây sự kiện stream init / subagent
	// thất bại, observer dùng cờ này nhận diện là nhiễu abort phát sinh và triệt tiêu.
	h.observer.setAborting(true)
	h.coordinator.Abort()
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: level})
	return true
}

// Close chấm dứt coordinator và đóng kênh sự kiện.
//
// Ngữ nghĩa lưu trữ Usage: trước hủy autoSaveLoop (nó tự flush trạng thái dirty lần cuối),
// rồi bổ sung một lần SaveNow đồng bộ kết thúc. Khoảng trống đã biết: sau AbortSilent nếu vẫn có LLM
// đang gọi về, OnMessage → Record được kích hoạt sẽ cập nhật bộ nhớ nhưng**sẽ không được lưu trữ**. Phần
// "vài trăm token cuối" bị mất này sẽ được session jsonl replay tự động bổ hồi khi khởi động lần sau.
func (h *Host) Close() {
	h.observer.setAborting(true)
	h.coordinator.AbortSilent()
	if h.routerDetach != nil {
		h.routerDetach()
		h.routerDetach = nil
	}
	if h.budgetDetach != nil {
		h.budgetDetach()
		h.budgetDetach = nil
	}
	if h.usageCancel != nil {
		h.usageCancel()
		h.usageCancel = nil
	}
	if err := h.usage.SaveNow(); err != nil {
		slog.Warn("usage thất bại ghi đĩa trước thoát", "module", "usage", "err", err)
	}
	h.closeOnce.Do(func() {
		close(h.done)
		close(h.events)
		close(h.streamCh)
	})
}

// waitDone chờ coordinator dừng và phát sự kiện trạng thái cuối.
//
// Không tự tiếp tục. Run kết thúc = Host vào trạng thái cuối:
//   - Phase=Complete  → đánh dấu completed, phát sự kiện "sáng tác hoàn thành"
//   - Khác            → đánh dấu idle, phát sự kiện "Coordinator dừng"
//
// Người dùng muốn tiếp tục sáng tác chỉ có hai đường: Continue thủ công (chèn khi dừng) hoặc khởi động lại tiến trình đi Resume.
// Xem docs/architecture.md §13.3, §8.3.
func (h *Host) waitDone() {
	h.coordinator.WaitForIdle()
	h.observer.finalize()

	h.mu.Lock()
	progress, _ := h.store.Progress.Load()
	if progress != nil && progress.Phase == domain.PhaseComplete {
		h.lifecycle = lifecycleCompleted
		summary := fmt.Sprintf("sáng tác hoàn thành: %d chuong %d chữ", len(progress.CompletedChapters), progress.TotalWordCount)
		h.mu.Unlock()
		slog.Info(summary, "module", "host")
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: "success"})
		h.notifier.Send(notify.Notification{
			Kind: "run_end", Level: "info", Title: "ainovel: sáng tác hoàn thành",
			Body: h.runEndBody(progress.NovelName, summary),
		})
	} else {
		wasRunning := h.lifecycle == lifecycleRunning
		if wasRunning {
			h.lifecycle = lifecycleIdle
		}
		completed := 0
		name := ""
		if progress != nil {
			completed = len(progress.CompletedChapters)
			name = progress.NovelName
		}
		h.mu.Unlock()
		if wasRunning {
			summary := fmt.Sprintf("Coordinator dừng (đã hoàn thành %d chuong)", completed)
			slog.Warn(summary, "module", "host")
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: "warn"})
			h.notifier.Send(notify.Notification{
				Kind: "run_end", Level: "warn", Title: "ainovel: sáng tác dừng",
				Body: h.runEndBody(name, summary),
			})
		}
	}

	select {
	case h.done <- struct{}{}:
	default:
	}
}

// runEndBody đóng gói nội dung thông báo run_end: tên truyện + tóm tắt tiến độ + chi phí tích lũy.
func (h *Host) runEndBody(novelName, summary string) string {
	if name := strings.TrimSpace(novelName); name != "" {
		summary = "«" + name + "»" + summary
	}
	cost, _, _, _, _ := h.usage.Totals()
	if cost > 0 {
		summary += fmt.Sprintf(" · chi phí $%.2f", cost)
	}
	return summary
}

// ── Kênh ──

// StreamClearSentinel gửi đơn qua streamCh để ám chỉ "xóa sạch round streaming hiện tại".
// Không dùng kênh clearCh riêng — kênh kép vô trình tự khiến header ✻ thường rơi xuống cuối round trước.
const StreamClearSentinel = "\x00\x00CLEAR\x00\x00"

func (h *Host) Events() <-chan Event        { return h.events }
func (h *Host) Stream() <-chan string       { return h.streamCh }
func (h *Host) Done() <-chan struct{}       { return h.done }
func (h *Host) Dir() string                 { return h.store.Dir() }
func (h *Host) AskUser() *tools.AskUserTool { return h.askUser }

// ── Phát sự kiện ──

func (h *Host) emitEvent(ev Event) {
	defer func() { recover() }()
	// Đầu vào slog duy nhất cho mọi sự kiện. Sự kiện agentcore do observer dịch và sự kiện
	// SYSTEM do Host tự phát (Start/Abort/Resume…) đều ghi nhật ký tại đây, tránh ESC abort và
	// chấm dứt bên ngoài không thể phân biệt trên tui.log.
	if ev.Summary != "" || ev.Detail != "" {
		level := slog.LevelInfo
		switch ev.Level {
		case "warn":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		}
		// Nhật ký ghi Detail đầy đủ (dùng kiểm tra, không cắt); Detail rỗng mới lùi về Summary.
		msg := ev.Detail
		if msg == "" {
			msg = ev.Summary
		}
		attrs := []any{"module", "event", "category", ev.Category, "agent", ev.Agent}
		if ev.Kind != "" {
			attrs = append(attrs, "kind", ev.Kind)
		}
		slog.Log(context.Background(), level, msg, attrs...)
	}
	select {
	case h.events <- ev:
	default:
		select {
		case <-h.events:
		default:
		}
		select {
		case h.events <- ev:
		default:
		}
	}
}

func (h *Host) emitDelta(delta string) {
	defer func() { recover() }()
	select {
	case h.streamCh <- delta:
	default:
		select {
		case <-h.streamCh:
		default:
		}
		select {
		case h.streamCh <- delta:
		default:
		}
	}
}

func (h *Host) emitClear() {
	// Đi "sentinel" qua streamCh, đảm bảo với emitDelta trong cùng một kênh gửi tuần tự đến TUI.
	h.emitDelta(StreamClearSentinel)
}

// ── Snapshot (tổng hợp trạng thái TUI) ──

func (h *Host) Snapshot() UISnapshot {
	h.mu.Lock()
	state := h.lifecycle
	provider, model, _ := h.models.CurrentSelection("default")
	h.mu.Unlock()

	// Giải động cửa sổ ngữ cảnh của mô hình hiện tại, sau khi /model chuyển lần Snapshot tiếp theo tự phản ánh
	modelWindow, _ := h.cfg.ResolveContextWindow(model)
	cost, tokIn, tokOut, cacheRead, cacheWrite := h.usage.Totals()
	saved := h.usage.SavedUSD()
	overallCapable := h.usage.OverallCacheCapable()
	recentRead, recentInput, recentSamples := h.usage.OverallRecent()
	perAgent := h.usage.PerAgent()
	cacheStats := make([]AgentCacheStat, 0, len(perAgent))
	for _, a := range perAgent {
		cacheStats = append(cacheStats, AgentCacheStat{
			Role:            a.Role,
			Input:           a.Input,
			Output:          a.Output,
			CacheRead:       a.CacheRead,
			CacheWrite:      a.CacheWrite,
			Cost:            a.Cost,
			Saved:           a.Saved,
			CacheCapable:    a.CacheCapable,
			RecentCacheRead: a.RecentCacheRead,
			RecentInput:     a.RecentInput,
			RecentSamples:   a.RecentSamples,
		})
	}
	perModel := h.usage.PerModel()
	modelStats := make([]AgentCacheStat, 0, len(perModel))
	for _, a := range perModel {
		modelStats = append(modelStats, AgentCacheStat{
			Model:        a.Model,
			Input:        a.Input,
			Output:       a.Output,
			CacheRead:    a.CacheRead,
			CacheWrite:   a.CacheWrite,
			Cost:         a.Cost,
			Saved:        a.Saved,
			CacheCapable: a.CacheCapable,
		})
	}

	snap := UISnapshot{
		Provider:               provider,
		ModelName:              model,
		ModelContextWindow:     modelWindow,
		Style:                  h.cfg.Style,
		RuntimeState:           string(state),
		IsRunning:              state == lifecycleRunning,
		TotalInputTokens:       tokIn,
		TotalOutputTokens:      tokOut,
		TotalCacheReadTokens:   cacheRead,
		TotalCacheWriteTokens:  cacheWrite,
		TotalCostUSD:           cost,
		TotalSavedUSD:          saved,
		BudgetLimitUSD:         h.budget.Limit(),
		OverallCacheCapable:    overallCapable,
		OverallRecentCacheRead: recentRead,
		OverallRecentInput:     recentInput,
		OverallRecentSamples:   recentSamples,
		CachePerAgent:          cacheStats,
		CachePerModel:          modelStats,
		MissingAssistantUsage:  h.usage.MissingAssistantUsage(),
	}

	progress, _ := h.store.Progress.Load()
	if progress != nil {
		snap.NovelName = strings.TrimSpace(progress.NovelName)
		snap.Phase = string(progress.Phase)
		snap.Flow = string(progress.Flow)
		snap.CurrentChapter = progress.CurrentChapter
		snap.TotalChapters = progress.TotalChapters
		snap.CompletedCount = len(progress.CompletedChapters)
		snap.TotalWordCount = progress.TotalWordCount
		snap.InProgressChapter = progress.InProgressChapter
		snap.PendingRewrites = progress.PendingRewrites
		snap.RewriteReason = progress.RewriteReason
		snap.Layered = progress.Layered
		if progress.CurrentVolume > 0 {
			snap.CurrentVolumeArc = fmt.Sprintf("Tap%d·Chuoi%d", progress.CurrentVolume, progress.CurrentArc)
		}
	}
	if snap.NovelName == "" {
		if premise, _ := h.store.Outline.LoadPremise(); premise != "" {
			snap.NovelName = domain.ExtractNovelNameFromPremise(premise)
		}
	}
	if meta, _ := h.store.RunMeta.Load(); meta != nil {
		snap.PendingSteer = meta.PendingSteer
	}

	snap.Agents = h.observer.agentSnapshots()
	h.fillContextStatus(&snap)
	snap.StatusLabel = deriveStatusLabel(snap)

	// Nhãn phục hồi
	if _, label, err := buildResumePrompt(h.store); err == nil && label != "" {
		snap.RecoveryLabel = label
	}

	h.fillDetails(&snap, progress)

	return snap
}

// fillContextStatus điền thông tin sức khỏe ngữ cảnh Coordinator.
func (h *Host) fillContextStatus(snap *UISnapshot) {
	if h.coordinator == nil {
		return
	}
	if usage := h.coordinator.BaselineContextUsage(); usage != nil {
		snap.ContextTokens = usage.Tokens
		snap.ContextWindow = usage.ContextWindow
		snap.ContextPercent = usage.Percent
	}
	if ctx := h.coordinator.ContextSnapshot(); ctx != nil {
		snap.ContextScope = ctx.Scope
		snap.ContextStrategy = ctx.LastStrategy
		snap.ContextActiveMessages = ctx.ActiveMessages
		snap.ContextSummaryCount = ctx.SummaryMessages
		snap.ContextCompactedCount = ctx.LastCompactedCount
		snap.ContextKeptCount = ctx.LastKeptCount
		if snap.ContextTokens == 0 {
			if ctx.BaselineUsage != nil {
				snap.ContextTokens = ctx.BaselineUsage.Tokens
				snap.ContextWindow = ctx.BaselineUsage.ContextWindow
				snap.ContextPercent = ctx.BaselineUsage.Percent
			} else if ctx.Usage != nil {
				snap.ContextTokens = ctx.Usage.Tokens
				snap.ContextWindow = ctx.Usage.ContextWindow
				snap.ContextPercent = ctx.Usage.Percent
			}
		}
	}
}

// fillDetails điền khu vực chi tiết: bối cảnh, nhan vat, commit/review/tóm tắt gần đây.
func (h *Host) fillDetails(snap *UISnapshot, progress *domain.Progress) {
	if premise, _ := h.store.Outline.LoadPremise(); premise != "" {
		snap.Premise = truncate(premise, 80)
	}
	if outline, _ := h.store.Outline.LoadOutline(); len(outline) > 0 {
		for _, e := range outline {
			snap.Outline = append(snap.Outline, OutlineSnapshot{
				Chapter: e.Chapter, Title: e.Title, CoreEvent: e.CoreEvent,
			})
		}
	}
	if progress != nil && progress.Layered {
		if compass, _ := h.store.Outline.LoadCompass(); compass != nil {
			snap.CompassDirection = compass.EndingDirection
			snap.CompassScale = compass.EstimatedScale
		}
		if volumes, _ := h.store.Outline.LoadLayeredOutline(); len(volumes) > 0 {
			for _, v := range volumes {
				if v.Index > progress.CurrentVolume {
					snap.NextVolumeTitle = v.Title
					break
				}
			}
		}
	}
	if chars, _ := h.store.Characters.Load(); len(chars) > 0 {
		for _, c := range chars {
			label := c.Name
			if c.Role != "" {
				label += " (" + c.Role + ")"
			}
			snap.Characters = append(snap.Characters, label)
		}
	}
	if ledger, _ := h.store.Cast.Load(); len(ledger) > 0 {
		snap.SupportingCount = len(ledger)
		recent, _ := h.store.Cast.RecentActive(5)
		for _, e := range recent {
			label := e.Name
			if e.BriefRole != "" {
				label += " (" + e.BriefRole + ")"
			}
			snap.RecentSupporting = append(snap.RecentSupporting, label)
		}
	}
	if progress != nil && len(progress.CompletedChapters) > 0 {
		lastCh := progress.CompletedChapters[len(progress.CompletedChapters)-1]
		wc := progress.ChapterWordCounts[lastCh]
		snap.LastCommitSummary = fmt.Sprintf("Chuong%d %d chữ", lastCh, wc)
	}
	currentCh := 1
	if progress != nil && len(progress.CompletedChapters) > 0 {
		currentCh = progress.CompletedChapters[len(progress.CompletedChapters)-1]
	}
	if review, err := h.store.World.LoadLastReview(currentCh); err == nil && review != nil {
		snap.LastReviewSummary = fmt.Sprintf("verdict=%s %d vấn đề", review.Verdict, len(review.Issues))
		if len(review.AffectedChapters) > 0 {
			snap.LastReviewSummary += fmt.Sprintf(" ảnh hưởng %v", review.AffectedChapters)
		}
	}
	if cp := h.store.Checkpoints.LatestGlobal(); cp != nil {
		snap.LastCheckpointName = fmt.Sprintf("%s.%s", cp.Scope, cp.Step)
	}
	if progress != nil {
		for i := len(progress.CompletedChapters) - 1; i >= 0 && len(snap.RecentSummaries) < 2; i-- {
			ch := progress.CompletedChapters[i]
			if summary, err := h.store.Summaries.LoadSummary(ch); err == nil && summary != nil {
				snap.RecentSummaries = append(snap.RecentSummaries,
					fmt.Sprintf("Chuong%d: %s", ch, truncate(summary.Summary, 50)))
			}
		}
	}
}

func deriveStatusLabel(s UISnapshot) string {
	switch {
	case s.Phase == string(domain.PhaseComplete):
		return "COMPLETE"
	case s.Flow == string(domain.FlowReviewing):
		return "REVIEW"
	case s.Flow == string(domain.FlowRewriting) || s.Flow == string(domain.FlowPolishing):
		return "REWRITE"
	case s.RuntimeState == "running":
		return "RUNNING"
	default:
		return "READY"
	}
}

// ── Quản lý mô hình ──

func (h *Host) ConfiguredProviders() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	providers := make([]string, 0, len(h.cfg.Providers))
	for name := range h.cfg.Providers {
		providers = append(providers, name)
	}
	sort.Strings(providers)
	return providers
}

func (h *Host) ConfiguredModels(provider string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.CandidateModels(provider)
}

func (h *Host) CurrentModelSelection(role string) (string, string, bool) {
	return h.models.CurrentSelection(role)
}

func (h *Host) SwitchModel(role, provider, model string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if provider == "" || model == "" {
		return fmt.Errorf("provider and model are required")
	}
	if err := h.models.Swap(role, provider, model); err != nil {
		return err
	}
	if role == "" || role == "default" {
		h.cfg.Provider = provider
		h.cfg.ModelName = model
	} else {
		if h.cfg.Roles == nil {
			h.cfg.Roles = make(map[string]bootstrap.RoleConfig)
		}
		rc := h.cfg.Roles[role]
		rc.Provider = provider
		rc.Model = model
		h.cfg.Roles[role] = rc
	}
	if path := bootstrap.DefaultConfigPath(); path != "" {
		if err := bootstrap.SaveConfig(path, h.cfg); err != nil {
			slog.Warn("lưu cấu hình thất bại", "module", "host", "err", err)
		}
	}
	// Khi chuyển sang mô hình chưa đăng ký, in một cảnh báo warn, nhắc người dùng đã dùng 128k dự phòng — truyện dài dễ bị nén sớm.
	logRole := role
	if logRole == "" {
		logRole = "default"
	}
	window, source := h.cfg.ResolveContextWindow(model)
	bootstrap.LogContextWindowChoice(logRole, model, window, source)

	// Khi chuyển sang default/coordinator, liên động cửa sổ và reserve của coordinator engine.
	// writer/architect/editor đi qua ContextManagerFactory tự tái tạo theo mô hình mới, không cần liên động.
	// Không liên động sẽ dẫn đến: khi chuyển 1M→128k coordinator engine vẫn tính threshold theo 1M,
	// message tích lũy vượt 128k thì API báo lỗi; khi chuyển 128k→1M thì ngưỡng bị ghim ở 96k, lãng phí ngữ cảnh dài.
	//
	// Quan trọng: phải dùng models.CurrentSelection("coordinator") lấy mô hình "coordinator thực tế sử dụng"
	// tính cửa sổ — thay vì trực tiếp dùng model mục tiêu chuyển. Khi người dùng cấu hình roles.coordinator mô hình riêng,
	// chuyển default không ảnh hưởng mô hình thực tế của coordinator; dùng cửa sổ mục tiêu chuyển SetContextWindow sẽ sai
	// điều chỉnh ngưỡng coordinator đến giá trị không liên quan (ví dụ: default chuyển mô hình 1M sẽ kéo ngưỡng
	// coordinator engine 200k lên 891k, viết vượt 200k trực tiếp nổ API).
	if h.coordinatorCtxMgr != nil && (role == "" || role == "default" || role == "coordinator") {
		_, coordinatorModel, _ := h.models.CurrentSelection("coordinator")
		coordinatorWindow, coordSource := h.cfg.ResolveContextWindow(coordinatorModel)
		h.coordinator.SetContextWindow(coordinatorWindow)
		h.coordinatorCtxMgr.SetContextWindow(coordinatorWindow)
		h.coordinatorCtxMgr.SetReserveTokens(bootstrap.CompactReserveTokens(coordinatorWindow))
		// Khi mô hình thực tế của coordinator khác với mục tiêu chuyển (người dùng chuyển default nhưng coordinator có role riêng),
		// LogContextWindowChoice ở trên in cửa sổ của default, không nhất quán với giá trị thực tế hiệu lực; bổ sung một dòng.
		if coordinatorModel != model {
			bootstrap.LogContextWindowChoice("coordinator", coordinatorModel, coordinatorWindow, coordSource)
		}
	}

	h.emitEvent(Event{
		Time:     time.Now(),
		Category: "SYSTEM",
		Summary:  fmt.Sprintf("mô hình đã chuyển: %s → %s/%s", role, provider, model),
		Level:    "info",
	})
	return nil
}

// concreteThinkingRoles là các role cụ thể có thể áp dụng cường độ suy nghĩ (phù hợp với định tuyến agents.ApplyThinking).
// Khi gọi default, theo từng role ResolveThinking áp dụng lại từng cái.
var concreteThinkingRoles = []string{"coordinator", "architect", "writer", "editor"}

// CurrentThinking trả về chuỗi gốc cường độ suy nghĩ đang hiệu lực của role (dùng cho bảng /model đồng bộ giá trị hiện tại).
func (h *Host) CurrentThinking(role string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.ResolveThinking(strings.ToLower(strings.TrimSpace(role)))
}

// SetRoleThinking đặt cường độ suy nghĩ cho role (hoặc default): kiểm tra→lưu trữ→liên động live agent→sự kiện.
// Cấu trúc phản chiếu SwitchModel; trực giao với lựa chọn mô hình, có thể điều chỉnh riêng. level rỗng = không ghi đè (kế thừa).
func (h *Host) SetRoleThinking(role, level string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	parsed, err := agents.ParseThinkingLevel(level)
	if err != nil {
		return err
	}
	role = strings.ToLower(strings.TrimSpace(role))

	// Lưu trữ: role cụ thể ghi Roles[role].Thinking, default/"" ghi Thinking cấp gốc.
	if role == "" || role == "default" {
		h.cfg.Thinking = string(parsed)
	} else {
		if h.cfg.Roles == nil {
			h.cfg.Roles = make(map[string]bootstrap.RoleConfig)
		}
		rc := h.cfg.Roles[role]
		rc.Thinking = string(parsed)
		h.cfg.Roles[role] = rc
	}
	if path := bootstrap.DefaultConfigPath(); path != "" {
		if err := bootstrap.SaveConfig(path, h.cfg); err != nil {
			slog.Warn("lưu cấu hình thất bại", "module", "host", "err", err)
		}
	}

	// Liên động live: role cụ thể áp dụng trực tiếp; default thì duyệt các role cụ thể theo ResolveThinking áp dụng lại
	// (đã bị ghi đè cấp role thì giữ nguyên, chưa ghi đè thì nhận mặc định mới).
	if h.thinkingApplier != nil {
		if role == "" || role == "default" {
			for _, r := range concreteThinkingRoles {
				lv, _ := agents.ParseThinkingLevel(h.cfg.ResolveThinking(r))
				h.thinkingApplier(r, lv)
			}
		} else {
			h.thinkingApplier(role, parsed)
		}
	}

	logRole := role
	if logRole == "" {
		logRole = "default"
	}
	shown := string(parsed)
	if shown == "" {
		shown = "mặc định(kế thừa)"
	}
	h.emitEvent(Event{
		Time:     time.Now(),
		Category: "SYSTEM",
		Summary:  fmt.Sprintf("cường độ suy nghĩ đã chuyển: %s → %s", logRole, shown),
		Level:    "info",
	})
	return nil
}

// ── Phát lại sự kiện ──

func (h *Host) ReplayQueue(afterSeq int64) ([]domain.RuntimeQueueItem, error) {
	if h.store == nil || h.store.Runtime == nil {
		return nil, nil
	}
	return h.store.Runtime.LoadQueueAfter(afterSeq)
}

// ── Đồng sáng tạo ──

// CoCreateStream đồng sáng tạo khởi động nguội: làm rõ nhu cầu từ đầu, tạo lệnh sáng tác cho cả cuốn sách.
func (h *Host) CoCreateStream(ctx context.Context, history []CoCreateMessage, onProgress func(kind, text string)) (CoCreateReply, error) {
	return coCreateStream(ctx, h.models, h.store.Sessions, coCreateSystemPrompt, history, onProgress)
}

// StageCoCreateStream đồng sáng tạo giai đoạn: trên cơ sở nội dung đã viết, quy hoạch hướng tiếp theo.
// Gợi ý hệ thống = prompt giai đoạn + tóm tắt trạng thái câu chuyện hiện tại, để trợ lý biết "đã viết gì".
func (h *Host) StageCoCreateStream(ctx context.Context, history []CoCreateMessage, onProgress func(kind, text string)) (CoCreateReply, error) {
	return coCreateStream(ctx, h.models, h.store.Sessions, stageSystemPrompt(h.store), history, onProgress)
}

// stagePlanPrefix đóng gói "tóm tắt hướng tiếp theo" do đồng sáng tạo tạo ra thành một can thiệp quy hoạch giai đoạn, giao Coordinator phán định.
// Chỉ dán đánh dấu sự thật [quy hoạch giai đoạn] + trình bày trung tính, không viết chết "cách triển khai" — định tuyến cụ thể (compass / architect /
// save_directive) giao cho tiêu chí「quy hoạch giai đoạn」của coordinator.md, tránh với prompt tạo nguồn chân lý thứ hai,
// cũng không chặn yêu cầu kiểu phong cách đi directive (giữ "phân loại phán định thuộc LLM"). Continue tiếp chồng tiền tố [can thiệp người dùng].
const stagePlanPrefix = "[quy hoạch giai đoạn] Tôi tạm dừng sáng tác, cùng trợ lý đồng sáng tạo sắp xếp hướng tiếp theo dưới đây, vui lòng theo phân loại can thiệp của bạn phán định cách triển khai, rồi tiếp tục sáng tác. Hướng tiếp theo như sau:

"

// PauseForCoCreate vào đồng sáng tạo giai đoạn: đặt đánh dấu chiếm đóng đồng sáng tạo, nếu đang chạy thì cũng tạm dừng coordinator.
// Trả false nghĩa là không thể vào (sách đã hoàn thành toàn bộ hoặc đang trong đồng sáng tạo), bên gọi bỏ qua được.
// Đánh dấu chiếm đóng chặn can thiệp đồng thời import/simulate/start/resume/continue trong cửa sổ đồng sáng tạo —
// Sau khi tạm dừng khi đang chạy lifecycle=paused, loại trừ ==running hiện có mất hiệu lực, dựa vào đánh dấu này bù thiếu;
// Đã dừng (idle/paused) cũng cho phép vào, sau khi quy hoạch xong qua Continue tiếp chạy.
func (h *Host) PauseForCoCreate() bool {
	h.mu.Lock()
	if h.cocreating || h.lifecycle == lifecycleCompleted {
		h.mu.Unlock()
		return false
	}
	h.cocreating = true
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	// Đang chạy tái sử dụng abortWithEvent dừng máy (running→paused + setAborting + Abort + sự kiện), cùng thứ tự với
	// tạm dừng thủ công, không chép lại; đã dừng (idle/paused) chỉ đặt đánh dấu, sau khi quy hoạch xong qua Continue tiếp chạy.
	if running {
		h.abortWithEvent("vào đồng sáng tạo giai đoạn, sáng tác đã tạm dừng", "info")
	} else {
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "vào đồng sáng tạo giai đoạn", Level: "info"})
	}
	return true
}

// ResumeFromCoCreate kết thúc đồng sáng tạo giai đoạn: đưa hướng tiếp sau do đồng sáng tạo tạo ra làm can thiệp chèn và phục hồi sáng tác.
// Xóa đánh dấu chiếm đóng rồi tái sử dụng đường chèn khi dừng máy của Continue (chịu ràng buộc trước ngân sách).
// Chú: draft rỗng thì trả về sớm, không xóa đánh dấu là cố ý (đồng sáng tạo chưa kết thúc); canStart() bên TUI
// dùng cùng tiêu chí "không rỗng" với đây, đảm bảo đường này không thể đến, cocreating sẽ không rò rỉ vì vậy.
func (h *Host) ResumeFromCoCreate(draft string) error {
	draft = strings.TrimSpace(draft)
	if draft == "" {
		return fmt.Errorf("draft is required")
	}
	h.mu.Lock()
	if !h.cocreating {
		h.mu.Unlock()
		return fmt.Errorf("not in co-create")
	}
	h.cocreating = false
	h.mu.Unlock()

	// Abort của PauseForCoCreate là bất đồng bộ: trước khi phục hồi chờ run cũ hội tụ, trở về tiền đề "dừng máy thật"
	// nhất quán với Continue sau tạm dừng thủ công, tránh điều hướng lệnh tiếp chạy steer vào run cũ đang thoát. Khi vào
	// đồng sáng tạo ở trạng thái không chạy (chưa Abort) thì coordinator vốn idle, WaitForIdle trả về ngay.
	h.coordinator.WaitForIdle()

	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "đồng sáng tạo giai đoạn hoàn thành, đã chèn hướng tiếp sau và phục hồi sáng tác", Level: "info"})
	return h.Continue(stagePlanPrefix + draft)
}

// CancelCoCreate từ bỏ đồng sáng tạo giai đoạn: xóa đánh dấu chiếm đóng, giữ trạng thái tạm dừng (người dùng có thể tiếp tục trong ô nhập hoặc khởi động lại Resume).
func (h *Host) CancelCoCreate() {
	h.mu.Lock()
	if !h.cocreating {
		h.mu.Unlock()
		return
	}
	h.cocreating = false
	h.mu.Unlock()
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "đã thoát đồng sáng tạo giai đoạn, sáng tác giữ tạm dừng (có thể tiếp tục trong ô nhập)", Level: "info"})
}

// ── Công cụ ──

func (h *Host) refreshWriterRestore() {
	if h.writerRestore != nil {
		h.writerRestore.Refresh(h.store)
	}
}

func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

// ImportFrom khởi động một lần nhập tiểu thuyết bên ngoài suy ngược: cắt phân → suy ngược foundation → phân tích từng chuong ghi xuống đĩa.
// Loại trừ với Coordinator; sau khi nhập xong bên gọi có thể Resume() tiếp viết ngay.
// Kênh sự kiện trả về do imp.Run đóng, bên gọi chịu trách tiêu thụ (đầy thì vứt bỏ tránh chặn goroutine phân tích).
func (h *Host) ImportFrom(ctx context.Context, opts imp.Options) (<-chan imp.Event, error) {
	if err := h.guardExclusive("nhập"); err != nil {
		return nil, err
	}

	rulesOpts := rules.DefaultOptions(h.bundle.RulesFS)
	deps := imp.Deps{
		Store:      h.store,
		CommitTool: tools.NewCommitChapterTool(h.store).WithRules(rulesOpts),
		LLM:        h.models.ForRole("architect"),
		Prompts: imp.Prompts{
			Foundation: h.bundle.Prompts.ImportFoundation,
			Analyzer:   h.bundle.Prompts.ImportAnalyzer,
		},
	}
	return imp.Run(ctx, deps, opts)
}

// Simulate đọc thư mục simulate và tạo hoặc cập nhật gia tăng chân dung mô phỏng.
func (h *Host) Simulate(ctx context.Context) (<-chan sim.Event, error) {
	if err := h.guardExclusive("tạo chân dung mô phỏng"); err != nil {
		return nil, err
	}

	wd, err := os.Getwd()
	if err != nil {
		return nil, fmt.Errorf("get working dir: %w", err)
	}
	deps := sim.Deps{
		Store: h.store,
		LLM:   h.models.ForRole("architect"),
		Prompts: sim.Prompts{
			Source: h.bundle.Prompts.SimulationSource,
			Merge:  h.bundle.Prompts.SimulationMerge,
		},
	}
	return sim.Run(ctx, deps, sim.Options{SourceDir: filepath.Join(wd, "simulate")})
}

// ImportSimulationProfile nhập chân dung mô phỏng đã tạo trước đó.
func (h *Host) ImportSimulationProfile(ctx context.Context, path string) (<-chan sim.Event, error) {
	if err := h.guardExclusive("nhập chân dung mô phỏng"); err != nil {
		return nil, err
	}
	return sim.RunImport(ctx, h.store, path)
}

// guardExclusive kiểm tra chiếm đóng độc quyền: từ chối đầu vào sẽ sửa trạng thái khi coordinator đang chạy hoặc trong cửa sổ đồng sáng tạo giai đoạn
// (import/simulate). Bù khoảng trống đồng thời chỉ kiểm tra ==running trong thời gian paused.
func (h *Host) guardExclusive(action string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.lifecycle == lifecycleRunning:
		return fmt.Errorf("coordinator đang chạy, vui lòng tạm dừng trước rồi %s", action)
	case h.cocreating:
		return fmt.Errorf("đồng sáng tạo giai đoạn đang diễn ra, vui lòng kết thúc đồng sáng tạo trước rồi %s", action)
	}
	return nil
}

// Export xuất chuong đã hoàn thành thành tệp bên ngoài (hiện chỉ hỗ trợ TXT).
//
// Khác với ImportFrom: xuất là thao tác chỉ đọc (không động Progress / Checkpoint),
// nên** không yêu cầu Coordinator rảnh** — giữa lúc viết cũng có thể bất cứ lúc nào xuất "thành phẩm giai đoạn hiện tại".
// Chỉ đọc Progress.CompletedChapters + bản thảo cuối chuong + dai cuong + ảnh chụp nhất quán premise.
func (h *Host) Export(ctx context.Context, opts exp.Options) (*exp.Result, error) {
	return exp.Run(ctx, exp.Deps{Store: h.store}, opts)
}
