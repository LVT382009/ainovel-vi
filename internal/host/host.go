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
	"github.com/voocel/ainovel-cli/assets"
	"github.com/voocel/ainovel-cli/internal/agents"
	"github.com/voocel/ainovel-cli/internal/agents/ctxpack"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/host/exp"
	"github.com/voocel/ainovel-cli/internal/host/flow"
	"github.com/voocel/ainovel-cli/internal/host/imp"
	"github.com/voocel/ainovel-cli/internal/host/sim"
	modelreg "github.com/voocel/ainovel-cli/internal/models"
	"github.com/voocel/ainovel-cli/internal/notify"
	"github.com/voocel/ainovel-cli/internal/rules"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/tools"
)

// Host là vỏ mỏng thời gian chạy.
// Trách nhiệm:khởi động/khôi phục/can thiệp tiêm/sự kiện chiếu/model quản lý.
// không làm bất kỳ quyết định điều phối nào, không làm tiếp chạy khi rảnh.
type Host struct {
	cfg               bootstrap.Config
	bundle            assets.Bundle
	store             *storepkg.Store
	models            *bootstrap.ModelSet
	coordinator       *agentcore.Agent
	coordinatorCtxMgr *corecontext.ContextEngine // chuyển default/coordinator model thì liên động SetContextWindow + SetReserveTokens
	thinkingApplier   agents.ApplyThinking       // /model điều chỉnh cường độ tư duy thì liên động live agent（coordinator + proxy con）
	askUser           *tools.AskUserTool
	writerRestore     *ctxpack.WriterRestorePack
	observer          *observer
	router            *flow.Dispatcher
	usage             *UsageTracker
	usageCancel       context.CancelFunc // dừng autoSaveLoop và kích hoạt cuối cùng một lần flush
	budget            *BudgetSentinel    // chính sách ngân sách; nil khi chưa bật(Gọi phương thức nil an toàn)
	budgetDetach      func()
	notifier          *notify.Notifier // cảnh báo không người trực; nil khi chưa bật（Send nil an toàn）

	events   chan Event
	streamCh chan string
	done     chan struct{}

	mu         sync.Mutex
	lifecycle  lifecycle
	cocreating bool // đồng sáng tạo giai đoạn chiếm dụng:paused chặn trong cửa sổ import/simulate/continue đồng thời can thiệp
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

	// khởi động goroutine từ OpenRouter làm mới metadata model（cửa sổ/giá），bộ đệm đĩa 24h.
	modelreg.StartPricingRefresh(modelreg.DefaultRegistry(), bootstrap.DefaultConfigDir())

	store := storepkg.NewStore(cfg.OutputDir)
	if err := store.Init(); err != nil {
		return nil, fmt.Errorf("init store: %w", err)
	}

	models, err := bootstrap.NewModelSet(cfg)
	if err != nil {
		return nil, fmt.Errorf("create models: %w", err)
	}
	slog.Info("model đã sẵn sàng", "module", "boot", "summary", models.Summary())

	usage := NewUsageTracker(models, store)
	// ưu tiên đọc meta/usage.json; các trường hợp sau sẽ đi qua sessions/*.jsonl điền lồi một lần:
	//   - tệp không tồn tại（lần đầu nâng cấp lên phiên bản có lưu trữ vĩnh viễn）
	//   - phiên bản schema không khớp（chưa nâng cấp sau nên bỏ định dạng cũ）
	//   - tệp tồn tại nhưng hỏng / IO lỗi（không để dữ liệu hỏng làm tổng tích lũy vĩnh viễn về 0）
	// điền lồi xong ngay SaveNow，cố định kết quả，lần khởi động sau đọc trực tiếp Load từ trong.
	loaded, loadErr := usage.LoadFromStore()
	if loadErr != nil {
		slog.Warn("usage tải thất bại，sẽ thử từ sessions điền lồi", "module", "usage", "err", loadErr)
	}
	if !loaded {
		if n, err := usage.ReplaySessions(cfg.OutputDir); err != nil {
			slog.Warn("usage replay thất bại", "module", "usage", "err", err)
		} else if n > 0 {
			slog.Info("usage từ session điền lồi hoàn thành", "module", "usage", "messages", n)
			if err := usage.SaveNow(); err != nil {
				slog.Warn("usage điền lồi sau lưu thất bại", "module", "usage", "err", err)
			}
		}
	}
	usageCtx, usageCancel := context.WithCancel(context.Background())
	usage.StartAutoSave(usageCtx)

	var router *flow.Dispatcher
	var budget *BudgetSentinel
	coordinator, askUser, restore, coordinatorCtxMgr, applyThinking := agents.BuildCoordinator(cfg, store, models, bundle, usage.Record, func(string) {
		if budget != nil && budget.HandleBoundary() {
			return
		}
		if router != nil {
			router.Dispatch()
		}
	})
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
	// sentinel ngân sách đăng ký proxy con ranh giới sự kiện thực thi dừng;Dispatcher do chuỗi công cụ thực thi đồng bộ kích hoạt,
	// không thông qua sự kiện đăng ký chiếm lượt gọi model tiếp theo.
	if sentinel := NewBudgetSentinel(cfg.Budget,
		func() float64 { c, _, _, _, _ := usage.Totals(); return c },
		func(reason string) { h.abortWithEvent(reason, "error") },
		func(level, summary string) {
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: level})
			h.notifier.Send(notify.Notification{Kind: "budget", Level: level, Title: "ainovel: ngân sách", Body: summary})
		},
	); sentinel != nil {
		h.budget = sentinel
		budget = sentinel
		usage.SetOnCost(sentinel.OnCost)
		h.budgetDetach = coordinator.Subscribe(sentinel.HandleEvent)
		// cảnh báo vùng mù tính phí: model không trả về usage thì chi phí luôn 0, ngân sách không bao giờ kích hoạt——cầu chì chưa cắm phải gọi người.
		usage.SetOnMissingUsage(func() {
			const blind = "vùng mù ngân sách: model chưa trả về usage dữ liệu，thống kê chi phí là 0，giới hạn ngân sách không sẽ kích hoạt（model tùy chỉnh vui lòng xác nhận giá bảng đăng ký hoặc thượng nguồn include_usage）"
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: blind, Level: "warn"})
			h.notifier.Send(notify.Notification{Kind: "budget", Level: "warn", Title: "ainovel: vùng mù ngân sách", Body: blind})
		})
	}
	h.router = flow.NewDispatcher(coordinator, store)
	router = h.router
	// cảnh báo lệnh lặp lại: thuần telemetry, khi treo "model có thể đang quay tại chỗ" đáng báo người xem.
	// sự kiện phát với notify thành cặp——notify chỉ là bản sao sự kiện ngoài màn hình của sự kiện trong màn hình（kiến trúc §2.3）.
	h.router.SetOnRepeat(func(agent, task string, n int) {
		body := fmt.Sprintf("cùng lệnh đã lần thứ %d phát（%s）:%s", n, agent, task)
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "lệnh lặp lại: " + body, Level: "warn"})
		h.notifier.Send(notify.Notification{Kind: "repeat", Level: "warn", Title: "ainovel: lệnh lặp lại", Body: body})
	})

	if err := store.RunMeta.Init(cfg.Style, cfg.Provider, cfg.ModelName); err != nil {
		slog.Error("khởi tạo metadata thời gian chạy thất bại", "module", "boot", "err", err)
	}

	return h, nil
}

// -- vòng đời --

// Start chế độ mới: khởi tạo tiến độ và khởi động vòng lặp dài coordinator.
func (h *Host) Start(prompt string) error {
	return h.StartPrepared(BuildStartPrompt(prompt))
}

// StartPrepared sử dụng đã điều phối hoàn thành khởi động prompt bắt đầu sáng tạo.
func (h *Host) StartPrepared(promptText string) error {
	h.mu.Lock()
	if h.lifecycle == lifecycleRunning {
		h.mu.Unlock()
		return fmt.Errorf("already running")
	}
	if h.cocreating {
		h.mu.Unlock()
		return fmt.Errorf("đồng sáng tạo giai đoạn đang thực hiện, vui lòng kết thúc đồng sáng tạo trước")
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

	slog.Info("bắt đầu sáng tạo", "module", "host", "prompt_len", len(promptText))
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "bắt đầu sáng tạo", Level: "info"})
	h.observer.setAborting(false)
	// trước tiên đặt lại theo dõi lặp lại và bật định tuyến，sau khởi động Prompt，tránh sự kiện vòng đầu đến trước Enable
	h.router.ResetRepeat()
	h.router.Enable()
	if err := h.coordinator.Prompt(context.Background(), promptText); err != nil {
		return fmt.Errorf("prompt: %w", err)
	}
	// chủ động phân phát lần đầu chỉ thị: nếu đã vào giai đoạn viết（Phase=Writing），Host lập tức xuống lệnh;
	// giai đoạn quy hoạch Route trả về nil，không có tác dụng phụ.
	h.router.Dispatch()

	h.mu.Lock()
	h.lifecycle = lifecycleRunning
	h.mu.Unlock()
	go h.waitDone()
	return nil
}

// Resume chế độ khôi phục: từ checkpoint + progress tạo resume prompt và khởi động.
func (h *Host) Resume() (string, error) {
	h.mu.Lock()
	if h.lifecycle == lifecycleRunning {
		h.mu.Unlock()
		return "", fmt.Errorf("already running")
	}
	if h.cocreating {
		h.mu.Unlock()
		return "", fmt.Errorf("đồng sáng tạo giai đoạn đang thực hiện, vui lòng kết thúc đồng sáng tạo trước")
	}
	h.mu.Unlock()

	prompt, label, err := buildResumePrompt(h.store)
	if err != nil {
		return "", err
	}
	if label == "" {
		return "", nil // chế độ mới，không có khôi phục
	}
	if err := h.budget.Refuse(); err != nil {
		return "", err
	}

	slog.Info("khôi phục sáng tạo", "module", "host", "label", label)
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "khôi phục sáng tạo: " + label, Level: "info"})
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
	// chủ động phân phát lần đầu chỉ thị，tránh Coordinator đối với prompt khôi phục chỉ trả về văn bản mà StopGuard lặp lại chặn.
	h.router.Dispatch()

	h.mu.Lock()
	h.lifecycle = lifecycleRunning
	h.mu.Unlock()
	go h.waitDone()
	return label, nil
}

// interventionMsg đóng gói văn bản người dùng thành tin nhắn can thiệp mà Coordinator có thể nhận diện.
// Steer với Continue cùng dùng một framing: hai đầu vào lệnh người dùng đều mang tiền tố `[can thiệp người dùng]` ,
// mới ổn định kích hoạt phân loại can thiệp coordinator.md. Nếu không thì Continue văn bản trần sẽ vòng qua quy tắc định tuyến,
// Coordinator mất neo phân loại mà sai phái proxy con（từng dẫn đến "đổi chương đã viết" được phái cho writer đâm thủng canh gác edit_chapter）.
func interventionMsg(text string) agentcore.Message {
	return agentcore.UserMsg("[can thiệp người dùng] " + text)
}

// Continue dùng prompt đã chỉ định để tiếp tục. Sau khi dừng người dùng gọi trong hộp nhập.
func (h *Host) Continue(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("text is required")
	}
	h.mu.Lock()
	if h.cocreating {
		h.mu.Unlock()
		return fmt.Errorf("đồng sáng tạo giai đoạn đang thực hiện, vui lòng kết thúc đồng sáng tạo trước")
	}
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	h.emitEvent(Event{Time: time.Now(), Category: "USER", Summary: "[tiếp tục] " + text, Level: "info"})

	if running {
		h.coordinator.FollowUp(interventionMsg(text))
		return nil
	}
	// sau khi dừng → tiêm vào và tự động khôi phục（chạy khôi phục cũng chịu ràng buộc tiên quyết của ngân sách）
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

// Steer nộp can thiệp người dùng.
func (h *Host) Steer(text string) {
	h.mu.Lock()
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	h.emitEvent(Event{Time: time.Now(), Category: "USER", Summary: "[can thiệp người dùng] " + text, Level: "info"})

	msg := interventionMsg(text)
	if running {
		if _, err := h.coordinator.Inject(msg); err != nil {
			slog.Error("steer tiêm thất bại", "module", "host", "err", err)
		}
		return
	}
	// dừng: lưu trữ vĩnh viễn chờ lần khởi động sau + phản hồi trạng thái hệ thống（"đã lưu" là gợi ý hệ thống ngoài sự kiện USER）
	_ = h.store.RunMeta.SetPendingSteer(text)
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "can thiệp đã lưu, lần khởi động sau sẽ có hiệu lực", Level: "info"})
}

// Abort tạm dừng hiện tại coordinator.
func (h *Host) Abort() bool {
	return h.abortWithEvent("người dùng thủ công tạm dừng hiện tại sáng tạo", "warn")
}

// abortWithEvent với lý do chỉ định sự kiện thực thi tạm dừng. Dừng ngân sách với tạm dừng thủ công dùng cùng cơ chế dừng,
// chỉ văn bản sự kiện không đồng（dừng ngân sách = người dùng đã ký trước lệnh Abort, ngữ nghĩa tương đương tạm dừng thủ công）.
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
	// đặt cờ phải trước coordinator.Abort: cancel truyền sẽ ngay lập tức gây phát stream init / subagent
	// sự kiện thất bại, observer dựa vào cờ này nhận diện là nhiễu dẫn xuất của abort và giảm bớt.
	h.observer.setAborting(true)
	h.coordinator.Abort()
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: level})
	return true
}

// Close dừng coordinator và đóng kênh sự kiện.
//
// Usage ngữ nghĩa lưu trữ vĩnh viễn: trước hủy autoSaveLoop（nó tự flush lần cuối trạng thái dirty）,
// sau bổ sung một lần đồng bộ SaveNow thu dọn. đã biết lỗ hổng: sau AbortSilent nếu vẫn có LLM đang bay
// gọi lại, kích hoạt OnMessage → Record sẽ cập nhật bộ nhớ nhưng **không sẽ được lưu trữ vĩnh viễn**. Phần này
// "vài trăm token cuối cùng" mất đi trong lần khởi động sau sẽ do session jsonl replay tự động bổ sung lại.
func (h *Host) Close() {
	h.observer.setAborting(true)
	h.coordinator.AbortSilent()
	if h.budgetDetach != nil {
		h.budgetDetach()
		h.budgetDetach = nil
	}
	if h.usageCancel != nil {
		h.usageCancel()
		h.usageCancel = nil
	}
	if err := h.usage.SaveNow(); err != nil {
		slog.Warn("usage thoát trước ghi xuống thất bại", "module", "usage", "err", err)
	}
	h.closeOnce.Do(func() {
		close(h.done)
		close(h.events)
		close(h.streamCh)
	})
}

// waitDone chờ coordinator dừng đồng thời phát sự kiện trạng thái kết thúc.
//
// không làm bất kỳ tiếp chạy.Run kết thúc = Host vào trạng thái kết thúc:
//   - Phase=Complete  → đánh dấu completed，phát "sáng tạo hoàn thành" sự kiện
//   - khác            → đánh dấu idle，phát"Coordinator dừng"sự kiện
//
// Người dùng muốn tiếp tục sáng tạo chỉ có hai đường dẫn: Continue thủ công（tiêm khi dừng）hoặc khởi động lại tiến trình đi Resume.
// Xem docs/architecture.md §13.3,§8.3.
func (h *Host) waitDone() {
	h.coordinator.WaitForIdle()
	h.observer.finalize()

	h.mu.Lock()
	progress, _ := h.store.Progress.Load()
	if progress != nil && progress.Phase == domain.PhaseComplete {
		h.lifecycle = lifecycleCompleted
		summary := fmt.Sprintf("sáng tạo hoàn thành: %d chương %d tự", len(progress.CompletedChapters), progress.TotalWordCount)
		h.mu.Unlock()
		slog.Info(summary, "module", "host")
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: "success"})
		h.notifier.Send(notify.Notification{
			Kind: "run_end", Level: "info", Title: "ainovel: sáng tạo hoàn thành",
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
			summary := fmt.Sprintf("Coordinator dừng (đã hoàn thành %d chương)", completed)
			slog.Warn(summary, "module", "host")
			h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: summary, Level: "warn"})
			h.notifier.Send(notify.Notification{
				Kind: "run_end", Level: "warn", Title: "ainovel: sáng tạo dừng",
				Body: h.runEndBody(name, summary),
			})
		}
	}

	select {
	case h.done <- struct{}{}:
	default:
	}
}

// runEndBody lắp ráp nội dung thông báo run_end: tên sách + tiến độ tóm tắt + chi phí tích lũy.
func (h *Host) runEndBody(novelName, summary string) string {
	if name := strings.TrimSpace(novelName); name != "" {
		summary = "" + name + "" + summary
	}
	cost, _, _, _, _ := h.usage.Totals()
	if cost > 0 {
		summary += fmt.Sprintf(" · chi phí $%.2f", cost)
	}
	return summary
}

// -- kênh --

// StreamClearSentinel qua streamCh gửi một bản để để ra hiệu"xoá trống vòng round hiện tại".
// không dùng kênh clear riêng——kênh kép không có thứ tự dẫn đến ✻ header thường rơi vào cuối vòng trước.
const StreamClearSentinel = "\x00\x00CLEAR\x00\x00"

func (h *Host) Events() <-chan Event        { return h.events }
func (h *Host) Stream() <-chan string       { return h.streamCh }
func (h *Host) Done() <-chan struct{}       { return h.done }
func (h *Host) Dir() string                 { return h.store.Dir() }
func (h *Host) AskUser() *tools.AskUserTool { return h.askUser }

// -- phát sự kiện --

func (h *Host) emitEvent(ev Event) {
	defer func() { recover() }()
	// mọi sự kiện lối vào slog duy nhất.observer dịch agentcore sự kiện và sự kiện SYSTEM tự phát của Host
	// SYSTEM sự kiện（Start/Abort/Resume...）đều ghi nhật ký ở đây，tránh ESC abort với bên ngoài
	// dừng trên tui.log không có cách phân biệt.
	if ev.Summary != "" || ev.Detail != "" {
		level := slog.LevelInfo
		switch ev.Level {
		case "warn":
			level = slog.LevelWarn
		case "error":
			level = slog.LevelError
		}
		// nhật ký ghi đầy đủ Detail（dùngdùng khắc phục，không cắt）;Detail rỗng mới quay lại Summary.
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
	// qua streamCh đi"sentinel"，bảo đảm với emitDelta trong cùng kênh có thứ tự gửi đến TUI.
	h.emitDelta(StreamClearSentinel)
}

// -- Snapshot (tổng hợp trạng thái TUI) --

func (h *Host) Snapshot() UISnapshot {
	h.mu.Lock()
	state := h.lifecycle
	provider, model, _ := h.models.CurrentSelection("default")
	h.mu.Unlock()

	// phân tích động cửa sổ ngữ cảnh model hiện tại，/model chuyển sau lần Snapshot tiếp theo tự động phản ánh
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
			snap.CurrentVolumeArc = fmt.Sprintf("tập%d·chuỗi%d", progress.CurrentVolume, progress.CurrentArc)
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

	// nhãn khôi phục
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

// fillDetails điền vùng chi tiết:thiết định,nhân vật,commit/review/tóm tắt gần nhất.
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
				label += "（" + c.Role + "）"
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
				label += "（" + e.BriefRole + "）"
			}
			snap.RecentSupporting = append(snap.RecentSupporting, label)
		}
	}
	if progress != nil && len(progress.CompletedChapters) > 0 {
		lastCh := progress.CompletedChapters[len(progress.CompletedChapters)-1]
		wc := progress.ChapterWordCounts[lastCh]
		snap.LastCommitSummary = fmt.Sprintf("chương%d %dtự", lastCh, wc)
	}
	currentCh := 1
	if progress != nil && len(progress.CompletedChapters) > 0 {
		currentCh = progress.CompletedChapters[len(progress.CompletedChapters)-1]
	}
	if review, err := h.store.World.LoadLastReview(currentCh); err == nil && review != nil {
		snap.LastReviewSummary = fmt.Sprintf("verdict=%s %d vấn đề", review.Verdict, len(review.Issues))
		if len(review.AffectedChapters) > 0 {
			snap.LastReviewSummary += fmt.Sprintf(" ảnh hưởng%v", review.AffectedChapters)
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
					fmt.Sprintf("chương%d: %s", ch, truncate(summary.Summary, 50)))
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

// -- quản lý model --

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
	h.normalizeThinkingLocked(role)
	if path := bootstrap.DefaultConfigPath(); path != "" {
		if err := bootstrap.SaveConfig(path, h.cfg); err != nil {
			slog.Warn("lưu cấu hình thất bại", "module", "host", "err", err)
		}
	}
	h.applyThinkingLocked(role)
	// khi chuyển đến model chưa đăng ký thì in một dòng warn，gợi ý người dùng đã dùng 128k phòng hờ——truyện dài dễ được nén trước.
	logRole := role
	if logRole == "" {
		logRole = "default"
	}
	window, source := h.cfg.ResolveContextWindow(model)
	bootstrap.LogContextWindowChoice(logRole, model, window, source)

	// khi chuyển đến default/coordinator，liên động coordinator engine cửa sổ với reserve.
	// writer/architect/editor đi ContextManagerFactory tự động xây lại theo model mới，không cần liên động.
	// không liên động sẽ dẫn đến:1M->128k chuyển coordinator engine vẫn tính threshold theo 1M,
	// tin nhắn tích lũy vượt 128k thì API báo lỗi;128k->1M thì ngưỡng được đóng đinh ở 96k，lãng phí ngữ cảnh dài.
	//
	// quan trọng: phải dùng models.CurrentSelection("coordinator") lấy model"coordinator thực tế sử dụng"
	// tính cửa sổ——mà không phải trực tiếp dùng model đích chuyển.khi người dùng đặt roles.coordinator model riêng,
	// chuyển default không ảnh hưởng coordinator model thực tế;dùng cửa sổ đích chuyển SetContextWindow sẽ sai
	// điều chỉnh ngưỡng coordinator đến giá trị không liên quan（ví dụ:khi default chuyển model 1M sẽ kéo
	// ngưỡng engine 200k lên 891k，viết vượt 200k lập tức nổ API）.
	if h.coordinatorCtxMgr != nil && (role == "" || role == "default" || role == "coordinator") {
		_, coordinatorModel, _ := h.models.CurrentSelection("coordinator")
		coordinatorWindow, coordSource := h.cfg.ResolveContextWindow(coordinatorModel)
		h.coordinator.SetContextWindow(coordinatorWindow)
		h.coordinatorCtxMgr.SetContextWindow(coordinatorWindow)
		h.coordinatorCtxMgr.SetReserveTokens(bootstrap.CompactReserveTokens(coordinatorWindow))
		// coordinator model thực tếvới đích chuyển không đồng（người dùng chuyển default nhưng coordinator có role riêng）khi，
		// trên LogContextWindowChoice in là cửa sổ default，với giá trị thực tế không nhất quán;bổ thêm một dòng.
		if coordinatorModel != model {
			bootstrap.LogContextWindowChoice("coordinator", coordinatorModel, coordinatorWindow, coordSource)
		}
	}

	h.emitEvent(Event{
		Time:     time.Now(),
		Category: "SYSTEM",
		Summary:  fmt.Sprintf("model đã chuyển:%s → %s/%s", role, provider, model),
		Level:    "info",
	})
	return nil
}

// concreteThinkingRoles là nhân vật cụ thể có thể áp dụng cường độ tư duy（với agents.ApplyThinking định tuyến nhất quán）.
// điều chỉnh default khi theo từng nhân vật ResolveThinking lần lượt áp dụng lại.
var concreteThinkingRoles = []string{"coordinator", "architect", "writer", "editor"}

// CurrentThinking trả về nhân vật hiện tại có hiệu lực cường độ tư duy chuỗi gốc（cung cấp cho /model bảng đồng bộ giá trị hiện tại）.
func (h *Host) CurrentThinking(role string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cfg.ResolveThinking(strings.ToLower(strings.TrimSpace(role)))
}

func (h *Host) AvailableThinking(role string) []agentcore.ThinkingLevel {
	h.mu.Lock()
	model := h.models.ForRole(strings.ToLower(strings.TrimSpace(role)))
	h.mu.Unlock()
	return agents.AvailableThinkingForModel(model)
}

func (h *Host) normalizeThinkingLocked(role string) agentcore.ThinkingLevel {
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || role == "default" {
		parsed, _ := agents.ParseThinkingLevel(h.cfg.Thinking)
		for _, r := range concreteThinkingRoles {
			resolved, ok := agents.ResolveThinkingForModel(h.models.ForRole(r), parsed)
			if !ok || resolved != parsed {
				h.cfg.Thinking = string(resolved)
				return resolved
			}
		}
		h.cfg.Thinking = string(parsed)
		return parsed
	}

	_, hasRoleThinking := h.cfg.Roles[role]
	hasRoleThinking = hasRoleThinking && h.cfg.Roles[role].Thinking != ""
	parsed, _ := agents.ParseThinkingLevel(h.cfg.ResolveThinking(role))
	resolved, _ := agents.ResolveThinkingForModel(h.models.ForRole(role), parsed)
	if !hasRoleThinking {
		if resolved != parsed {
			h.cfg.Thinking = string(resolved)
		}
		return resolved
	}
	if h.cfg.Roles == nil {
		h.cfg.Roles = make(map[string]bootstrap.RoleConfig)
	}
	rc := h.cfg.Roles[role]
	rc.Thinking = string(resolved)
	h.cfg.Roles[role] = rc
	return resolved
}

func (h *Host) applyThinkingLocked(role string) {
	if h.thinkingApplier == nil {
		return
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || role == "default" {
		for _, r := range concreteThinkingRoles {
			lv, _ := agents.ParseThinkingLevel(h.cfg.ResolveThinking(r))
			h.thinkingApplier(r, lv)
		}
		return
	}
	lv, _ := agents.ParseThinkingLevel(h.cfg.ResolveThinking(role))
	h.thinkingApplier(role, lv)
}

// SetRoleThinking thiết lập cường độ tư duy nhân vật（hoặc default）:kiểm tra→lưu trữ vĩnh viễn→liên động live agent→sự kiện.
// ảnh зеркало SwitchModel cấu trúc;với lựa chọn model trực giao, có thể điều chỉnh riêng lẻ.level rỗng = không ghi đè（kế thừa）.
func (h *Host) SetRoleThinking(role, level string) error {
	h.mu.Lock()
	defer h.mu.Unlock()

	parsed, err := agents.ParseThinkingLevel(level)
	if err != nil {
		return err
	}
	role = strings.ToLower(strings.TrimSpace(role))
	if role == "" || role == "default" {
		for _, r := range concreteThinkingRoles {
			if resolved, ok := agents.ResolveThinkingForModel(h.models.ForRole(r), parsed); !ok || resolved != parsed {
				parsed = resolved
				break
			}
		}
	} else {
		parsed, _ = agents.ResolveThinkingForModel(h.models.ForRole(role), parsed)
	}
	// lưu trữ vĩnh viễn:nhân vật cụ thể ghi Roles[role].Thinking，default/"" ghi tầng đầu Thinking.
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

	// liên động live:nhân vật cụ thể trực tiếp ứng dụng;default thì duyệt từng nhân vật cụ thể theo ResolveThinking áp dụng lại
	//（đã bị ghi đè cấp nhân vật giữ nguyên，chưa ghi đè ăn mặc định mới）.
	h.applyThinkingLocked(role)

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
		Summary:  fmt.Sprintf("cường độ tư duy đã chuyển:%s → %s", logRole, shown),
		Level:    "info",
	})
	return nil
}

// -- phát lại sự kiện --

func (h *Host) ReplayQueue(afterSeq int64) ([]domain.RuntimeQueueItem, error) {
	if h.store == nil || h.store.Runtime == nil {
		return nil, nil
	}
	return h.store.Runtime.LoadQueueAfter(afterSeq)
}

// -- đồng sáng tạo --

// CoCreateStream lạnh khởi động đồng sáng tạo:từ không làm rõ nhu cầu, sản xuất chỉ thị sáng tạo toàn bộ sách.
func (h *Host) CoCreateStream(ctx context.Context, history []CoCreateMessage, onProgress func(kind, text string)) (CoCreateReply, error) {
	return coCreateStream(ctx, h.models, h.store.Sessions, coCreateSystemPrompt, history, onProgress)
}

// StageCoCreateStream đồng sáng tạo giai đoạn:trên nội dung đã viết cơ bản quy hoạch hướng tiếp theo.
// gợi ý hệ thống = giai đoạn prompt + hiện tại cốt truyện trạng thái tóm tắt，để trợ lý biết "đã viết gì".
func (h *Host) StageCoCreateStream(ctx context.Context, history []CoCreateMessage, onProgress func(kind, text string)) (CoCreateReply, error) {
	return coCreateStream(ctx, h.models, h.store.Sessions, stageSystemPrompt(h.store), history, onProgress)
}

// stagePlanPrefix đóng gói sản phẩm đồng sáng tạo "hướng tiếp theo tóm tắt" thành một can thiệp quy hoạch giai đoạn, giao Coordinator phán định.
// chỉ dán [quy hoạch giai đoạn] đánh dấu sự thật + khai trung tính，không viết cứng "cách thực hiện"——định tuyến cụ thể（compass / architect /
// save_directive）giao cho coordinator.md tiêu chí，tránh với prompt tạo nguồn sự thật thứ hai,
// cũng không chặn phong cách yêu cầu đi directive（giữ "phân loại phán định thuộc LLM"）.Continue lại xếp chồng [can thiệp người dùng] nối thêm tiền tố.
const stagePlanPrefix = "[quy hoạch giai đoạn] Tôi tạm dừng sáng tạo, cùng trợ lý đồng sáng tạo đã sắp xếp hướng tiếp theo, vui lòng theo phân loại can thiệp của bạn phán định cách thực hiện, sau đó tiếp tục sáng tạo. Hướng tiếp theo như sau:\n\n"

// PauseForCoCreate vào đồng sáng tạo giai đoạn:đặt cờ chiếm dụng đồng sáng tạo, đang chạy thì đồng thời tạm dừng coordinator.
// trả về false biểu thị không thể vào（toàn sách đã hoàn thành hoặc đang trong đồng sáng tạo），bên gọi bỏ qua là được.
// cờ chiếm dụng trong cửa sổ đồng sáng tạo chặn import/simulate/start/resume/continue đồng thời can thiệp——
// đang chạy tạm dừng sau lifecycle=paused，hiện có ==running độc quyền mất hiệu lực, dựa cờ này bổ khuyết;
// đã dừng（idle/paused）cũng cho phép vào, quy hoạch xong qua Continue tiếp chạy.
func (h *Host) PauseForCoCreate() bool {
	h.mu.Lock()
	if h.cocreating || h.lifecycle == lifecycleCompleted {
		h.mu.Unlock()
		return false
	}
	h.cocreating = true
	running := h.lifecycle == lifecycleRunning
	h.mu.Unlock()

	// đang chạy dùng lại abortWithEvent dừng（running→paused + setAborting + Abort + sự kiện），với thủ công
	// tạm dừng cùng thứ tự, không sao chép lại;đã dừng（idle/paused）chỉ đặt cờ, quy hoạch xong qua Continue tiếp chạy.
	if running {
		h.abortWithEvent("vào đồng sáng tạo giai đoạn, sáng tạo đã tạm dừng", "info")
	} else {
		h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "vào đồng sáng tạo giai đoạn", Level: "info"})
	}
	return true
}

// ResumeFromCoCreate kết thúc đồng sáng tạo giai đoạn:đưa sản phẩm đồng sáng tạo hướng tiếp theo làm can thiệp tiêm vào và khôi phục sáng tạo.
// xoá cờ chiếm dụng sau dùng lại Continue đường dẫn tiêm khi dừng（chịu ràng buộc tiên quyết của ngân sách）.
// Ghi chú:draft rỗng khi trả về trước, không xoá cờ là cố ý（đồng sáng tạo chưa kết thúc）;TUI bên canStart() giữ
// với đây dùng cùng mộttiêu chí "không rỗng"，bảo đảm đường dẫn này không thể đến，cocreating không sẽ vì vậy rò rỉ.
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

	// PauseForCoCreate và Abort là bất đồng bộ:khôi phục trước chờ run cũ hội tụ, trở về với thủ công tạm dừng sau Continue
	// nhất quán "dừng thật" tiền đề, tránh đưa lệnh tiếp chạy steer vào run cũ đang thoát. Trạng thái không chạy vào đồng sáng tạo（chưa
	// Abort）khi coordinator vốn dĩ idle，WaitForIdle ngay lập tức trả về.
	h.coordinator.WaitForIdle()

	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "đồng sáng tạo giai đoạn hoàn thành, đã tiêm hướng tiếp theo và khôi phục sáng tạo", Level: "info"})
	return h.Continue(stagePlanPrefix + draft)
}

// CancelCoCreate bỏ đồng sáng tạo giai đoạn:xoá cờ chiếm dụng, giữ trạng thái tạm dừng（người dùng có thể tiếp tục trong hộp nhập hoặc khởi động lại Resume）.
func (h *Host) CancelCoCreate() {
	h.mu.Lock()
	if !h.cocreating {
		h.mu.Unlock()
		return
	}
	h.cocreating = false
	h.mu.Unlock()
	h.emitEvent(Event{Time: time.Now(), Category: "SYSTEM", Summary: "đã thoát đồng sáng tạo giai đoạn, sáng tạo giữ tạm dừng（có thể tiếp tục trong hộp nhập）", Level: "info"})
}

// ── công cụ ──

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

// ImportFrom khởi động một lần nhập đảo suy luận tiểu thuyết bên ngoài:chia nhỏ → suy luận foundation → phân tích từng chương ghi xuống.
// với Coordinator có độc quyền;nhập hoàn thành sau bên gọi có thể ngay Resume() tiếp viết.
// trả về kênh sự kiện do imp.Run đóng, bên gọi chịu tiêu thụ（đầy thì bỏ để phòng chặn phân tích coroutine）.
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

// Simulate đọc simulate thư mụcvà tạo hoặc tăng lượng cập nhậtchân dung mô phỏng viết.
func (h *Host) Simulate(ctx context.Context) (<-chan sim.Event, error) {
	if err := h.guardExclusive("tạo chân dung mô phỏng viết"); err != nil {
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

// ImportSimulationProfile nhập chân dung mô phỏng viết đã tạo trước.
func (h *Host) ImportSimulationProfile(ctx context.Context, path string) (<-chan sim.Event, error) {
	if err := h.guardExclusive("nhập chân dung mô phỏng viết"); err != nil {
		return nil, err
	}
	return sim.RunImport(ctx, h.store, path)
}

// guardExclusive kiểm tra chiếm dụng độc quyền:coordinator đang chạy hoặc trong cửa sổ đồng sáng tạo giai đoạn thì từ chối lối vào thay đổi trạng thái
// （import/simulate）.bổ khoảng paused chỉ kiểm tra ==running đồng thời phần thiếu.
func (h *Host) guardExclusive(action string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.lifecycle == lifecycleRunning:
		return fmt.Errorf("coordinator đang chạy, vui lòng tạm dừng trước rồi %s", action)
	case h.cocreating:
		return fmt.Errorf("đồng sáng tạo giai đoạn đang thực hiện, vui lòng kết thúc đồng sáng tạo trước rồi %s", action)
	}
	return nil
}

// Export xuất chương đã hoàn thành ra tệp bên ngoài（hiện tại chỉ hỗ trợ TXT）.
//
// với ImportFrom không đồng:xuất là thao tác chỉ đọc（không động Progress / Checkpoint），
// vì vậy **không yêu cầu Coordinator rảnh**——đang viết cũng có thể bất cứ lúc nào xuất "thành phẩm giai đoạn hiện tại".
// chỉ đọc đến Progress.CompletedChapters + bản thảo cuối chương + đại cương + premise nhất quán ảnh chụp nhanh.
func (h *Host) Export(ctx context.Context, opts exp.Options) (*exp.Result, error) {
	return exp.Run(ctx, exp.Deps{Store: h.store}, opts)
}
