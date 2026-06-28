package host

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
	"github.com/ainovel-vi/ainovel-cli/internal/utils"
	"github.com/voocel/litellm"
)

// errorKind classifies a runtime error into a stable, short label for log
// filtering and alert routing. Returns "" when no special tag applies.
//
// err is the live error chain (may be nil after JSON serialization); msg is
// the rendered string fallback used when the chain has been flattened
// (e.g. inside sub-agent JSON results).
func errorKind(err error, msg string) string {
	if err != nil && litellm.IsStreamIdleError(err) {
		return "stream_idle"
	}
	if msg != "" && agentcore.IsStreamIdleMessage(msg) {
		return "stream_idle"
	}
	return ""
}

// Monotonically increasing event ID counter; combined with timestamp to generate stable IDs.
var eventIDCounter uint64

func nextEventID() string {
	return fmt.Sprintf("e%d", atomic.AddUint64(&eventIDCounter, 1))
}

// activeCall records an ongoing call (TOOL / DISPATCH) with ID, start time, and summary.
// summary is backfilled into finish Event on completion, ensuring replay (runtime queue) can restore line content.
type activeCall struct {
	id      string
	start   time.Time
	summary string
	depth   int
}

// observer subscribes to the coordinator event stream and projects it to the Host output channel.
// It is a pure observer and does not participate in any control decisions.
type observer struct {
	unsub   func()
	emitEv  func(Event)
	emitD   func(string)
	emitC   func()
	store   *storepkg.Store // for runtime queue persistence (consumed by ReplayQueue)
	agents  map[string]*agentState
	agentMu sync.Mutex

	// aborting is set by Host at Abort()/Close() entry and cleared at Start/Resume/Continue.
	// While set, all context-cancel derived error events are suppressed (both expected by the user
	// and to avoid duplicating the "user paused" event). Real exceptions (non-cancel) are still reported.
	aborting atomic.Bool

	streamThinking        bool
	lastThinkingByAgent   map[string]string          // agent → latest accumulated thinking text (for extracting incremental delta)
	dispatchStarts        map[string]*activeCall     // dispatched agent → in-progress DISPATCH call
	currentDispatchTarget string                     // name of currently executing subagent (handleToolEnd Args may be empty)
	toolStarts            map[string]*activeCall     // agent → in-progress TOOL call
	streamExtractors      map[string]*agentExtractor // agent → content extractor for current tool call JSON args
	streamHasContent      bool                       // whether current streamRound has already output content (for paragraph break decision)
	streamLastByte        byte                       // last byte of most recent stream output (for precise newline padding)
}

// agentExtractor records the tool name and extractor instance for an agent's current extraction.
// The tool name is used to detect "a new tool call has started", preventing cache pollution from the previous round's residual data.
type agentExtractor struct {
	tool       string
	ext        *jsonFieldExtractor
	emittedAny bool // whether this extractor has already produced content; used to add paragraph separator before first output
}

type agentState struct {
	name    string
	state   string
	tool    string
	summary string
	turn    int
	context AgentContextSnapshot
	updated time.Time
}

func newObserver(coordinator *agentcore.Agent, s *storepkg.Store, emitEv func(Event), emitD func(string), emitC func()) *observer {
	o := &observer{
		emitEv:              emitEv,
		emitD:               emitD,
		emitC:               emitC,
		store:               s,
		agents:              make(map[string]*agentState),
		lastThinkingByAgent: make(map[string]string),
		dispatchStarts:      make(map[string]*activeCall),
		toolStarts:          make(map[string]*activeCall),
		streamExtractors:    make(map[string]*agentExtractor),
	}
	o.unsub = coordinator.Subscribe(o.handle)
	return o
}

func (o *observer) finalize() {
	o.agentMu.Lock()
	defer o.agentMu.Unlock()
	for _, a := range o.agents {
		a.state = "idle"
		a.tool = ""
	}
}

// setAborting is called by Host during lifecycle transitions (Abort/Close/Start etc.),
// controlling whether "context canceled" derived events should be suppressed
// (to avoid duplicating the "user paused" event).
func (o *observer) setAborting(v bool) { o.aborting.Store(v) }

// isCancellationNoise determines whether an error is derived noise from an abort.
// Returning true only makes sense when Host is in aborting state — context.Canceled
// outside of abort may reflect a real issue (e.g. external ctx cancelled) and should still be reported.
func (o *observer) isCancellationNoise(err error, msg string) bool {
	if !o.aborting.Load() {
		return false
	}
	if err != nil && errors.Is(err, context.Canceled) {
		return true
	}
	return strings.Contains(strings.ToLower(msg), "context canceled")
}

// emitAndLog is used for the "start" state of call events: sent to TUI but not written
// to runtime queue, to avoid replay duplicates (start line + completion line). slog is
// recorded uniformly by host.emitEvent.
func (o *observer) emitAndLog(ev Event) {
	o.emitEv(ev)
}

// persistEvent writes the event to runtime queue (slog is recorded uniformly by host.emitEvent).
func (o *observer) persistEvent(ev Event) {
	if o.store == nil || o.store.Runtime == nil {
		return
	}
	priority := domain.RuntimePriorityBackground
	switch ev.Category {
	case "SYSTEM", "ERROR":
		priority = domain.RuntimePriorityControl
	}
	_, _ = o.store.Runtime.AppendQueue(domain.RuntimeQueueItem{
		Time:     ev.Time,
		Kind:     domain.RuntimeQueueUIEvent,
		Priority: priority,
		Category: ev.Category,
		Summary:  ev.Summary,
		Payload:  ev,
	})
}

func (o *observer) handle(ev agentcore.Event) {
	switch ev.Type {
	case agentcore.EventToolExecStart:
		o.handleToolStart(ev)
	case agentcore.EventToolExecUpdate:
		o.handleToolUpdate(ev)
	case agentcore.EventToolExecEnd:
		o.handleToolEnd(ev)
	case agentcore.EventMessageUpdate:
		o.handleMessageUpdate(ev)
	case agentcore.EventMessageEnd:
		o.streamClear()
	case agentcore.EventTurnStart:
		if ev.Progress != nil && ev.Progress.Kind == agentcore.ProgressTurnCounter {
			o.updateAgent(ev.Progress.Agent, func(a *agentState) {
				a.turn = ev.Progress.Turn
			})
		}
	case agentcore.EventRetry:
		if ev.RetryInfo != nil {
			msg := ""
			if ev.RetryInfo.Err != nil {
				msg = ev.RetryInfo.Err.Error()
			}
			prefix := fmt.Sprintf("thu lai (%d/%d): ", ev.RetryInfo.Attempt, ev.RetryInfo.MaxRetries)
			retryEv := Event{
				Time:     time.Now(),
				Category: "SYSTEM",
				Summary:  prefix + truncate(msg, 80),
				Detail:   prefix + msg,
				Kind:     errorKind(ev.RetryInfo.Err, msg),
				Level:    "warn",
			}
			o.emitEv(retryEv)
			o.persistEvent(retryEv)
		}
	case agentcore.EventError:
		if ev.Err != nil {
			fullMsg := ev.Err.Error()
			if o.isCancellationNoise(ev.Err, fullMsg) {
				// Lỗi ctx-cancel phát sinh từ abort do người dùng chủ động; đã có sự kiện "người dùng tạm dừng thủ công", không lặp lại tránh spam.
				slog.Debug("suppressed cancel-derived error", "module", "agent", "msg", fullMsg)
				return
			}
			errEv := Event{
				Time:     time.Now(),
				Category: "ERROR",
				Summary:  truncate(fullMsg, 120),
				Detail:   fullMsg,
				Kind:     errorKind(ev.Err, fullMsg),
				Level:    "error",
			}
			o.emitEv(errEv)
			o.persistEvent(errEv)
		}
	}
}

func (o *observer) handleMessageUpdate(ev agentcore.Event) {
	if ev.Delta == "" {
		return
	}
	// Tham số tool-call của Coordinator là JSON nhiệm vụ cho subagent, không có nội dung đọc được, loại bỏ trực tiếp.
	if ev.DeltaKind == agentcore.DeltaToolCall {
		return
	}
	o.emitStreamDelta(ev.Delta, ev.DeltaKind == agentcore.DeltaThinking)
}

func (o *observer) handleToolStart(ev agentcore.Event) {
	if ev.Tool == "" {
		return
	}
	agent := agentFromEvent(ev)

	// subagent gọi → sự kiện DISPATCH (đang thực hiện)
	if ev.Tool == "subagent" {
		sub := parseSubagentArgs(ev.Args)
		target := sub.agent
		if target == "" {
			target = "subagent"
		}
		dispatchSummary := target
		if sub.task != "" {
			firstLine := strings.TrimSpace(strings.SplitN(sub.task, "\n", 2)[0])
			if firstLine != "" {
				dispatchSummary += "(" + truncate(firstLine, 30) + ")"
			}
		}
		o.updateAgent(agent, func(a *agentState) {
			a.state = "working"
			a.tool = ev.Tool
			a.summary = fmt.Sprintf("%s → %s", agent, dispatchSummary)
		})
		o.currentDispatchTarget = target
		id := nextEventID()
		o.dispatchStarts[target] = &activeCall{id: id, start: time.Now(), summary: dispatchSummary}
		o.emitAndLog(Event{
			ID:       id,
			Time:     time.Now(),
			Category: "DISPATCH",
			Agent:    agent,
			Summary:  dispatchSummary,
			Level:    "info",
		})
		return
	}

	// công cụ của coordinator (đang thực hiện)
	toolName := displayToolName(ev.Tool, ev.Args)
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = ev.Tool
		a.summary = fmt.Sprintf("%s → %s", agent, toolName)
	})
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{id: id, start: time.Now(), summary: toolName}
	o.emitAndLog(Event{
		ID:       id,
		Time:     time.Now(),
		Category: "TOOL",
		Agent:    agent,
		Summary:  toolName,
		Level:    "info",
	})
	o.emitFallbackStreamHeader(ev.Tool)
}

func (o *observer) handleToolUpdate(ev agentcore.Event) {
	if ev.Progress == nil {
		return
	}
	switch ev.Progress.Kind {
	case agentcore.ProgressToolDelta:
		if ev.Progress.Delta != "" {
			o.handleSubagentDelta(ev.Progress)
		}
	case agentcore.ProgressToolStart:
		// Lệnh gọi công cụ bên trong đại lý con (như writer → draft_chapter).
		// Lưu ý: dòng TOOL có thể đã được phát sớm trong giai đoạn nhận diện luồng bởi handleSubagentDelta.
		// Ở đây: nếu đã phát → chỉ cập nhật summary (args lúc này đầy đủ, có thể hiển thị "tool(chuong N)"); ngược lại phát bình thường.
		if ev.Progress.Agent == "" || ev.Progress.Tool == "" {
			break
		}
		toolName := displayToolName(ev.Progress.Tool, ev.Progress.Args)
		if call, ok := o.toolStarts[ev.Progress.Agent]; ok {
			if toolName != "" && toolName != call.summary {
				call.summary = toolName
			// Phát sự kiện cập nhật chỉ summary (cùng ID), TUI applyEvent sẽ gộp
				o.emitEv(Event{
					ID:       call.id,
					Time:     call.start,
					Category: "TOOL",
					Agent:    ev.Progress.Agent,
					Summary:  toolName,
					Level:    "info",
					Depth:    call.depth,
				})
			}
			o.updateAgent(ev.Progress.Agent, func(a *agentState) {
				a.state = "working"
				a.tool = ev.Progress.Tool
				a.summary = fmt.Sprintf("%s → %s", ev.Progress.Agent, toolName)
			})
			break
		}
		// Chưa phát trước → quy trình bình thường
		// (Mô hình có tool args không luồng sẽ không kích hoạt ensureSubagentToolStarted,
		// fallback header phải được bổ sung trên đường dẫn này, nếu không các công cụ
		// không có extractor như read_chapter sẽ thiếu ✻ header trên bảng luồng, bám sát đoạn suy nghĩ trước đó.)
		id := nextEventID()
		o.toolStarts[ev.Progress.Agent] = &activeCall{id: id, start: time.Now(), summary: toolName, depth: 1}
		o.emitAndLog(Event{
			ID:       id,
			Time:     time.Now(),
			Category: "TOOL",
			Agent:    ev.Progress.Agent,
			Summary:  toolName,
			Level:    "info",
			Depth:    1,
		})
		o.updateAgent(ev.Progress.Agent, func(a *agentState) {
			a.state = "working"
			a.tool = ev.Progress.Tool
			a.summary = fmt.Sprintf("%s → %s", ev.Progress.Agent, toolName)
		})
		o.emitFallbackStreamHeader(ev.Progress.Tool)
	case agentcore.ProgressToolEnd:
		delete(o.streamExtractors, ev.Progress.Agent)
		if ev.Progress.Agent == "" {
			return
		}
		call, ok := o.toolStarts[ev.Progress.Agent]
		if !ok {
			return
		}
		delete(o.toolStarts, ev.Progress.Agent)
		// Cập nhật sự kiện cùng ID: TUI định vị dòng TOOL gốc theo ID, điền ngược FinishedAt / Duration.
		// Kèm cả Summary / Depth, đảm bảo khi replay runtime queue có thể khôi phục dòng hoàn chỉnh.
		finishEv := Event{
			ID:         call.id,
			Time:       call.start,
			FinishedAt: time.Now(),
			Category:   "TOOL",
			Agent:      ev.Progress.Agent,
			Summary:    call.summary,
			Level:      "info",
			Depth:      call.depth,
			Duration:   time.Since(call.start),
		}
		o.emitEv(finishEv)
		o.persistEvent(finishEv)
	case agentcore.ProgressThinking:
		o.handleThinkingProgress(ev)
	case agentcore.ProgressRetry:
		prefix := fmt.Sprintf("thử lại (%d/%d): ", ev.Progress.Attempt, ev.Progress.MaxRetries)
		retryEv := Event{
			Time:     time.Now(),
			Category: "SYSTEM",
			Agent:    ev.Progress.Agent,
			Summary:  prefix + truncate(ev.Progress.Message, 80),
			Detail:   prefix + ev.Progress.Message,
			Kind:     errorKind(nil, ev.Progress.Message),
			Level:    "warn",
			Depth:    1,
		}
		o.emitEv(retryEv)
		o.persistEvent(retryEv)
	case agentcore.ProgressToolError:
		delete(o.streamExtractors, ev.Progress.Agent)
		msg := ev.Progress.Message
		if msg == "" {
			msg = "unknown error"
		}
		// Nếu có dòng TOOL đang thực hiện, đánh dấu thất bại tại chỗ; ngược lại thêm dòng ERROR độc lập.
		if call, ok := o.toolStarts[ev.Progress.Agent]; ok {
			delete(o.toolStarts, ev.Progress.Agent)
			finishEv := Event{
				ID:         call.id,
				Time:       call.start,
				FinishedAt: time.Now(),
				Failed:     true,
				Category:   "TOOL",
				Agent:      ev.Progress.Agent,
				Summary:    call.summary,
				Level:      "error",
				Depth:      call.depth,
				Duration:   time.Since(call.start),
			}
			o.emitEv(finishEv)
			o.persistEvent(finishEv)
		}
		// Đính kèm dòng chi tiết ERROR (bổ sung thông tin lỗi, dễ khảo sát)
		errEv := Event{
			Time:     time.Now(),
			Category: "ERROR",
			Agent:    ev.Progress.Agent,
			Summary:  fmt.Sprintf("%s lỗi: %s", ev.Progress.Tool, truncate(msg, 100)),
			Detail:   fmt.Sprintf("%s lỗi: %s", ev.Progress.Tool, msg),
			Kind:     errorKind(nil, msg),
			Level:    "error",
			Depth:    1,
		}
		o.emitEv(errEv)
		o.persistEvent(errEv)
	case agentcore.ProgressContext:
		o.handleContextProgress(ev)
	}
}

// handleSubagentDelta phân luồng văn bản subagent và tham số lệnh gọi công cụ:
// - DeltaText chảy trực tiếp ra dưới dạng markdown
// - DeltaToolCall chỉ trích xuất trường cho công cụ nội dung dài đã biết (như draft_chapter.content) rồi chảy ra; JSON tham số của các công cụ khác đều loại bỏ
func (o *observer) handleSubagentDelta(p *agentcore.ProgressPayload) {
	if p.DeltaKind != agentcore.DeltaToolCall {
		o.emitStreamDelta(p.Delta, false)
		return
	}
	if p.Tool == "" {
		return // Tên công cụ chưa sẵn sàng, thử lại ở delta tiếp theo
	}

	// Khi nhận diện luồng thấy tên công cụ thì phát sớm sự kiện TOOL đang thực hiện, để spinner bao phủ toàn bộ thời gian sinh LLM
	// (Nếu không, "đang thực hiện" của các công cụ như draft_chapter sẽ chỉ hiển thị vài chục mili-giây khi thực thi thật).
	// Khi ProgressToolStart thật đến, nhận diện toolStarts đã có bản ghi, chỉ bổ sung summary.
	o.ensureSubagentToolStarted(p.Agent, p.Tool)

	cur, ok := o.streamExtractors[p.Agent]
	// Sau khi args của cùng lệnh gọi công cụ đã đóng (đỉnh } trúng), vẫn có thể nhận trailing delta:
	// Một số provider (đã kiểm chứng deepseek-v4-flash) sẽ chia args đơn thành nhiều chunk,
	// chunk cuối cùng sau `}` còn kèm theo khoảng trắng hoặc ký tự lặp. Nếu lúc này xử lý theo "tên công cụ khớp +
	// Done tức xây lại", extractor mới lại emit một ✻ header nữa và phân tích đoạn token đuôi
	// như args mới. Các delta này là đuôi dư thừa, loại bỏ là xong.
	if ok && cur.tool == p.Tool && cur.ext.Done() {
		return
	}
	// Tên công cụ đã đổi hoặc chưa từng tạo: tạo mới.
	if !ok || cur.tool != p.Tool {
		ext := newToolExtractor(p.Tool)
		if ext == nil {
			delete(o.streamExtractors, p.Agent)
			return
		}
		cur = &agentExtractor{tool: p.Tool, ext: ext}
		o.streamExtractors[p.Agent] = cur
	}
	if emitted := cur.ext.Feed(p.Delta); emitted != "" {
		if !cur.emittedAny {
			cur.emittedAny = true
			// streamClear để ✻ header của extractor rơi vào điểm đầu round mới, phối hợp
			// với kiểm tra HasPrefix("✻") của renderStreamContent đi theo đường dẫn
			// renderAgentBlock highlight; dùng ensureStreamParagraphBreak chỉ chèn dòng trắng không mở round, ✻ vẫn bị
			// thinking/văn bản phía trước bao bọc, rơi vào renderChapterBlock vẽ bằng màu mặc định.
			o.streamClear()
			// streamClear phòng vệ đã xoá streamExtractors. cur hiện tại còn cần tiếp tục Feed
			// delta sau của lệnh gọi công cụ này, phải lập tức đăng ký lại; ngược lại khi
			// delta đoạn sau đến sẽ tạo extractor mới, bắt đầu phân tích từ giữa args (tại `{`
			// của object lồng nhau mới vào psBeforeKey), coi timeline_events.time / foreshadow_updates.id
			// v.v. như trường cấp đỉnh, ✻ header xuất hiện lặp lại trên TUI.
			o.streamExtractors[p.Agent] = cur
		}
		o.emitStreamDelta(emitted, false)
	}
}

func (o *observer) handleThinkingProgress(ev agentcore.Event) {
	agent := ev.Progress.Agent
	thinking := ev.Progress.Thinking
	if agent == "" || thinking == "" {
		return
	}

	prev := o.lastThinkingByAgent[agent]
	delta := thinking
	if strings.HasPrefix(thinking, prev) {
		delta = thinking[len(prev):]
	}
	o.lastThinkingByAgent[agent] = thinking
	if delta == "" {
		return
	}
	o.emitStreamDelta(delta, true)
}

func (o *observer) handleContextProgress(ev agentcore.Event) {
	if ev.Progress == nil || len(ev.Progress.Meta) == 0 {
		return
	}
	var payload struct {
		Tokens        int     `json:"tokens"`
		ContextWindow int     `json:"context_window"`
		Percent       float64 `json:"percent"`
		Scope         string  `json:"scope"`
		Strategy      string  `json:"strategy"`
	}
	if json.Unmarshal(ev.Progress.Meta, &payload) != nil {
		return
	}

	agent := ev.Progress.Agent
	if agent == "" {
		agent = "coordinator"
	}

	// Cập nhật snapshot agent (thanh bên TUI luôn hiển thị)
	o.updateAgent(agent, func(a *agentState) {
		a.context = AgentContextSnapshot{
			Tokens:        payload.Tokens,
			ContextWindow: payload.ContextWindow,
			Percent:       payload.Percent,
			Scope:         payload.Scope,
			Strategy:      payload.Strategy,
		}
	})

	level := "info"
	if payload.Percent > 85 {
		level = "warn"
	}
	summary := fmt.Sprintf("%s ngữ cảnh %.0f%% (%d/%d) chiến lược: %s", agent, payload.Percent, payload.Tokens, payload.ContextWindow, payload.Strategy)

	depth := 0
	if agent != "coordinator" {
		depth = 1
	}

	if payload.Strategy != "" {
		// Đã kích hoạt nén → luồng sự kiện + nhật ký
		ctxEv := Event{Time: time.Now(), Category: "SYSTEM", Agent: agent, Summary: summary, Level: level, Depth: depth}
		o.emitEv(ctxEv)
		o.persistEvent(ctxEv)
	} else {
		// Báo cáo tỷ lệ sử dụng thông thường → chỉ nhật ký
		slogLevel := slog.LevelInfo
		if level == "warn" {
			slogLevel = slog.LevelWarn
		}
		slog.Log(context.Background(), slogLevel, summary, "module", "context", "agent", agent)
	}
}

func (o *observer) handleToolEnd(ev agentcore.Event) {
	agent := agentFromEvent(ev)
	// Công cụ kết thúc: chuyển trạng thái về idle, nếu không thanh bên sẽ luôn dừng ở working.
	// Khi đại lý con kết thúc, trạng thái dispatchTarget sẽ được xoá riêng ở dưới.
	o.updateAgent(agent, func(a *agentState) {
		a.tool = ""
		a.state = "idle"
	})
	delete(o.lastThinkingByAgent, agent)

	// Lấy bản ghi DISPATCH đang thực hiện (ev.Args của handleToolEnd có thể rỗng, lấy từ currentDispatchTarget)
	var dispatchCall *activeCall
	var dispatchTarget string
	if ev.Tool == "subagent" {
		dispatchTarget = o.currentDispatchTarget
		o.currentDispatchTarget = ""
		if dispatchTarget == "" {
			if sub := parseSubagentArgs(ev.Args); sub.agent != "" {
				dispatchTarget = sub.agent
			}
		}
		if dispatchTarget == "" {
			dispatchTarget = "subagent"
		}
		if call, ok := o.dispatchStarts[dispatchTarget]; ok {
			dispatchCall = call
			delete(o.dispatchStarts, dispatchTarget)
		}
		// Phái gửi kết thúc: đặt lại trạng thái đại lý con thành idle (tất cả đường dẫn thành công/thất bại/lỗi đều cần dọn dẹp này)
		if dispatchTarget != "subagent" {
			o.updateAgent(dispatchTarget, func(a *agentState) {
				a.state = "idle"
				a.tool = ""
			})
		}
	}

	// Lấy bản ghi đang thực hiện của công cụ trực tiếp coordinator (không phải subagent) (hiếm, nhưng đảm bảo nhất quán)
	var toolCall *activeCall
	if ev.Tool != "subagent" {
		if call, ok := o.toolStarts[agent]; ok {
			toolCall = call
			delete(o.toolStarts, agent)
		}
	}

	// Trạng thái hoàn thành lệnh gọi thống nhất (thành công/thất bại), cập nhật dòng gốc qua cùng ID
	emitFinish := func(call *activeCall, category, agentName string, failed bool) {
		if call == nil {
			return
		}
		level := "success"
		if failed {
			level = "error"
		}
		finishEv := Event{
			ID:         call.id,
			Time:       call.start,
			FinishedAt: time.Now(),
			Failed:     failed,
			Category:   category,
			Agent:      agentName,
			Summary:    call.summary,
			Level:      level,
			Depth:      call.depth,
			Duration:   time.Since(call.start),
		}
		o.emitEv(finishEv)
		o.persistEvent(finishEv)
	}
	emitDispatchFinish := func(failed bool) {
		emitFinish(dispatchCall, "DISPATCH", dispatchTarget, failed)
	}
	emitToolFinish := func(failed bool) {
		emitFinish(toolCall, "TOOL", agent, failed)
	}
	// Dự phòng: nếu khi subagent kết thúc, bên trong subagent đó vẫn còn lệnh gọi TOOL chưa hoàn thành (ví dụ ensureSubagentToolStarted
	// đã phát sớm sự kiện đang thực hiện, nhưng sau đó abort/context cancel
	// khiến ProgressToolEnd không đến), buộc phát finish tại đây, tránh dòng TOOL mãi mãi "đang thực hiện". Trạng thái đồng bộ theo dispatch.
	flushOrphanSubagentTool := func(failed bool) {
		if dispatchTarget == "" {
			return
		}
		call, ok := o.toolStarts[dispatchTarget]
		if !ok {
			return
		}
		delete(o.toolStarts, dispatchTarget)
		delete(o.streamExtractors, dispatchTarget)
		emitFinish(call, "TOOL", dispatchTarget, failed)
	}

	if ev.IsError {
		depth := 0
		if agent != "coordinator" {
			depth = 1
		}
		errText := ""
		if len(ev.Result) > 0 {
			errText = string(ev.Result)
		}
		// ctx-cancel phát sinh từ abort do người dùng chủ động: dọn dẹp trạng thái vẫn phải chạy (dòng dispatch / tool phải trở về trạng thái hoàn thành),
		// nhưng bỏ qua dòng ERROR độc lập + nhật ký lỗi, giữ nhất quán với đường dẫn EventError.
		if o.isCancellationNoise(nil, errText) {
			slog.Debug("suppressed cancel-derived tool error", "module", "agent", "tool", ev.Tool, "msg", errText)
			flushOrphanSubagentTool(true)
			emitDispatchFinish(true)
			emitToolFinish(true)
			return
		}
		summary := fmt.Sprintf("%s thất bại", ev.Tool)
		detail := summary
		kind := ""
		if errText != "" {
			kind = errorKind(nil, errText)
			detail = fmt.Sprintf("%s → %s: %s", agent, ev.Tool, errText)
			summary += ": " + truncate(errText, 120)
		}
		flushOrphanSubagentTool(true)
		emitDispatchFinish(true)
		emitToolFinish(true)
		errEv := Event{
			Time:     time.Now(),
			Category: "ERROR",
			Agent:    agent,
			Summary:  summary,
			Detail:   detail,
			Kind:     kind,
			Level:    "error",
			Depth:    depth,
		}
		o.emitEv(errEv)
		o.persistEvent(errEv)
		return
	}

	if errEv, fullErr := o.subagentResultErrorEvent(ev); errEv != nil {
		if o.isCancellationNoise(nil, fullErr) {
			slog.Debug("suppressed cancel-derived subagent error", "module", "agent", "tool", ev.Tool, "msg", fullErr)
			flushOrphanSubagentTool(true)
			emitDispatchFinish(true)
			return
		}
		if dispatchTarget != "" && dispatchTarget != "subagent" {
			errEv.Agent = dispatchTarget
		}
		flushOrphanSubagentTool(true)
		emitDispatchFinish(true)
		o.emitEv(*errEv)
		o.persistEvent(*errEv)
		return
	}

	// subagent hoàn thành thành công → cập nhật dòng DISPATCH gốc thành trạng thái hoàn thành (kèm thời gian)
	if ev.Tool == "subagent" {
		flushOrphanSubagentTool(false)
		emitDispatchFinish(false)
		return
	}

	// Công cụ trực tiếp coordinator hoàn thành thành công
	emitToolFinish(false)
}

func (o *observer) emitStreamDelta(delta string, thinking bool) {
	if delta == "" {
		return
	}
	if thinking != o.streamThinking {
		o.emitD(utils.ThinkingSep)
		o.streamThinking = thinking
	}
	o.emitD(delta)
	o.streamHasContent = true
	o.streamLastByte = delta[len(delta)-1]
}

// ensureSubagentToolStarted khi nhận diện luồng thấy tool_call xuất hiện lần đầu, đăng ký trước một
// lệnh gọi TOOL đang thực hiện cho agent đó, khiến spinner của luồng sự kiện bao phủ thời gian
// "LLM luồng sinh tham số tool_call" (thường chiếm 99% tổng thời gian lệnh gọi).
// args lúc này chưa đầy đủ, tạm dùng tên công cụ thuần làm summary; khi ProgressToolStart thật đến sẽ bổ sung summary có tham số.
func (o *observer) ensureSubagentToolStarted(agent, tool string) {
	if agent == "" || tool == "" {
		return
	}
	if _, ok := o.toolStarts[agent]; ok {
		return // đã có lệnh gọi đang thực hiện, lũy đẳng
	}
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{
		id:      id,
		start:   time.Now(),
		summary: tool, // tạm dùng tên công cụ thuần, ProgressToolStart đến có thể cập nhật thành tool(chuong N)
		depth:   1,
	}
	o.emitAndLog(Event{
		ID:       id,
		Time:     time.Now(),
		Category: "TOOL",
		Agent:    agent,
		Summary:  tool,
		Level:    "info",
		Depth:    1,
	})
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = tool
	})
	o.emitFallbackStreamHeader(tool)
}

// emitFallbackStreamHeader bổ sung một dòng ✻ tiêu đề cho công cụ chưa cấu hình extractor trên bảng luồng.
// Ba đường dẫn đều phải gọi để đảm bảo nhất quán:
//  1. ensureSubagentToolStarted -- tool args luồng subagent (DeltaToolCall)
//  2. handleToolUpdate ProgressToolStart -- tool args không luồng subagent
//  3. handleToolStart -- công cụ của coordinator
//
// Thiếu bất kỳ đường dẫn nào, cùng một công cụ sẽ "writer gọi có ✻, coordinator gọi không ✻" hoặc ngược lại.
func (o *observer) emitFallbackStreamHeader(tool string) {
	if _, has := toolDisplays[tool]; has {
		return // có extractor, header do extractor tự xuất
	}
	o.streamClear()
	o.emitStreamDelta(streamHeaderFallback(tool)+"\n", false)
}

// streamHeaderFallback sinh văn bản header luồng cho công cụ chưa cấu hình extractor,
// để người dùng ngay cả với công cụ đọc nhẹ cũng thấy "đang gọi gì".
//
// Tiền tố "✻ " là đánh dấu "khối điều phối agent" theo quy ước — renderStreamContent của TUI thấy
// tiền tố này sẽ đi theo đường dẫn renderAgentBlock để render (biểu tượng + label highlight + đường phân cách),
// ngược lại sẽ rơi vào đường dẫn khối văn bản dùng màu terminal mặc định, header trông như văn bản bình thường không nổi bật.
func streamHeaderFallback(tool string) string {
	label := tool
	switch tool {
	case "ask_user":
		label = "hỏi người dùng"
	}
	return "✻ " + label
}

// streamClear thông báo TUI bắt đầu vòng streamRound mới, đồng thời đặt lại trạng thái liên quan đến phân cách đoạn.
// Về logic, round mới là "stream rỗng", nếu không lần đầu tiên extractor emit sẽ nhầm bổ sung dòng trống dẫn đầu.
//
// streamThinking phải đặt lại cùng lúc: emitStreamDelta dùng streamThinking theo dõi xuyên các lệnh gọi
// đoạn trước có phải suy nghĩ hay không. Trong round mới chưa xuất nội dung gì, lần emit(thinking=false) tiếp theo
// không nên chèn thêm ThinkingSep. Ngược lại fallback header (như ✻ đọc chuong) sẽ bị \x02
// chiếm vị trí dẫn đầu, HasPrefix("✻") của renderStreamContent không khớp, cả đoạn rơi vào đường dẫn văn bản
// lại bị ThinkingSep cắt thành đoạn suy nghĩ, màu title bị vẽ thành màu suy nghĩ.
func (o *observer) streamClear() {
	o.emitC()
	o.streamHasContent = false
	o.streamLastByte = 0
	o.streamThinking = false
	// ProgressToolEnd của subagent vòng trước đã delete trước khi kết thúc, xoá phòng vệ tại đây.
	if len(o.streamExtractors) > 0 {
		o.streamExtractors = make(map[string]*agentExtractor)
	}
}

func (o *observer) subagentResultErrorEvent(ev agentcore.Event) (*Event, string) {
	if ev.Tool != "subagent" || len(ev.Result) == 0 {
		return nil, ""
	}
	sub := parseSubagentArgs(ev.Args)
	errMsg := parseSubagentResultError(ev.Result)
	if errMsg == "" {
		return nil, ""
	}

	target := "subagent"
	if sub.agent != "" {
		target = sub.agent
	}
	fullErr := fmt.Sprintf("%s thất bại: %s", target, errMsg)
	return &Event{
		Time:     time.Now(),
		Category: "ERROR",
		Agent:    "coordinator",
		Summary:  fmt.Sprintf("%s thất bại: %s", target, truncate(errMsg, 120)),
		Detail:   fullErr,
		Kind:     errorKind(nil, errMsg),
		Level:    "error",
	}, fullErr
}

func (o *observer) updateAgent(name string, fn func(*agentState)) {
	if name == "" {
		return
	}
	o.agentMu.Lock()
	defer o.agentMu.Unlock()
	a, ok := o.agents[name]
	if !ok {
		a = &agentState{name: name, state: "idle"}
		o.agents[name] = a
	}
	fn(a)
	a.updated = time.Now()
}

func (o *observer) agentSnapshots() []AgentSnapshot {
	o.agentMu.Lock()
	defer o.agentMu.Unlock()
	snaps := make([]AgentSnapshot, 0, len(o.agents))
	for _, a := range o.agents {
		snaps = append(snaps, AgentSnapshot{
			Name:      a.name,
			State:     a.state,
			Summary:   a.summary,
			Tool:      a.tool,
			Turn:      a.turn,
			Context:   a.context,
			UpdatedAt: a.updated,
		})
	}
	return snaps
}

func agentFromEvent(ev agentcore.Event) string {
	if ev.Progress != nil && ev.Progress.Agent != "" {
		return ev.Progress.Agent
	}
	return "coordinator"
}

func displayToolName(tool string, args json.RawMessage) string {
	if len(args) == 0 {
		return tool
	}
	switch tool {
	case "save_foundation":
		var p struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(args, &p) == nil && p.Type != "" {
			return fmt.Sprintf("%s[%s]", tool, p.Type)
		}
	case "commit_chapter", "plan_chapter", "draft_chapter", "check_consistency":
		var p struct {
			Chapter int `json:"chapter"`
		}
		if json.Unmarshal(args, &p) == nil && p.Chapter > 0 {
			return fmt.Sprintf("%s(chuong %d)", tool, p.Chapter)
		}
	case "save_review":
		var p struct {
			Chapter int    `json:"chapter"`
			Scope   string `json:"scope"`
			Verdict string `json:"verdict"`
		}
		if json.Unmarshal(args, &p) == nil {
			label := ""
			switch p.Scope {
			case "arc":
				label = "chuỗi này"
			case "global":
				label = "toàn cục"
			default:
				if p.Chapter > 0 {
					label = fmt.Sprintf("chuong %d", p.Chapter)
				}
			}
			if label == "" {
				return tool
			}
			if p.Verdict != "" {
				return fmt.Sprintf("%s(%s·%s)", tool, label, p.Verdict)
			}
			return fmt.Sprintf("%s(%s)", tool, label)
		}
	case "novel_context":
		var p struct {
			Chapter int `json:"chapter"`
		}
		if json.Unmarshal(args, &p) == nil && p.Chapter > 0 {
			return fmt.Sprintf("%s(chuong %d)", tool, p.Chapter)
		}
	case "read_chapter":
		var p struct {
			Chapter   int    `json:"chapter"`
			Source    string `json:"source"`
			Character string `json:"character"`
		}
		if json.Unmarshal(args, &p) == nil && p.Chapter > 0 {
			suffix := ""
			if p.Character != "" {
				suffix = "·đối thoại"
			} else if p.Source == "draft" {
				suffix = "·bản nháp"
			}
			return fmt.Sprintf("%s(chuong %d%s)", tool, p.Chapter, suffix)
		}
	}
	return tool
}

type subagentInvocation struct {
	agent string
	task  string
}

func parseSubagentResultError(result json.RawMessage) string {
	if len(result) == 0 {
		return ""
	}
	// Lỗi phổ biến: object {"error": "..."} (unknown agent / invalid model / sub-agent thực thi thất bại)
	var obj struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(result, &obj); err == nil && obj.Error != "" {
		return obj.Error
	}
	// Tương thích với giá trị trả về lỗi dạng chuỗi thuần của agentcore SubAgentTool:
	// "Invalid parameters: ..." / "background mode requires ..." / "Too many parallel tasks ..."
	// Đây là những lỗi xác thực tham số ở tầng tool, is_error=false nhưng nội dung là mô tả lỗi — cần nhận diện là lỗi để tránh đánh giá nhầm là thành công.
	var s string
	if json.Unmarshal(result, &s) == nil && isSubagentErrorString(s) {
		return s
	}
	return ""
}

var subagentErrorPrefixes = []string{
	"Invalid parameters",
	"background mode requires",
	"Too many parallel tasks",
}

func isSubagentErrorString(s string) bool {
	for _, p := range subagentErrorPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func parseSubagentArgs(args json.RawMessage) subagentInvocation {
	if len(args) == 0 {
		return subagentInvocation{}
	}
	var p struct {
		Agent string `json:"agent"`
		Task  string `json:"task"`
	}
	if json.Unmarshal(args, &p) == nil && p.Agent != "" {
		return subagentInvocation{agent: p.Agent, task: p.Task}
	}
	return subagentInvocation{}
}
