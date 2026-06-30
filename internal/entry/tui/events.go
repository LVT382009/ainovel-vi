package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/voocel/ainovel-cli/internal/diag"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/entry/startup"
	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/store"
)

// 消息kiểu
type (
	eventMsg host.Event
	snapshotMsg host.UISnapshot
	doneMsg struct{ complete bool } // complete=true 全书hoàn thành，false 出错dừng
	abortResultMsg struct{ stopped bool }
	bootstrapMsg struct {
		replay []domain.RuntimeQueueItem
		resumed bool
		err error
	}
	reportLoadedMsg struct {
		reqID int
		report diag.Report
		exportPath string // giảm nhạy诊断tệp绝对đường dẫn;空 = xuấtthất bại
		finishedAt time.Time
	}
	askUserMsg askUserRequest
	startResultMsg struct{ err error }
	cocreateDeltaMsg struct {
		reqID int
		kind string // host.CoCreateProgressThinking | host.CoCreateProgressReply
		text string
	}
	// cocreateStreamItem 是 deltaCh nội bộ载荷，把流式 kind với累积văn bản一起送达 TUI.
	cocreateStreamItem struct {
		kind string
		text string
	}
	cocreateDoneMsg struct {
		reqID int
		reply host.CoCreateReply
		err error
	}
	steerResultMsg struct{}
	continueResultMsg struct{ err error }
	spinnerTickMsg time.Time
	toolSpinnerTickMsg time.Time // sự kiện流công cụ spinner độc lập tick(更快,độc lập于顶栏/星星)
	cursorTickMsg time.Time // 流式光标độc lập tick
	streamDeltaMsg string // 流式 token tăng
	streamClearMsg struct{} // xóa sạch流式缓冲(新消息bắt đầu)
	streamFlushTickMsg struct{} // 60fps 节流làm mới流式面板(hợp nhất token 级 delta)
	quitResetMsg struct{} // 双次 Ctrl+C hết giờđặt lại
)

// --- Cmd hàm ---

func listenEvents(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-rt.Events()
		if !ok {
			return nil
		}
		return eventMsg(ev)
	}
}

func listenDone(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		_, ok := <-rt.Done()
		if !ok {
			return nil
		}
		snap := rt.Snapshot()
		return doneMsg{complete: snap.Phase == "complete"}
	}
}

func tickSnapshot(rt *host.Host) tea.Cmd {
	return tea.Tick(3*time.Second, func(t time.Time) tea.Msg {
		return snapshotMsg(rt.Snapshot())
	})
}

func fetchSnapshot(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		return snapshotMsg(rt.Snapshot())
	}
}

func bootstrapRuntime(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		replay, err := rt.ReplayQueue(0)
		if err != nil {
			return bootstrapMsg{err: err}
		}
		label, err := rt.Resume()
		if err != nil {
			return bootstrapMsg{replay: replay, err: err}
		}
		if label == "" && len(replay) == 0 {
			return nil
		}
		return bootstrapMsg{replay: replay, resumed: label != ""}
	}
}

func startRuntime(rt *host.Host, plan startup.Plan) tea.Cmd {
	return func() tea.Msg {
		err := rt.StartPrepared(plan.StartPrompt)
		return startResultMsg{err: err}
	}
}

func runCoCreate(rt *host.Host, state *cocreateState) tea.Cmd {
	history := state.session.History()
	ctx, cancel := context.WithCancel(context.Background())
	state.cancel = cancel
	state.deltaCh = make(chan cocreateStreamItem, 64)
	state.doneCh = make(chan cocreateDoneMsg, 1)
	// phễu共创带nên事trạng tháitóm tắt,sản phẩm"tiếp theo方向 brief";冷khởi độngtừ零澄清nhu cầu.两者kýnhất quán.
	stream := rt.CoCreateStream
	if state.stage {
		stream = rt.StageCoCreateStream
	}
	start := func() tea.Msg {
		go func() {
			reply, err := stream(ctx, history, func(kind, text string) {
				select {
				case state.deltaCh <- cocreateStreamItem{kind: kind, text: text}:
				default:
				}
			})
			state.doneCh <- cocreateDoneMsg{reply: reply, err: err}
			close(state.deltaCh)
			close(state.doneCh)
		}()
		return nil
	}
	return tea.Batch(start, listenCoCreateDelta(state), listenCoCreateDone(state))
}

func listenCoCreateDelta(state *cocreateState) tea.Cmd {
	if state == nil || state.deltaCh == nil {
		return nil
	}
	// 抓取 channel cục bộtham chiếu:避免tiếp theo state.deltaCh được reassign 时
	// 旧 listen 闭包错读新 channel(虽然hiện tạiquy trìnhkhôngkích hoạt，留作duy trì陷阱khôngnên).
	reqID := state.reqID
	ch := state.deltaCh
	return func() tea.Msg {
		item, ok := <-ch
		if !ok {
			return nil
		}
		return cocreateDeltaMsg{reqID: reqID, kind: item.kind, text: item.text}
	}
}

func listenCoCreateDone(state *cocreateState) tea.Cmd {
	if state == nil || state.doneCh == nil {
		return nil
	}
	reqID := state.reqID
	ch := state.doneCh
	return func() tea.Msg {
		result, ok := <-ch
		if !ok {
			return nil
		}
		result.reqID = reqID
		return result
	}
}

func steerRuntime(rt *host.Host, text string) tea.Cmd {
	return func() tea.Msg {
		rt.Steer(text)
		return steerResultMsg{}
	}
}

func continueRuntime(rt *host.Host, text string) tea.Cmd {
	return func() tea.Msg {
		err := rt.Continue(text)
		return continueResultMsg{err: err}
	}
}

// resumeFromCoCreate 把phễu共创sản phẩmtiếp theo方向 brief 注入并khôi phụcsáng tác.
// 复用 continueResultMsg:thành công即接 listenDone 续跑，thất bại回显lỗi.
func resumeFromCoCreate(rt *host.Host, draft string) tea.Cmd {
	return func() tea.Msg {
		err := rt.ResumeFromCoCreate(draft)
		return continueResultMsg{err: err}
	}
}

// cancelCoCreate từ bỏphễu共创:清chiếmđánh dấu,保持tạm dừng.sự kiện经 events 通道回流，không có需trả về消息.
func cancelCoCreate(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		rt.CancelCoCreate()
		return nil
	}
}

func abortRuntime(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		return abortResultMsg{stopped: rt.Abort()}
	}
}

func loadReport(dir string, reqID int) tea.Cmd {
	return func() tea.Msg {
		s := store.NewStore(dir)
		// Diagnose = sáng tác诊断 + đang chạy时phát hiện，đang chạy时 Finding 也进屏上báo cáo.
		rep, rc := diag.Diagnose(s)
		// 复用 rep+rc 写出giảm nhạy诊断tệp(xuấtthất bạikhôngtác động屏上báo cáo).
		exportPath, _ := diag.WriteExport(s, rep, rc)
		return reportLoadedMsg{
			reqID: reqID,
			report: rep,
			exportPath: exportPath,
			finishedAt: time.Now(),
		}
	}
}

func tickSpinner() tea.Cmd {
	return tea.Tick(350*time.Millisecond, func(t time.Time) tea.Msg {
		return spinnerTickMsg(t)
	})
}

// tickToolSpinner 驱动sự kiện流"进行trong"行 spinner.độc lập于 tickSpinner，节奏更快(150ms).
func tickToolSpinner() tea.Cmd {
	return tea.Tick(150*time.Millisecond, func(t time.Time) tea.Msg {
		return toolSpinnerTickMsg(t)
	})
}

func tickCursor() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(t time.Time) tea.Msg {
		return cursorTickMsg(t)
	})
}

// tickStreamFlush 驱动流式面板节流làm mới.streamDelta không再每个 token 立即重渲，
// 而是 mark dirty;本 tick 每 16ms(~60fps)kiểm tra并hợp nhấtlàm mới一次，把 LLM 高速流式
// 期"每秒数十次toàn bộ重渲"压回 60 次giới hạn trên.
func tickStreamFlush() tea.Cmd {
	return tea.Tick(16*time.Millisecond, func(t time.Time) tea.Msg {
		return streamFlushTickMsg{}
	})
}

func listenStream(rt *host.Host) tea.Cmd {
	return func() tea.Msg {
		delta, ok := <-rt.Stream()
		if !ok {
			return nil
		}
		// sentinel 派发为 streamClearMsg，bảo đảmvới正常 delta 在同一通道里按 emit
		// thứ tựđến TUI.双通道时 clearCh với streamCh 之间không có序，✻ header 经常được
		// 错塞到上一đoạn thinking 末尾.
		if delta == host.StreamClearSentinel {
			return streamClearMsg{}
		}
		return streamDeltaMsg(delta)
	}
}

func listenAskUser(bridge *askUserBridge) tea.Cmd {
	return func() tea.Msg {
		req, ok := <-bridge.requests
		if !ok {
			return nil
		}
		return askUserMsg(req)
	}
}
