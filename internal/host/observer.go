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
	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/utils"
)

// errorKind classifies a runtime error into a stable, short label for log
// filtering and alert routing. Returns "" when no special tag applies.
//
// err is the live error chain (may be nil after JSON serialization); msg is
// the rendered string fallback used when the chain has been flattened
// (e.g. inside sub-agent JSON results).
func errorKind(err error, msg string) string {
	if err != nil && errors.Is(err, agentcore.ErrProviderStreamIdle) {
		return "stream_idle"
	}
	if msg != "" && agentcore.IsStreamIdleMessage(msg) {
		return "stream_idle"
	}
	return ""
}

// Bộ đếm ID sự kiện tăng dần đơn điệu; điều phối dấu thời gian tạo ID ổn định.
var eventIDCounter uint64

func nextEventID() string {
	return fmt.Sprintf("e%d", atomic.AddUint64(&eventIDCounter, 1))
}

// activeCall ghi chép một lần đang thực hiện lệnh gọi (TOOL / DISPATCH) ID, thời điểm bắt đầu với summary.
// summary sẽ được điền ngược vào finish sự kiện khi hoàn thành, bảo đảm replay (runtime queue) có thể hoàn nguyên nội dung.
type activeCall struct {
	id string
	start time.Time
	summary string
	depth int
}

// observer theo dõi coordinator sự kiện dòng và chiếu đến Host xuất kênh.
// Nó là người quan sát thuần túy, không tham gia bất kỳ quyết định kiểm soát nào.
type observer struct {
	unsub func()
	emitEv func(Event)
	emitD func(string)
	emitC func()
	store *storepkg.Store // dùng cho runtime queue bền vững (ReplayQueue tiêu thụ)
	agents map[string]*agentState
	agentMu sync.Mutex

	// aborting do Host tại Abort()/Close() đầu vào bật, Start/Resume/Continue tắt.
	// Trong thời gian bật, tất cả context-cancel lỗi sự kiện được áp chế (vừa là kỳ vọng người dùng, cũng tránh
	// "người dùng thủ công tạm dừng" sự kiện lặp lại). Thật bất thường (không phải cancel) vẫn báo lên như bình thường.
	aborting atomic.Bool

	streamThinking bool
	lastThinkingByAgent map[string]string // agent → văn bản thinking tích lũy gần nhất (dùng để trích xuất tăng delta)
	dispatchStarts map[string]*activeCall // dispatched agent → lệnh gọi DISPATCH đang thực hiện
	currentDispatchTarget string // subagent đang thực hiện hiện tại (khi handleToolEnd thì Args có thể rỗng)
	toolStarts map[string]*activeCall // agent → lệnh gọi TOOL đang thực hiện
	streamExtractors map[string]*agentExtractor // agent → bộ trích xuất nội dung tham số JSON công cụ đang thực hiện
	streamArgPrefixes map[string]string // agent/tool → tiền tố tham số dòng, dùng để nhận diện nhẹ nhãn trước
	streamArgLabels map[string]string // agent/tool → nhãn hiển thị đã nhận diện trước từ tham số dòng
	streamHasContent bool // streamRound hiện tại đã xuất nội dung chưa (xác định có cần phân cách đoạn văn hay không)
	streamLastByte byte // byte cuối cùng của lần xuất dòng gần nhất (dùng để bổ chính xác xuống dòng)
}

// agentExtractor ghi chép một agent hiện tại đang trích xuất tên công cụ với thể hiện bộ trích xuất.
// Tên công cụ dùng để phát hiện "lệnh gọi công cụ mới đã bắt đầu", tránh bộ đệm bị nhiễm bẩn từ vòng trước.
type agentExtractor struct {
	tool string
	ext *jsonFieldExtractor
	emittedAny bool // bộ trích xuất này đã sản xuất nội dung chưa; dùng để bổ phân cách đoạn văn trước lần xuất đầu
}

type agentState struct {
	name string
	state string
	tool string
	summary string
	turn int
	context AgentContextSnapshot
	updated time.Time
}

func newObserver(coordinator *agentcore.Agent, s *storepkg.Store, emitEv func(Event), emitD func(string), emitC func()) *observer {
	o := &observer{
		emitEv: emitEv,
		emitD: emitD,
		emitC: emitC,
		store: s,
		agents: make(map[string]*agentState),
		lastThinkingByAgent: make(map[string]string),
		dispatchStarts: make(map[string]*activeCall),
		toolStarts: make(map[string]*activeCall),
		streamExtractors: make(map[string]*agentExtractor),
		streamArgPrefixes: make(map[string]string),
		streamArgLabels: make(map[string]string),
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

// setAborting do Host gọi tại Abort/Close/Start và các điểm chuyển chu kỳ sinh mệnh, kiểm soát
// "context canceled" loại lỗi sự kiện có cần áp chế hay không (tránh "người dùng thủ công tạm dừng" lặp lại).
func (o *observer) setAborting(v bool) { o.aborting.Store(v) }

// isCancellationNoise xác định một lỗi có phải là tiếng ồn do abort hay không.
// Chỉ khi Host ở trạng thái aborting trả về true mới có ý nghĩa -- trong thời gian không abort
// context.Canceled có thể phản ánh vấn đề thật (như bên ngoài ctx đã bị bỏ), vẫn nên báo lên.
func (o *observer) isCancellationNoise(err error, msg string) bool {
	if !o.aborting.Load() {
		return false
	}
	if err != nil && errors.Is(err, context.Canceled) {
		return true
	}
	return strings.Contains(strings.ToLower(msg), "context canceled")
}

// emitAndLog dùng để gọi loại sự kiện trạng thái "bắt đầu": gửi cho TUI nhưng không ghi runtime queue,
// tránh replay "bắt đầu một dòng, hoàn thành lại một dòng" lặp lại. slog do host.emitEvent thống nhất ghi chép.
func (o *observer) emitAndLog(ev Event) {
	o.emitEv(ev)
}

// persistEvent ghi sự kiện vào runtime queue (slog do host.emitEvent thống nhất ghi chép).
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
		Time: ev.Time,
		Kind: domain.RuntimeQueueUIEvent,
		Priority: priority,
		Category: ev.Category,
		Summary: ev.Summary,
		Payload: ev,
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
			prefix := fmt.Sprintf("thử lại (%d/%d): ", ev.RetryInfo.Attempt, ev.RetryInfo.MaxRetries)
			retryEv := Event{
				Time: time.Now(),
				Category: "SYSTEM",
				Summary: prefix + truncate(msg, 80),
				Detail: prefix + msg,
				Kind: errorKind(ev.RetryInfo.Err, msg),
				Level: "warn",
			}
			o.emitEv(retryEv)
			o.persistEvent(retryEv)
		}
	case agentcore.EventError:
		if ev.Err != nil {
			fullMsg := ev.Err.Error()
			if o.isCancellationNoise(ev.Err, fullMsg) {
				// abort chủ động của người dùng ctx-cancel lỗi; đã có sự kiện "người dùng thủ công tạm dừng", không lặp lại làm loạn màn hình.
				o.flushActiveCalls(true)
				slog.Debug("suppressed cancel-derived error", "module", "agent", "msg", fullMsg)
				return
			}
			o.flushActiveCalls(true)
			errEv := Event{
				Time: time.Now(),
				Category: "ERROR",
				Summary: truncate(fullMsg, 120),
				Detail: fullMsg,
				Kind: errorKind(ev.Err, fullMsg),
				Level: "error",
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
	if ev.DeltaKind == agentcore.DeltaToolCall {
		o.handleCoordinatorToolDelta(ev)
		return
	}
	o.emitStreamDelta(ev.Delta, ev.DeltaKind == agentcore.DeltaThinking)
}

func (o *observer) handleToolStart(ev agentcore.Event) {
	if ev.Tool == "" {
		return
	}
	agent := agentFromEvent(ev)

	// lệnh gọi subagent → sự kiện DISPATCH (đang thực hiện)
	if ev.Tool == "subagent" {
		sub := parseSubagentArgs(ev.Args)
		target := sub.agent
		if target == "" {
			target = "subagent"
		}
		dispatchSummary := dispatchSummary(target, sub.task)
		o.updateAgent(agent, func(a *agentState) {
			a.state = "working"
			a.tool = ev.Tool
			a.summary = fmt.Sprintf("%s → %s", agent, dispatchSummary)
		})
		o.currentDispatchTarget = target
		if call, ok := o.dispatchStarts["subagent"]; ok {
			delete(o.dispatchStarts, "subagent")
			o.dispatchStarts[target] = call
			o.updateDispatchSummary(target, dispatchSummary)
			return
		}
		id := nextEventID()
		o.dispatchStarts[target] = &activeCall{id: id, start: time.Now(), summary: dispatchSummary}
		o.emitAndLog(Event{
			ID: id,
			Time: time.Now(),
			Category: "DISPATCH",
			Agent: agent,
			Summary: dispatchSummary,
			Level: "info",
		})
		return
	}

	// công cụ của coordinator (đang thực hiện)
	toolName := displayToolName(ev.Tool, ev.Args)
	if _, ok := o.toolStarts[agent]; ok {
		o.updateToolCallSummary(agent, ev.Tool, toolName)
		return
	}
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = ev.Tool
		a.summary = fmt.Sprintf("%s → %s", agent, toolName)
	})
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{id: id, start: time.Now(), summary: toolName}
	o.emitAndLog(Event{
		ID: id,
		Time: time.Now(),
		Category: "TOOL",
		Agent: agent,
		Summary: toolName,
		Level: "info",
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
		// lệnh gọi công cụ nội bộ subagent (như writer -> draft_chapter).
		// chú ý: TOOL dòng có thể đã được handleSubagentDelta phát trước trong nhận diện dòng.
		// ở đây: nếu đã phát -> chỉ cập nhật summary (lúc này args đầy đủ, có thể hiển "tool(chương N)"); nếu chưa phát bình thường.
		if ev.Progress.Agent == "" || ev.Progress.Tool == "" {
			break
		}
		toolName := displayToolName(ev.Progress.Tool, ev.Progress.Args)
		if _, ok := o.toolStarts[ev.Progress.Agent]; ok {
			o.updateToolCallSummary(ev.Progress.Agent, ev.Progress.Tool, toolName)
			o.updateAgent(ev.Progress.Agent, func(a *agentState) {
				a.state = "working"
				a.tool = ev.Progress.Tool
				a.summary = fmt.Sprintf("%s → %s", ev.Progress.Agent, toolName)
			})
			break
		}
		// chưa phát trước -> quy trình bình thường
		// (model args công cụ phi dòng sẽ không kích hoạt ensureSubagentToolStarted,
		// fallback header phải bổ trên đường dẫn này, nếu không read_chapter loại
		// công cụ không có extractor sẽ không có ✻ phần đầu trên bảng dòng, bám sát đoạn suy nghĩ trước.)
		id := nextEventID()
		o.toolStarts[ev.Progress.Agent] = &activeCall{id: id, start: time.Now(), summary: toolName, depth: 1}
		o.emitAndLog(Event{
			ID: id,
			Time: time.Now(),
			Category: "TOOL",
			Agent: ev.Progress.Agent,
			Summary: toolName,
			Level: "info",
			Depth: 1,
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
		// sự kiện cập nhật cùng ID: TUI theo ID định vị TOOL dòng ban đầu, điền ngược FinishedAt / Duration.
		// Summary / Depth cũng mang theo, bảo đảm runtime queue replay có thể hoàn nguyên dòng đầy đủ.
		finishEv := Event{
			ID: call.id,
			Time: call.start,
			FinishedAt: time.Now(),
			Category: "TOOL",
			Agent: ev.Progress.Agent,
			Summary: call.summary,
			Level: "info",
			Depth: call.depth,
			Duration: time.Since(call.start),
		}
		o.emitEv(finishEv)
		o.persistEvent(finishEv)
	case agentcore.ProgressThinking:
		o.handleThinkingProgress(ev)
	case agentcore.ProgressRetry:
		prefix := fmt.Sprintf("thử lại (%d/%d): ", ev.Progress.Attempt, ev.Progress.MaxRetries)
		retryEv := Event{
			Time: time.Now(),
			Category: "SYSTEM",
			Agent: ev.Progress.Agent,
			Summary: prefix + truncate(ev.Progress.Message, 80),
			Detail: prefix + ev.Progress.Message,
			Kind: errorKind(nil, ev.Progress.Message),
			Level: "warn",
			Depth: 1,
		}
		o.emitEv(retryEv)
		o.persistEvent(retryEv)
	case agentcore.ProgressToolError:
		delete(o.streamExtractors, ev.Progress.Agent)
		msg := ev.Progress.Message
		if msg == "" {
			msg = "unknown error"
		}
		// nếu có TOOL dòng đang thực hiện, đánh dấu thất bại tại chỗ; nếu không thì độc lập thêm vào ERROR dòng.
		if call, ok := o.toolStarts[ev.Progress.Agent]; ok {
			delete(o.toolStarts, ev.Progress.Agent)
			finishEv := Event{
				ID: call.id,
				Time: call.start,
				FinishedAt: time.Now(),
				Failed: true,
				Category: "TOOL",
				Agent: ev.Progress.Agent,
				Summary: call.summary,
				Level: "error",
				Depth: call.depth,
				Duration: time.Since(call.start),
			}
			o.emitEv(finishEv)
			o.persistEvent(finishEv)
		}
		// đính kèm ERROR dòng chi tiết (bổ sung thông tin lỗi, tiện để kiểm tra)
		errEv := Event{
			Time: time.Now(),
			Category: "ERROR",
			Agent: ev.Progress.Agent,
			Summary: fmt.Sprintf("%s lỗi: %s", ev.Progress.Tool, truncate(msg, 100)),
			Detail: fmt.Sprintf("%s lỗi: %s", ev.Progress.Tool, msg),
			Kind: errorKind(nil, msg),
			Level: "error",
			Depth: 1,
		}
		o.emitEv(errEv)
		o.persistEvent(errEv)
	case agentcore.ProgressContext:
		o.handleContextProgress(ev)
	}
}

// handleSubagentDelta phân dòng văn bản subagent với tham số lệnh gọi công cụ:
// - DeltaText trực tiếp là markdown dòng ra
// - DeltaToolCall chỉ trích xuất trường nội dung dài đã biết (như draft_chapter.content) dòng ra; công cụ khác tham số JSON toàn bộ bỏ
func (o *observer) handleSubagentDelta(p *agentcore.ProgressPayload) {
	if p.DeltaKind != agentcore.DeltaToolCall {
		o.emitStreamDelta(p.Delta, false)
		return
	}
	if p.Tool == "" {
		return // tên công cụ chưa sẵn sàng, delta tiếp theo thử lại
	}

	// khi nhận diện dòng phát hiện tên công cụ, phát trước TOOL sự kiện đang thực hiện, để spinner bao trùm toàn đoạn LLM tạo
	// (nếu không draft_chapter loại công cụ "đang thực hiện" chỉ hiển trong vài chục mili-giây thật Execute).
	// khi ProgressToolStart thật đến, nhận thấy toolStarts đã có ghi chép, chỉ bổ khuyết summary.
	o.ensureSubagentToolStarted(p.Agent, p.Tool)
	o.updateToolCallSummaryFromDelta(p.Agent, p.Tool, p.Delta)

	cur, ok := o.streamExtractors[p.Agent]
	// cùng lệnh gọi công cụ args đã đóng (dấu } tầng trên cùng khớp) sau, vẫn có thể nhận delta trailing:
	// một số provider (deepseek-v4-flash thực đo) sẽ tách args đơn thành nhiều chunk,
	// chunk cuối cùng sau `}` còn theo khoảng trắng hoặc ký tự lặp lại. lúc này nếu theo "tên công cụ khớp +
	// Done tức tái tạo" xử lý, bộ trích xuất mới lại emit một lần ✻ phần đầu và đem đoạn đuôi token
	// làm args mới phân tích. những delta này là đuôi thừa, bỏ qua là được.
	if ok && cur.tool == p.Tool && cur.ext.Done() {
		return
	}
	// tên công cụ thay đổi hoặc chưa từng tạo: tạo mới.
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
			// streamClear khiến extractor ✻ header rơi vào điểm đầu vòng mới, phối hợp
			// renderStreamContent HasPrefix("✻") kiểm tra đi đường dẫn renderAgentBlock nổi bật
			// ; dùng ensureStreamParagraphBreak chỉ chèn dòng trắng không mở vòng, ✻ vẫn sẽ được
			// thinking/nội dung chính trước bọc lại, rơi vào renderChapterBlock dùng màu mặc định vẽ bỏ.
			o.streamClear()
			// streamClear phòng ngự xóa sạch streamExtractors. hiện tại cur còn phải tiếp tục Feed
			// lệnh gọi công cụ delta tiếp theo, phải lập tức đăng ký ngược lại; nếu không đoạn delta tiếp
			// theo đến sẽ tạo extractor mới, từ args trong đoạn bắt đầu phân tích (tại vị trí `{` lồng nhau
			// mới tiến vào psBeforeKey), đem timeline_events.time / foreshadow_updates.id
			// v.v. làm trường tầng trên cùng, TUI xuất hiện lặp lại ✻ header.
			o.streamExtractors[p.Agent] = cur
		}
		o.emitStreamDelta(emitted, false)
	}
}

func (o *observer) handleCoordinatorToolDelta(ev agentcore.Event) {
	msg, ok := ev.Message.(agentcore.Message)
	if !ok {
		return
	}
	call, ok := latestToolCall(msg)
	if !ok || call.Name == "" {
		return
	}
	if call.Name == "subagent" {
		o.ensureCoordinatorDispatchStarted(call)
		o.updateCoordinatorDispatchSummaryFromDelta(ev.Delta)
		return
	}
	o.ensureCoordinatorToolStarted(call.Name)
	o.updateToolCallSummaryFromDelta("coordinator", call.Name, ev.Delta)
}

func latestToolCall(msg agentcore.Message) (agentcore.ToolCall, bool) {
	calls := msg.ToolCalls()
	if len(calls) == 0 {
		return agentcore.ToolCall{}, false
	}
	return calls[len(calls)-1], true
}

func (o *observer) ensureCoordinatorToolStarted(tool string) {
	const agent = "coordinator"
	if tool == "" {
		return
	}
	if _, ok := o.toolStarts[agent]; ok {
		return
	}
	o.resetStreamArgLabel(agent, tool)
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{id: id, start: time.Now(), summary: tool}
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = tool
		a.summary = fmt.Sprintf("%s → %s", agent, tool)
	})
	o.emitAndLog(Event{
		ID: id,
		Time: time.Now(),
		Category: "TOOL",
		Agent: agent,
		Summary: tool,
		Level: "info",
	})
	o.emitFallbackStreamHeader(tool)
}

func (o *observer) ensureCoordinatorDispatchStarted(call agentcore.ToolCall) {
	if _, ok := o.dispatchStarts["subagent"]; ok {
		return
	}
	o.resetStreamArgLabel("coordinator", call.Name)
	id := nextEventID()
	o.dispatchStarts["subagent"] = &activeCall{id: id, start: time.Now(), summary: "subagent"}
	o.currentDispatchTarget = "subagent"
	o.updateAgent("coordinator", func(a *agentState) {
		a.state = "working"
		a.tool = call.Name
		a.summary = "coordinator → subagent"
	})
	o.emitAndLog(Event{
		ID: id,
		Time: time.Now(),
		Category: "DISPATCH",
		Agent: "coordinator",
		Summary: "subagent",
		Level: "info",
	})
}

func (o *observer) updateCoordinatorDispatchSummaryFromDelta(delta string) {
	const key = "subagent"
	prefix := o.streamArgPrefixes[streamArgKey("coordinator", key)] + delta
	if len(prefix) > 1024 {
		prefix = prefix[:1024]
	}
	o.streamArgPrefixes[streamArgKey("coordinator", key)] = prefix

	agent := firstJSONStringField(prefix, "agent")
	if agent == "" {
		return
	}
	task := firstJSONStringField(prefix, "task")
	summary := dispatchSummary(agent, task)
	labelKey := streamArgKey("coordinator", key)
	if o.streamArgLabels[labelKey] == summary {
		return
	}
	o.streamArgLabels[labelKey] = summary
	o.updateDispatchSummary("subagent", summary)
}

func dispatchSummary(agent, task string) string {
	if agent == "" {
		agent = "subagent"
	}
	if task == "" {
		return agent
	}
	firstLine := strings.TrimSpace(strings.SplitN(task, "\n", 2)[0])
	if firstLine == "" {
		return agent
	}
	return agent + "(" + truncate(firstLine, 30) + ")"
}

func (o *observer) updateToolCallSummary(agent, tool, summary string) {
	if agent == "" || summary == "" {
		return
	}
	call, ok := o.toolStarts[agent]
	if !ok || call.summary == summary {
		return
	}
	call.summary = summary
	o.emitEv(Event{
		ID: call.id,
		Time: call.start,
		Category: "TOOL",
		Agent: agent,
		Summary: summary,
		Level: "info",
		Depth: call.depth,
	})
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = tool
		a.summary = fmt.Sprintf("%s → %s", agent, summary)
	})
}

func (o *observer) updateDispatchSummary(target, summary string) {
	if target == "" || summary == "" {
		return
	}
	call, ok := o.dispatchStarts[target]
	if !ok || call.summary == summary {
		return
	}
	call.summary = summary
	o.emitEv(Event{
		ID: call.id,
		Time: call.start,
		Category: "DISPATCH",
		Agent: "coordinator",
		Summary: summary,
		Level: "info",
		Depth: call.depth,
	})
}

func (o *observer) updateToolCallSummaryFromDelta(agent, tool, delta string) {
	key := streamArgKey(agent, tool)
	prefix := o.streamArgPrefixes[key] + delta
	if len(prefix) > 512 {
		prefix = prefix[:512]
	}
	o.streamArgPrefixes[key] = prefix

	summary := streamedToolLabel(tool, prefix)
	if summary == "" {
		return
	}
	if o.streamArgLabels[key] == summary {
		return
	}
	o.streamArgLabels[key] = summary
	o.updateToolCallSummary(agent, tool, summary)
}

func streamArgKey(agent, tool string) string {
	return agent + "\x00" + tool
}

func streamedToolLabel(tool, delta string) string {
	if tool != "save_foundation" || delta == "" {
		return ""
	}
	typ := firstJSONStringField(delta, "type")
	if typ == "" {
		return ""
	}
	return fmt.Sprintf("%s[%s]", tool, typ)
}

func firstJSONStringField(raw, field string) string {
	needle := `"` + field + `"`
	idx := strings.Index(raw, needle)
	if idx < 0 {
		return ""
	}
	rest := raw[idx+len(needle):]
	colon := strings.IndexByte(rest, ':')
	if colon < 0 {
		return ""
	}
	rest = strings.TrimLeft(rest[colon+1:], " \t\r\n")
	if len(rest) == 0 || rest[0] != '"' {
		return ""
	}
	var value strings.Builder
	escape := false
	for i := 1; i < len(rest); i++ {
		c := rest[i]
		if escape {
			value.WriteByte(c)
			escape = false
			continue
		}
		switch c {
		case '\\':
			escape = true
		case '"':
			return value.String()
		default:
			value.WriteByte(c)
		}
	}
	return ""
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
		Tokens int `json:"tokens"`
		ContextWindow int `json:"context_window"`
		Percent float64 `json:"percent"`
		Scope string `json:"scope"`
		Strategy string `json:"strategy"`
	}
	if json.Unmarshal(ev.Progress.Meta, &payload) != nil {
		return
	}

	agent := ev.Progress.Agent
	if agent == "" {
		agent = "coordinator"
	}

	// cập nhật agent ảnh chụp nhanh (thanh bên TUI luôn hiển thị)
	o.updateAgent(agent, func(a *agentState) {
		a.context = AgentContextSnapshot{
			Tokens: payload.Tokens,
			ContextWindow: payload.ContextWindow,
			Percent: payload.Percent,
			Scope: payload.Scope,
			Strategy: payload.Strategy,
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
		// kích hoạt nén → sự kiện dòng + nhật ký
		ctxEv := Event{Time: time.Now(), Category: "SYSTEM", Agent: agent, Summary: summary, Level: level, Depth: depth}
		o.emitEv(ctxEv)
		o.persistEvent(ctxEv)
	} else {
		// báo cáo sử dụng thông thường → chỉ nhật ký
		slogLevel := slog.LevelInfo
		if level == "warn" {
			slogLevel = slog.LevelWarn
		}
		slog.Log(context.Background(), slogLevel, summary, "module", "context", "agent", agent)
	}
}

func (o *observer) emitCallFinish(call *activeCall, category, agentName string, failed bool) {
	if call == nil {
		return
	}
	level := "success"
	if failed {
		level = "error"
	}
	finishEv := Event{
		ID: call.id,
		Time: call.start,
		FinishedAt: time.Now(),
		Failed: failed,
		Category: category,
		Agent: agentName,
		Summary: call.summary,
		Level: level,
		Depth: call.depth,
		Duration: time.Since(call.start),
	}
	o.emitEv(finishEv)
	o.persistEvent(finishEv)
}

func (o *observer) flushActiveCalls(failed bool) {
	for target, call := range o.dispatchStarts {
		o.emitCallFinish(call, "DISPATCH", target, failed)
		delete(o.dispatchStarts, target)
	}
	for agent, call := range o.toolStarts {
		o.emitCallFinish(call, "TOOL", agent, failed)
		delete(o.toolStarts, agent)
	}
	clear(o.streamExtractors)
	clear(o.streamArgPrefixes)
	clear(o.streamArgLabels)
	o.currentDispatchTarget = ""
}

func (o *observer) handleToolEnd(ev agentcore.Event) {
	agent := agentFromEvent(ev)
	// công cụ kết thúc: chuyển trạng thái về idle, nếu không thanh bên sẽ vĩnh viễn hiển thị working.
	// khi subagent kết thúc, trạng thái dispatchTarget sẽ được xóa riêng ở dưới.
	o.updateAgent(agent, func(a *agentState) {
		a.tool = ""
		a.state = "idle"
	})
	delete(o.lastThinkingByAgent, agent)

	// lấy ra ghi chép DISPATCH đang thực hiện (handleToolEnd ev.Args có thể rỗng, lấy từ currentDispatchTarget)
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
		// kết thúc phân công: đặt lại trạng thái subagent về idle (thành công/thất bại/lỗi đường dẫn đều cần dọn dẹp này)
		if dispatchTarget != "subagent" {
			o.updateAgent(dispatchTarget, func(a *agentState) {
				a.state = "idle"
				a.tool = ""
			})
		}
	}

	// lấy ra ghi chép công cụ trực tiếp coordinator (không phải subagent) đang thực hiện (hiếm, nhưng bảo đảm nhất quán)
	var toolCall *activeCall
	if ev.Tool != "subagent" {
		if call, ok := o.toolStarts[agent]; ok {
			toolCall = call
			delete(o.toolStarts, agent)
		}
	}

	// gọi thống nhất trạng thái hoàn thành (thành công/thất bại), đi qua cùng ID cập nhật dòng ban đầu
	emitFinish := func(call *activeCall, category, agentName string, failed bool) {
		o.emitCallFinish(call, category, agentName, failed)
	}
	emitDispatchFinish := func(failed bool) {
		emitFinish(dispatchCall, "DISPATCH", dispatchTarget, failed)
	}
	emitToolFinish := func(failed bool) {
		emitFinish(toolCall, "TOOL", agent, failed)
	}
	// phòng hờ: nếu khi subagent kết thúc, subagent nội bộ còn lệnh gọi TOOL chưa hoàn thành (như ensureSubagentToolStarted
	// đã phát trước sự kiện đang thực hiện, nhưng sau đó abort/context cancel khiến ProgressToolEnd không đến),
	// ở đây cưỡng bức phát finish, tránh TOOL dòng vĩnh viễn "đang thực hiện". trạng thái theo dispatch đồng bộ.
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
		// abort chủ động của người dùng phát sinh ctx-cancel: dọn dẹp trạng thái vẫn phải tiến hành (dòng dispatch / tool phải trở về trạng thái hoàn thành),
		// nhưng bỏ qua ERROR dòng độc lập + lỗi nhật ký, với đường dẫn EventError giữ nhất quán.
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
			Time: time.Now(),
			Category: "ERROR",
			Agent: agent,
			Summary: summary,
			Detail: detail,
			Kind: kind,
			Level: "error",
			Depth: depth,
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

	// subagent thành công hoàn thành -> cập nhật DISPATCH dòng ban đầu thành trạng thái hoàn thành (kèm thời gian)
	if ev.Tool == "subagent" {
		flushOrphanSubagentTool(false)
		emitDispatchFinish(false)
		return
	}

	// coordinator trực tiếpcông cụthành cônghoàn thành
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

// ensureSubagentToolStarted khi nhận diện dòng phát hiện tool_call lần đầu, đăng ký trước cho agent đó
// một lệnh gọi TOOL đang thực hiện, khiến spinner sự kiện dòng bao trùm "LLM dòng tạo tool_call
// tham số" đoạn thời gian này (thường chiếm 99% tổng thời gian lệnh gọi). args lúc này chưa đầy đủ, tạm dùng tên công cụ
// thuần làm summary; khi ProgressToolStart thật đến sẽ bổ khuyết summary kèm tham số.
func (o *observer) ensureSubagentToolStarted(agent, tool string) {
	if agent == "" || tool == "" {
		return
	}
	if _, ok := o.toolStarts[agent]; ok {
		return // đã có lệnh gọi đang thực hiện, lũy đẳng
	}
	o.resetStreamArgLabel(agent, tool)
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{
		id: id,
		start: time.Now(),
		summary: tool, // trước dùng tên công cụ thuần, khi ProgressToolStart đến có thể cập nhật thành tool(chương N)
		depth: 1,
	}
	o.emitAndLog(Event{
		ID: id,
		Time: time.Now(),
		Category: "TOOL",
		Agent: agent,
		Summary: tool,
		Level: "info",
		Depth: 1,
	})
	o.updateAgent(agent, func(a *agentState) {
		a.state = "working"
		a.tool = tool
	})
	o.emitFallbackStreamHeader(tool)
}

func (o *observer) resetStreamArgLabel(agent, tool string) {
	key := streamArgKey(agent, tool)
	delete(o.streamArgPrefixes, key)
	delete(o.streamArgLabels, key)
}

// emitFallbackStreamHeader bổ một dòng ✻ tiêu đề vào bảng dòng cho công cụ chưa cấu hình extractor.
// Ba đường dẫn đều phải gọi để bảo đảm nhất quán:
// 1. ensureSubagentToolStarted -- subagent args công cụ dòng (DeltaToolCall)
// 2. handleToolUpdate ProgressToolStart -- subagent args công cụ phi dòng
// 3. handleToolStart -- công cụ của coordinator
//
// Thiếu bất kỳ đường dẫn nào, cùng một công cụ sẽ xảy ra "writer gọi có ✻, coordinator gọi không ✻" hoặc ngược lại.
func (o *observer) emitFallbackStreamHeader(tool string) {
	if _, has := toolDisplays[tool]; has {
		return // có extractor, header do extractor tự xuất
	}
	o.streamClear()
	o.emitStreamDelta(streamHeaderFallback(tool)+"\n", false)
}

// streamHeaderFallback tạo văn bản header dòng cho công cụ chưa cấu hình extractor,
// để người dùng ngay cả với công cụ loại đọc nhẹ cũng có thể thấy "đang gọi gì".
//
// tiền tố "✻ " là đánh dấu thỏa thuận "khối agent lập lịch" -- TUI renderStreamContent thấy tiền tố
// này sẽ đi đường dẫn renderAgentBlock (biểu tượng + nhãn nổi bật + đường phân cách),
// nếu không sẽ rơi vào khối nội dung chính đường dẫn dùng màu mặc định terminal, header trông giống nội dung chính bình thường không nổi bật.
func streamHeaderFallback(tool string) string {
	label := tool
	switch tool {
	case "ask_user":
		label = "Hỏi người dùng"
	}
	return "✻ " + label
}

// streamClear thông báo TUI mở vòng streamRound mới, đồng thời đặt lại với trạng thái phân cách đoạn văn liên quan.
// logic vòng mới là "stream rỗng", nếu không extractor emit đầu tiên lần sau sẽ nhầm bổ dẫn dòng trắng trước.
//
// streamThinking phải đồng thời đặt lại: emitStreamDelta dùng streamThinking theo dõi xuyên gọi
// đoạn trước có phải suy nghĩ hay không. trong vòng mới chưa xuất nội dung nào, lần emit tiếp (thinking=false)
// không nên chèn ThinkingSep. nếu không fallback header (như ✻ đọc chương) sẽ bị \x02
// chiếm đầu trước, renderStreamContent HasPrefix("✻") thất phối, toàn bộ đoạn văn vào đường dẫn nội dung chính
// rồi lại bị ThinkingSep cắt thành đoạn suy nghĩ, màu tiêu đề bị vẽ thành màu suy nghĩ.
func (o *observer) streamClear() {
	o.emitC()
	o.streamHasContent = false
	o.streamLastByte = 0
	o.streamThinking = false
	// vòng trước subagent kết thúc trước ProgressToolEnd đã xóa, đây xóa sạch phòng ngự.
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
		Time: time.Now(),
		Category: "ERROR",
		Agent: "coordinator",
		Summary: fmt.Sprintf("%s thất bại: %s", target, truncate(errMsg, 120)),
		Detail: fullErr,
		Kind: errorKind(nil, errMsg),
		Level: "error",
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
			Name: a.name,
			State: a.state,
			Summary: a.summary,
			Tool: a.tool,
			Turn: a.turn,
			Context: a.context,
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
			return fmt.Sprintf("%s(chương %d)", tool, p.Chapter)
		}
	case "save_review":
		var p struct {
			Chapter int `json:"chapter"`
			Scope string `json:"scope"`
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
					label = fmt.Sprintf("chương %d", p.Chapter)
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
			return fmt.Sprintf("%s(chương %d)", tool, p.Chapter)
		}
	case "read_chapter":
		var p struct {
			Chapter int `json:"chapter"`
			Source string `json:"source"`
			Character string `json:"character"`
		}
		if json.Unmarshal(args, &p) == nil && p.Chapter > 0 {
			suffix := ""
			if p.Character != "" {
				suffix = "·" + p.Character + "hội thoại"
			} else if p.Source == "draft" {
				suffix = "·nháp"
			}
			return fmt.Sprintf("%s(chương %d%s)", tool, p.Chapter, suffix)
		}
	}
	return tool
}

type subagentInvocation struct {
	agent string
	task string
}

func parseSubagentResultError(result json.RawMessage) string {
	if len(result) == 0 {
		return ""
	}
	// lỗi chính: {"error": "..."} đối tượng (unknown agent / invalid model / subagent thực thi thất bại)
	var obj struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(result, &obj); err == nil && obj.Error != "" {
		return obj.Error
	}
	// tương thích agentcore SubAgentTool chuỗi ký tự lỗi trả về:
	// "Invalid parameters: ..." / "background mode requires ..." / "Too many parallel tasks ..."
	// những cái này là tham số kiểm chứng thất bại tầng tool, is_error=false nhưng nội dung là giải thích lỗi, cần nhận diện là lỗi tránh nhầm là thành công.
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
		Task string `json:"task"`
	}
	if json.Unmarshal(args, &p) == nil && p.Agent != "" {
		return subagentInvocation{agent: p.Agent, task: p.Task}
	}
	return subagentInvocation{}
}
