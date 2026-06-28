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

// 单调递增sự kiện ID 计数器;配合时间戳生成稳定 ID.
var eventIDCounter uint64

func nextEventID() string {
	return fmt.Sprintf("e%d", atomic.AddUint64(&eventIDCounter, 1))
}

// activeCall ghi chép一次正在进行调用（TOOL / DISPATCH） ID,起点时间với summary.
// summary 在hoàn thànhsự kiện时回填进 finish Event，保证 replay（runtime queue）能还原行内容.
type activeCall struct {
	id      string
	start   time.Time
	summary string
	depth   int
}

// observer 订阅 coordinator sự kiện流并投影到 Host xuất通道.
// 它是纯观察者,không参với任何控制决策.
type observer struct {
	unsub   func()
	emitEv  func(Event)
	emitD   func(string)
	emitC   func()
	store   *storepkg.Store // 用于 runtime queue 持久化（ReplayQueue 消费）
	agents  map[string]*agentState
	agentMu sync.Mutex

	// aborting 由 Host 在 Abort()/Close() 入口置位,Start/Resume/Continue 清位.
	// 置位期间所有 context-cancel 衍生lỗisự kiệnđược抑制（既是用户期望，也避免với
	// "用户手动tạm dừng"sự kiệnlặp lại）.真实异常（非 cancel）仍照常上报.
	aborting atomic.Bool

	streamThinking        bool
	lastThinkingByAgent   map[string]string          // agent → 最近累积 thinking văn bản（用于提取增量 delta）
	dispatchStarts        map[string]*activeCall     // dispatched agent → 进行trong DISPATCH 调用
	currentDispatchTarget string                     // hiện tại正在thực thi subagent 名（handleToolEnd 时 Args 可能为空）
	toolStarts            map[string]*activeCall     // agent → 进行trong TOOL 调用
	streamExtractors      map[string]*agentExtractor // agent → hiện tạicông cụ调用 JSON tham số内容抽取器
	streamArgPrefixes     map[string]string          // agent/tool → tham số流trước缀，用于提trước识别轻量标签
	streamArgLabels       map[string]string          // agent/tool → đãtừtham số流提trước识别出展示名
	streamHasContent      bool                       // hiện tại streamRound 是否đãxuất过内容（判断是否cần段落分隔）
	streamLastByte        byte                       // 最近一次流式xuất末字节（用于精确补齐换行）
}

// agentExtractor ghi chép某个 agent hiện tại正在抽取công cụ名với抽取器实例.
// công cụ名用于检测"新công cụ调用bắt đầu了"，避免bộ đệmđược上一轮残留污染.
type agentExtractor struct {
	tool       string
	ext        *jsonFieldExtractor
	emittedAny bool // 本 extractor 是否đã经产出过内容;用于首次xuấttrước补段落分隔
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
		streamArgPrefixes:   make(map[string]string),
		streamArgLabels:     make(map[string]string),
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

// setAborting 由 Host 在 Abort/Close/Start 等生命周期切换处调用，控制
// "context canceled" 类衍生sự kiện是否cần抑制（避免với"用户手动tạm dừng"lặp lại）.
func (o *observer) setAborting(v bool) { o.aborting.Store(v) }

// isCancellationNoise 判断一个lỗi是否为 abort 引发衍生噪声.
// 仅当 Host 处于 aborting 态时trả về true 才有意义——非 abort 期间
// context.Canceled 可能反映真实问题（如bên ngoài ctx được取消），仍应上报.
func (o *observer) isCancellationNoise(err error, msg string) bool {
	if !o.aborting.Load() {
		return false
	}
	if err != nil && errors.Is(err, context.Canceled) {
		return true
	}
	return strings.Contains(strings.ToLower(msg), "context canceled")
}

// emitAndLog 用于调用类sự kiện"bắt đầu"态:发给 TUI 但khôngghi runtime queue，
// 避免 replay 时"bắt đầu一行,hoàn thành又一行"lặp lại.slog 由 host.emitEvent 统一ghi chép.
func (o *observer) emitAndLog(ev Event) {
	o.emitEv(ev)
}

// persistEvent 把sự kiệnghi runtime queue（slog 由 host.emitEvent 统一ghi chép）.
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
			prefix := fmt.Sprintf("thử lại (%d/%d): ", ev.RetryInfo.Attempt, ev.RetryInfo.MaxRetries)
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
				// 用户主动 abort 衍生 ctx-cancel lỗi;đã有"用户手动tạm dừng"sự kiện，không再lặp lại刷屏.
				o.flushActiveCalls(true)
				slog.Debug("suppressed cancel-derived error", "module", "agent", "msg", fullMsg)
				return
			}
			o.flushActiveCalls(true)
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

	// subagent 调用 → DISPATCH sự kiện（进行trong）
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
			ID:       id,
			Time:     time.Now(),
			Category: "DISPATCH",
			Agent:    agent,
			Summary:  dispatchSummary,
			Level:    "info",
		})
		return
	}

	// coordinator 自身công cụ（进行trong）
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
		// 子代理nội bộcông cụ调用（如 writer → draft_chapter）.
		// 注意:TOOL 行可能đã经在流式识别阶段được handleSubagentDelta 提trước发出.
		// 此处:若đã发 → 只cập nhật summary（args 此时完整，能显示 "tool(第N章)"）;否则正常发.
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
		// chưa提trước发过 → 正常流程
		// （非流式 tool args modelkhông会kích hoạt ensureSubagentToolStarted，
		// fallback header phải在这条đường dẫn上补一次，否则 read_chapter 这类
		// không có extractor công cụ流式面板上就没有 ✻ 头部，紧贴trước面思考一段.）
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
		// 同 ID cập nhậtsự kiện:TUI 按 ID 定位原 TOOL 行，回填 FinishedAt / Duration.
		// Summary / Depth 也带上，保证 runtime queue replay 时能还原完整行.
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
		// 如果有进行trong TOOL 行，原地标记为失败;否则独立追加 ERROR 行.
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
		// 附加 ERROR 详情行（补充lỗi信息，便于排查）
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

// handleSubagentDelta 分流 subagent văn bảnvớicông cụ调用tham số:
// - DeltaText 直接作为 markdown 流出
// - DeltaToolCall 只对đã知长内容công cụ（如 draft_chapter.content）抽取字段流出;其他công cụtham số JSON 全部丢弃
func (o *observer) handleSubagentDelta(p *agentcore.ProgressPayload) {
	if p.DeltaKind != agentcore.DeltaToolCall {
		o.emitStreamDelta(p.Delta, false)
		return
	}
	if p.Tool == "" {
		return // công cụ名chưa就绪，下一个 delta 再试
	}

	// 流式识别到công cụ名时提trước发 TOOL 进行trongsự kiện，让 spinner 覆盖整段 LLM 生成期间
	// （否则 draft_chapter 这类công cụ"进行trong"只在真实 Execute 几十毫秒里显示）.
	// 真正 ProgressToolStart 到来时识别到 toolStarts đã有ghi chép，只会补齐 summary.
	o.ensureSubagentToolStarted(p.Agent, p.Tool)
	o.updateToolCallSummaryFromDelta(p.Agent, p.Tool, p.Delta)

	cur, ok := o.streamExtractors[p.Agent]
	// 同công cụ调用 args đã闭合（顶层 } 命trong）sau，仍可能收到 trailing delta:
	// 某些 provider（deepseek-v4-flash 实测）会把单次 args 拆成多个 chunk，
	// 最末一个 chunk 在 `}` 之sau还跟着空白或lặp lại字符.此时若按"công cụ名khớp +
	// Done 即重建"xử lý，新 extractor 又会 emit 一次 ✻ header 并把尾段 token
	// 当作新 args 解析.这些 delta 是冗余尾巴，丢弃即可.
	if ok && cur.tool == p.Tool && cur.ext.Done() {
		return
	}
	// công cụ名变了或还没建过:新建.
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
			// streamClear 让 extractor  ✻ header 落在新 round 起点，配合
			// renderStreamContent  HasPrefix("✻") kiểm tra走 renderAgentBlock 高亮
			// đường dẫn;用 ensureStreamParagraphBreak 只插空行không开 round，✻ 仍会được
			// trước面 thinking/正文包住，落到 renderChapterBlock 用mặc định色画掉.
			o.streamClear()
			// streamClear 防御性清空了 streamExtractors.hiện tại cur 还要继续 Feed
			// 本công cụ调用tiếp theo delta，phải立刻把它重新登记回去;否则下一段 delta
			// 来时会新建 extractor，từ args trong段bắt đầu解析（在嵌套对象 `{` 处
			// 才进入 psBeforeKey），把 timeline_events.time / foreshadow_updates.id
			// 等当成顶层字段，TUI 上lặp lại出现 ✻ header.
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
		ID:       id,
		Time:     time.Now(),
		Category: "TOOL",
		Agent:    agent,
		Summary:  tool,
		Level:    "info",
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
		ID:       id,
		Time:     time.Now(),
		Category: "DISPATCH",
		Agent:    "coordinator",
		Summary:  "subagent",
		Level:    "info",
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
	return agent + "（" + truncate(firstLine, 30) + "）"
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
		ID:       call.id,
		Time:     call.start,
		Category: "TOOL",
		Agent:    agent,
		Summary:  summary,
		Level:    "info",
		Depth:    call.depth,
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
		ID:       call.id,
		Time:     call.start,
		Category: "DISPATCH",
		Agent:    "coordinator",
		Summary:  summary,
		Level:    "info",
		Depth:    call.depth,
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

	// cập nhật agent 快照（TUI 侧边栏始终可见）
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
	summary := fmt.Sprintf("%s 上下文 %.0f%% (%d/%d) 策略: %s", agent, payload.Percent, payload.Tokens, payload.ContextWindow, payload.Strategy)

	depth := 0
	if agent != "coordinator" {
		depth = 1
	}

	if payload.Strategy != "" {
		// kích hoạt了压缩 → sự kiện流 + nhật ký
		ctxEv := Event{Time: time.Now(), Category: "SYSTEM", Agent: agent, Summary: summary, Level: level, Depth: depth}
		o.emitEv(ctxEv)
		o.persistEvent(ctxEv)
	} else {
		// 普通使用率报告 → 仅nhật ký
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
	// công cụkết thúc:把trạng thái切回 idle，否则侧边栏会永远停在 working.
	// 子代理派遣kết thúc时 dispatchTarget trạng thái会在下方另行清除.
	o.updateAgent(agent, func(a *agentState) {
		a.tool = ""
		a.state = "idle"
	})
	delete(o.lastThinkingByAgent, agent)

	// 取出进行trong DISPATCH ghi chép（handleToolEnd  ev.Args 可能为空，từ currentDispatchTarget 取）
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
		// 派遣kết thúc:把子代理trạng thái复位为 idle（成功/失败/lỗiđường dẫn都cần此清理）
		if dispatchTarget != "subagent" {
			o.updateAgent(dispatchTarget, func(a *agentState) {
				a.state = "idle"
				a.tool = ""
			})
		}
	}

	// 取出 coordinator 直接công cụ（非 subagent）进行trongghi chép（罕见，但保证一致性）
	var toolCall *activeCall
	if ev.Tool != "subagent" {
		if call, ok := o.toolStarts[agent]; ok {
			toolCall = call
			delete(o.toolStarts, agent)
		}
	}

	// 统一调用hoàn thành态（成功/失败），通过同 ID cập nhật原行
	emitFinish := func(call *activeCall, category, agentName string, failed bool) {
		o.emitCallFinish(call, category, agentName, failed)
	}
	emitDispatchFinish := func(failed bool) {
		emitFinish(dispatchCall, "DISPATCH", dispatchTarget, failed)
	}
	emitToolFinish := func(failed bool) {
		emitFinish(toolCall, "TOOL", agent, failed)
	}
	// phòng hờ:若 subagent kết thúc时，该 subagent nội bộ还有chưahoàn thành TOOL 调用（比如 ensureSubagentToolStarted
	// 提trước发了进行trongsự kiện，但随sau abort/context cancel 让 ProgressToolEnd 没来），
	// 在这里强制发 finish，避免 TOOL 行永远"进行trong".trạng thái跟随 dispatch đồng bộ.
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
		// 用户主动 abort 衍生 ctx-cancel:trạng thái清理仍要走（dispatch / tool 行phải落回hoàn thành态），
		// 但跳过独立 ERROR 行 + lỗinhật ký，với EventError đường dẫn保持一致.
		if o.isCancellationNoise(nil, errText) {
			slog.Debug("suppressed cancel-derived tool error", "module", "agent", "tool", ev.Tool, "msg", errText)
			flushOrphanSubagentTool(true)
			emitDispatchFinish(true)
			emitToolFinish(true)
			return
		}
		summary := fmt.Sprintf("%s 失败", ev.Tool)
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

	// subagent 成功hoàn thành → cập nhật原 DISPATCH 行为hoàn thành态（带耗时）
	if ev.Tool == "subagent" {
		flushOrphanSubagentTool(false)
		emitDispatchFinish(false)
		return
	}

	// coordinator 直接công cụ成功hoàn thành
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

// ensureSubagentToolStarted 在流式识别到 tool_call 首次出现时，提trước为该 agent
// 登记一次进行trong TOOL 调用，使sự kiện流 spinner 覆盖"LLM 流式生成 tool_call
// tham số"这一段时间（通常占调用总耗时 99%）.args 此时尚không完整，暂以纯công cụ名
// 为 summary;等真正 ProgressToolStart 到来时会补齐带tham số summary.
func (o *observer) ensureSubagentToolStarted(agent, tool string) {
	if agent == "" || tool == "" {
		return
	}
	if _, ok := o.toolStarts[agent]; ok {
		return // đã有进行trong调用，幂等
	}
	o.resetStreamArgLabel(agent, tool)
	id := nextEventID()
	o.toolStarts[agent] = &activeCall{
		id:      id,
		start:   time.Now(),
		summary: tool, // 先用纯công cụ名，ProgressToolStart 到来时可能cập nhật为 tool(第N章)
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

func (o *observer) resetStreamArgLabel(agent, tool string) {
	key := streamArgKey(agent, tool)
	delete(o.streamArgPrefixes, key)
	delete(o.streamArgLabels, key)
}

// emitFallbackStreamHeader 给chưacấu hình extractor công cụ补一行 ✻ 标题到流面板.
// 三条đường dẫn都要调用以保证一致:
//  1. ensureSubagentToolStarted —— subagent 流式 tool args（DeltaToolCall）
//  2. handleToolUpdate ProgressToolStart —— subagent 非流式 tool args
//  3. handleToolStart —— coordinator 自身công cụ
//
// 缺任何一条，同一个công cụ就会"writer 调有 ✻,coordinator 调没 ✻"或反过来.
func (o *observer) emitFallbackStreamHeader(tool string) {
	if _, has := toolDisplays[tool]; has {
		return // 有 extractor，header 由 extractor 自行xuất
	}
	o.streamClear()
	o.emitStreamDelta(streamHeaderFallback(tool)+"\n", false)
}

// streamHeaderFallback 为chưacấu hình extractor công cụ生成流式 header văn bản，
// 让用户即使对轻量đọc类công cụ也能看到"在调用什么".
//
// trước缀 "✻ " 是约定"agent 调度块"标记 — TUI  renderStreamContent 见到这个
// trước缀会走 renderAgentBlock đường dẫn渲染（图标 + 高亮 label + 分隔线），
// 否则会落到正文块đường dẫn用终端mặc định色，header 看起来就是普通正文không醒目.
func streamHeaderFallback(tool string) string {
	label := tool
	switch tool {
	case "ask_user":
		label = "向用户提问"
	}
	return "✻ " + label
}

// streamClear 通知 TUI 开启新一轮 streamRound，同时重置với段落分隔相关trạng thái.
// logic上新 round 是"空 stream"，否则下一次首个 extractor emit 会误补trước导空行.
//
// streamThinking phải一并重置:emitStreamDelta 用 streamThinking 跨调用追踪
// 上一段是không是思考.新 round 内还没xuất过任何内容，下一次 emit(thinking=false)
// khôngnên再插入 ThinkingSep.否则 fallback header（如 ✻ 读chương）会được \x02
// 抢先占头，renderStreamContent  HasPrefix("✻") 失配，整段落到正文đường dẫn
// 再được ThinkingSep 切分为思考段，title 颜色được画成思考色.
func (o *observer) streamClear() {
	o.emitC()
	o.streamHasContent = false
	o.streamLastByte = 0
	o.streamThinking = false
	// 上一轮 subagent kết thúctrước ProgressToolEnd đã delete，这里防御性清空.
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
	fullErr := fmt.Sprintf("%s 失败: %s", target, errMsg)
	return &Event{
		Time:     time.Now(),
		Category: "ERROR",
		Agent:    "coordinator",
		Summary:  fmt.Sprintf("%s 失败: %s", target, truncate(errMsg, 120)),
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
			return fmt.Sprintf("%s(第%d章)", tool, p.Chapter)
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
				label = "本弧"
			case "global":
				label = "全局"
			default:
				if p.Chapter > 0 {
					label = fmt.Sprintf("第%d章", p.Chapter)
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
			return fmt.Sprintf("%s(第%d章)", tool, p.Chapter)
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
				suffix = "·" + p.Character + "hội thoại"
			} else if p.Source == "draft" {
				suffix = "·草稿"
			}
			return fmt.Sprintf("%s(第%d章%s)", tool, p.Chapter, suffix)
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
	// 主流lỗi:{"error": "..."} 对象（unknown agent / invalid model / 子代理thực thi失败）
	var obj struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(result, &obj); err == nil && obj.Error != "" {
		return obj.Error
	}
	// 兼容 agentcore SubAgentTool 裸字符串lỗitrả về:
	// "Invalid parameters: ..." / "background mode requires ..." / "Too many parallel tasks ..."
	// 这些是 tool 层tham số校验失败，is_error=false 但内容是lỗi说明，需识别为lỗi避免误判为成功.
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
