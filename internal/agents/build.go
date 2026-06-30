package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/voocel/agentcore"
	corecontext "github.com/voocel/agentcore/context"
	"github.com/voocel/agentcore/llm"
	"github.com/voocel/agentcore/subagent"
	"github.com/voocel/ainovel-cli/assets"
	"github.com/voocel/ainovel-cli/internal/agents/ctxpack"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/host/reminder"
	"github.com/voocel/ainovel-cli/internal/rules"
	"github.com/voocel/ainovel-cli/internal/store"
	"github.com/voocel/ainovel-cli/internal/tools"
)

// logRulesLoaded 在装配期inquy tắctải实况:本书quy tắcthư mục,实际读到来源,字数kiểm tra生效值.
// quy tắctệp放错đường dẫn会được loader 静默bỏ qua,来源又không进 LLM(仅 /diag 面板可见)，放错零phản hồi是
// 用户排查最大障碍.这一行khởi độngnhật ký让"đường dẫn错 / 字数没写进 front matter"一眼可见.
func logRulesLoaded(opts rules.LoadOptions) {
	b := rules.Merge(rules.Load(opts))
	words := "chưacài đặt(không做字数kiểm tra)"
	if w := b.Structured.ChapterWords; w != nil {
		words = fmt.Sprintf("%d-%d", w.Min, w.Max)
	}
	slog.Info("quy tắctải",
		"本书quy tắcthư mục", opts.ProjectRulesDir,
		"đãtải来源", b.Sources,
		"chương字数", words)
}

// agentToRole 把 subagent name 归一为 ModelSet 认得 role 名.
// architect_short / architect_long 都共用同一个 architect role cấu hình.
// 跟 host.agentRoleName 同义，因为 build với host 互khôngphụ thuộcnên各持一份.
func agentToRole(name string) string {
	if strings.HasPrefix(name, "architect_") {
		return "architect"
	}
	return name
}

// subagentMaxRetries 给所有 SubAgentConfig với Coordinator thống nhất LLM retry giới hạn trên.
// lùichiến lược:指数 1s/2s/4s/8s/16s(受 maxDelay giới hạn trênràng buộc)，ưu tiên服từ server Retry-After.
// phối hợp ToolsAreIdempotent=true 让 stream-idle / 503 / ngắnmạng抖动这类 retryable
// lỗi能在 subagent 层就近thử lại，而không是把整个 subagent 抛回 coordinator 重派发.
// dự án铁律一bảo đảm写类công cụ走 checkpoint+digest 幂等，thử lại是an toàn.
const subagentMaxRetries = 5

// UsageRecorder 是 BuildCoordinator tùy chọn用量gọi lại;kývới OnMessage nhất quán，
// 每条 agent 消息都会调一次，由 Host 层负责tổng hợp.nil 表示khôngtheo dõi.
type UsageRecorder func(agentName string, msg agentcore.AgentMessage)

// FlowBoundaryHook runs synchronously after a Coordinator tool that advances
// the durable story state succeeds. Host uses it to queue the next flow
// instruction before the Coordinator gets another LLM turn.
type FlowBoundaryHook func(toolName string)

// ApplyThinking 把某cụ thểnhân vật思考强度应用到 live agent(đang chạy时 /model điều chỉnh用).
// coordinator → Agent.SetThinkingLevel;architect → 两个 architect_* 子đại diện;
// writer/editor → 对应子đại diện.空 level = 沿用model/provider mặc định.其它 role 名phớt lờ.
type ApplyThinking func(role string, level agentcore.ThinkingLevel)

// ParseThinkingLevel 把cấu hìnhchuỗi ký tự转 agentcore.ThinkingLevel.
// "" hợp pháp(= không覆盖/kế thừa);còn lại须是 off/minimal/low/medium/high/xhigh/max 之一，
// 否则trả về error(khởi động时hạ cấp当空并 warn，đang chạy时把 error 回显给用户).
func ParseThinkingLevel(s string) (agentcore.ThinkingLevel, error) {
	lv := agentcore.NormalizeThinkingLevel(agentcore.ThinkingLevel(s))
	switch lv {
	case "", agentcore.ThinkingOff, agentcore.ThinkingMinimal, agentcore.ThinkingLow,
		agentcore.ThinkingMedium, agentcore.ThinkingHigh, agentcore.ThinkingXHigh,
		agentcore.ThinkingMax:
		return lv, nil
	default:
		return "", fmt.Errorf("không có效思考强度 %q(tùy chọn:off/minimal/low/medium/high/xhigh/max)", s)
	}
}

func ResolveThinkingForModel(model agentcore.ChatModel, level agentcore.ThinkingLevel) (agentcore.ThinkingLevel, bool) {
	return llm.ThinkingPolicyFor(model).Resolve(level)
}

func AvailableThinkingForModel(model agentcore.ChatModel) []agentcore.ThinkingLevel {
	return llm.ThinkingPolicyFor(model).Available
}

// roleThinking phân tích某nhân vật生效思考强度;bất hợp pháp值hạ cấp为空(không覆盖)并 warn.
func roleThinking(cfg bootstrap.Config, role string) agentcore.ThinkingLevel {
	lv, err := ParseThinkingLevel(cfg.ResolveThinking(role))
	if err != nil {
		slog.Warn("phớt lờkhông có效思考强度cấu hình", "module", "agent", "role", role, "err", err)
		return ""
	}
	return lv
}

func resolvedRoleThinking(model agentcore.ChatModel, cfg bootstrap.Config, role string) agentcore.ThinkingLevel {
	resolved, _ := ResolveThinkingForModel(model, roleThinking(cfg, role))
	return resolved
}

// BuildCoordinator 组装 Coordinator Agent 及其 SubAgent.
// trả về Agent,AskUserTool,WriterRestorePack,Coordinator ContextEngine tham chiếu，
// 以及 ApplyThinking 闭包 — — Host 层 /model chuyển时cầntrực tiếp调 SetContextWindow +
// SetReserveTokens 联动新model窗口(writer/architect/editor 走 ContextManagerFactory
// tự động重建，khôngcần ref;只有常驻 coordinator cần)，并đi qua ApplyThinking 联动各nhân vật
// 思考强度.Host 层đi qua Agent.Subscribe lấysự kiện流,không再cần emit gọi lại.
func BuildCoordinator(
	cfg bootstrap.Config,
	store *store.Store,
	models *bootstrap.ModelSet,
	bundle assets.Bundle,
	recordUsage UsageRecorder,
	onFlowBoundary FlowBoundaryHook,
) (*agentcore.Agent, *tools.AskUserTool, *ctxpack.WriterRestorePack, *corecontext.ContextEngine, ApplyThinking) {
	// 共享công cụ
	rulesOpts := rules.DefaultOptions(bundle.RulesFS)
	logRulesLoaded(rulesOpts)
	contextTool := tools.NewContextTool(store, bundle.References, cfg.Style, rulesOpts)
	readChapter := tools.NewReadChapterTool(store)
	askUser := tools.NewAskUserTool()

	architectTools := []agentcore.Tool{
		contextTool,
		tools.NewSaveFoundationTool(store),
	}
	writerTools := []agentcore.Tool{
		contextTool,
		readChapter,
		tools.NewPlanChapterTool(store),
		tools.NewDraftChapterTool(store),
		tools.NewEditChapterTool(store),
		tools.NewCheckConsistencyTool(store),
		tools.NewCommitChapterTool(store).WithRules(rulesOpts),
	}
	editorTools := []agentcore.Tool{
		contextTool,
		readChapter,
		tools.NewSaveReviewTool(store),
		tools.NewSaveArcSummaryTool(store),
		tools.NewSaveVolumeSummaryTool(store),
	}

	// Provider failover 只记nhật ký,khôngthông báo宿主
	reportFailover := func(ev bootstrap.FailoverEvent) {
		slog.Warn("provider chuyển",
			"module", "agent",
			"role", ev.Role,
			"reason", ev.Reason,
			"from", fmt.Sprintf("%s/%s", ev.FromProvider, ev.FromModel),
			"to", fmt.Sprintf("%s/%s", ev.ToProvider, ev.ToModel),
			"err", ev.Err,
		)
	}

	architectModel := models.ForRoleWithFailover("architect", reportFailover)
	writerModel := models.ForRoleWithFailover("writer", reportFailover)
	editorModel := models.ForRoleWithFailover("editor", reportFailover)
	coordinatorModel := models.ForRoleWithFailover("coordinator", reportFailover)

	// Coordinator ContextManager 在 Agent 构造时一次性tạo，按khởi độngmodelphân tích.
	// đang chạytrong /model chuyển到更小窗口model时，đề nghị用户rõcấu hình context_window phòng hờ.
	_, coordinatorModelName, _ := models.CurrentSelection("coordinator")
	coordinatorContextWindow, coordinatorSource := cfg.ResolveContextWindow(coordinatorModelName)
	// Writer ContextManager 由工厂每次调用重建，窗口随model swap động跟随(见下方工厂).
	_, writerModelName, _ := models.CurrentSelection("writer")
	writerContextWindow, writerSource := cfg.ResolveContextWindow(writerModelName)
	bootstrap.LogContextWindowChoice("coordinator", coordinatorModelName, coordinatorContextWindow, coordinatorSource)
	bootstrap.LogContextWindowChoice("writer", writerModelName, writerContextWindow, writerSource)

	// modelLookup ghi session 时给每条 assistant 消息附 _meta:{provider,model}，
	// 让 replay không再phụ thuộc"hiện tại ModelSet"来反推lịch sử cost，đang chạytrongchuyểnmodel也能chính xác算.
	modelLookup := func(agentName string) (string, string) {
		role := agentToRole(agentName)
		provider, name, _ := models.CurrentSelection(role)
		return provider, name
	}
	baseOnMsg := store.Sessions.SubAgentLogger(modelLookup)
	onMsg := func(agentName, task string, msg agentcore.AgentMessage) {
		baseOnMsg(agentName, task, msg)
		if recordUsage != nil {
			recordUsage(agentName, msg)
		}
	}
	baseCoordinatorLog := store.Sessions.CoordinatorLogger(modelLookup)
	coordinatorOnMessage := func(msg agentcore.AgentMessage) {
		baseCoordinatorLog(msg)
		if recordUsage != nil {
			recordUsage("coordinator", msg)
		}
	}

	architectStopGuardFactory := func(_, _ string) agentcore.StopGuard {
		return reminder.NewArchitectStopGuard(store)
	}
	architectThinking, _ := ResolveThinkingForModel(architectModel, roleThinking(cfg, "architect"))
	architectShort := subagent.Config{
		Name: "architect_short",
		Description: "短篇规划师:为单tập,单xung đột,高密度nên事tạo紧凑设定với扁平đại cương",
		Model: architectModel,
		SystemPrompt: bundle.Prompts.ArchitectShort,
		Tools: architectTools,
		MaxTurns: 15,
		MaxRetries: subagentMaxRetries,
		ThinkingLevel: architectThinking,
		ToolsAreIdempotent: true,
		OnMessage: onMsg,
		StopAfterToolResult: func(toolName string, result json.RawMessage) bool {
			r := decodeSaveFoundationResult(toolName, result)
			return r.Type == "outline" && r.FoundationReady
		},
		StopGuardFactory: architectStopGuardFactory,
	}
	architectLong := subagent.Config{
		Name: "architect_long",
		Description: "长篇规划师:为连载型,可liên tụcnâng cấpnên事tạo分层设定vớitậpchuỗiđại cương",
		Model: architectModel,
		SystemPrompt: bundle.Prompts.ArchitectLong,
		Tools: architectTools,
		MaxTurns: 20,
		MaxRetries: subagentMaxRetries,
		ThinkingLevel: architectThinking,
		ToolsAreIdempotent: true,
		OnMessage: onMsg,
		StopAfterToolResult: architectLongShouldStopAfterToolResult,
		StopGuardFactory: architectStopGuardFactory,
	}

	writerPrompt := bundle.Prompts.Writer
	if style, ok := bundle.Styles[cfg.Style]; ok {
		writerPrompt += "\n\n" + style
	}

	restore := &ctxpack.WriterRestorePack{}
	restore.Refresh(store)

	writer := subagent.Config{
		Name: "writer",
		Description: "创tác giả:自主hoàn thành一章xây dựng,写作,自审和nộp",
		Model: writerModel,
		SystemPrompt: writerPrompt,
		Tools: writerTools,
		MaxTurns: 30,
		MaxRetries: subagentMaxRetries,
		ThinkingLevel: resolvedRoleThinking(writerModel, cfg, "writer"),
		ToolsAreIdempotent: true,
		StopAfterTools: []string{"commit_chapter"},
		OnMessage: onMsg,
		StopGuardFactory: func(_, _ string) agentcore.StopGuard {
			return reminder.NewWriterStopGuard(store)
		},
		ContextManagerFactory: func(model agentcore.ChatModel) agentcore.ContextManager {
			// 每次 subagent(writer) 调用都会重建，từhiện tại runModel đọcmới nhấtmodel名.
			// /model chuyển writer sau下一章tự động用新窗口.
			window, _ := cfg.ResolveContextWindow(bootstrap.ModelName(model))
			return newContextManager(contextManagerConfig{
				Model: model,
				ContextWindow: window,
				ReserveTokens: bootstrap.CompactReserveTokens(window),
				KeepRecentTokens: 20000,
				Agent: "writer",
				ToolMicrocompact: &corecontext.ToolResultMicrocompactConfig{
					IdleThreshold: 5 * time.Minute,
				},
				ExtraStrategies: []corecontext.Strategy{
					ctxpack.NewStoreSummaryCompact(ctxpack.StoreSummaryCompactConfig{
						Store: store,
						KeepRecentTokens: 20000,
					}),
				},
				Summary: &corecontext.FullSummaryConfig{
					PostSummaryHooks: []corecontext.PostSummaryHook{restore.Hook()},
					SystemPrompt: ctxpack.WriterSummarySystemPrompt,
					SummaryPrompt: ctxpack.WriterSummaryPrompt,
					UpdateSummaryPrompt: ctxpack.WriterUpdateSummaryPrompt,
					TurnPrefixPrompt: ctxpack.WriterTurnPrefixPrompt,
				},
			})
		},
	}

	editor := subagent.Config{
		Name: "editor",
		Description: "xem xét者:阅读原文，từcấu trúc和审美两个层面khám phá问题",
		Model: editorModel,
		SystemPrompt: bundle.Prompts.Editor,
		Tools: editorTools,
		MaxTurns: 20,
		MaxRetries: subagentMaxRetries,
		ThinkingLevel: resolvedRoleThinking(editorModel, cfg, "editor"),
		ToolsAreIdempotent: true,
		OnMessage: onMsg,
		// 仅tóm tắt类终态产物命trong即停;save_review không再硬停 — — StopAfterTool thoát会绕过
		// StopGuard(agentcore loop.go)，若 save_review 硬停，"được派tạochuỗitóm tắt却先xem lại"
		// editor 会在 save_review 处được砍断,够không到 save_arc_summary.评审/tóm tắtnhiệm vụ
		// 收尾改由nhiệm vụ感知 NewEditorStopGuard 把关.
		StopAfterToolResult: func(toolName string, _ json.RawMessage) bool {
			return toolName == "save_arc_summary" || toolName == "save_volume_summary"
		},
		StopGuardFactory: func(_, task string) agentcore.StopGuard {
			return reminder.NewEditorStopGuard(store, task)
		},
	}

	subagentTool := subagent.New(architectShort, architectLong, writer, editor)

	coordinatorEngine := newContextManager(contextManagerConfig{
		Model: coordinatorModel,
		ContextWindow: coordinatorContextWindow,
		ReserveTokens: bootstrap.CompactReserveTokens(coordinatorContextWindow),
		KeepRecentTokens: 30000,
		Agent: "coordinator",
		CommitOnProject: true,
	})

	agent := agentcore.NewAgent(
		agentcore.WithModel(coordinatorModel),
		agentcore.WithSystemPrompt(bundle.Prompts.Coordinator),
		agentcore.WithTools(subagentTool, contextTool, tools.NewSaveDirectiveTool(store), tools.NewReopenBookTool(store)),
		agentcore.WithMaxTurns(100_000),
		agentcore.WithOnMessage(coordinatorOnMessage),
		agentcore.WithToolsAreIdempotent(true),
		// subagent 是quy trình主通道;thậtlỗi应rõtrả về给 Host，而không是在单次 run 内vĩnh viễn禁用công cụ.
		agentcore.WithMaxToolErrors(0),
		agentcore.WithMaxRetries(subagentMaxRetries),
		agentcore.WithContextManager(coordinatorEngine),
		agentcore.WithStopGuard(reminder.NewStopGuard(store, nil)),
		agentcore.WithMiddlewares(flowBoundaryMiddleware(onFlowBoundary)),
		// phase=complete 时硬chặn subagent 派发，防止 Writer 死vòng lặp.
		agentcore.WithToolGate(combineToolGates(
			completePhaseGate(store),
			writerExpandedChapterGate(store),
		)),
	)
	// Coordinator 思考强度:không cóđiều kiện应用phân tíchkết quả.chưacấu hình时为空(không发 thinking，用 provider
	// mặc định)，với各子đại diện(Config.ThinkingLevel mặc định空)nhất quán — — 避免覆盖 agentcore mặc định
	// ThinkingLow 而对所有 provider cưỡng bức发 low(含会đượccưỡng bức开思考 GLM/Ollama).
	coordinatorThinking, _ := ResolveThinkingForModel(models.ForRole("coordinator"), roleThinking(cfg, "coordinator"))
	agent.SetThinkingLevel(coordinatorThinking)

	// đang chạy时联动各nhân vật思考强度:coordinator 走 Agent，子đại diện走 subagentTool override.
	applyThinking := func(role string, level agentcore.ThinkingLevel) {
		switch role {
		case "coordinator":
			level, _ = ResolveThinkingForModel(models.ForRole("coordinator"), level)
			agent.SetThinkingLevel(level)
		case "architect":
			level, _ = ResolveThinkingForModel(models.ForRole("architect"), level)
			subagentTool.SetThinkingLevel("architect_short", level)
			subagentTool.SetThinkingLevel("architect_long", level)
		case "writer", "editor":
			level, _ = ResolveThinkingForModel(models.ForRole(role), level)
			subagentTool.SetThinkingLevel(role, level)
		}
	}

	return agent, askUser, restore, coordinatorEngine, applyThinking
}

func flowBoundaryMiddleware(onBoundary FlowBoundaryHook) agentcore.ToolMiddleware {
	return func(ctx context.Context, call agentcore.ToolCall, next agentcore.ToolExecuteFunc) (json.RawMessage, error) {
		out, err := next(ctx, call.Args)
		if err == nil && onBoundary != nil && isFlowBoundaryTool(call.Name) {
			onBoundary(call.Name)
		}
		return out, err
	}
}

func isFlowBoundaryTool(name string) bool {
	return name == "subagent" || name == "reopen_book"
}

// completePhaseGate trả về一个 ToolGate:phase=complete 时từ chối所有 subagent 派发.
// 防止 Coordinator LLM 在书hoàn thànhsau仍调用 Writer/Architect 导致死vòng lặp.
func completePhaseGate(st *store.Store) agentcore.ToolGate {
	return func(_ context.Context, req agentcore.GateRequest) (*agentcore.GateDecision, error) {
		if req.Call.Name != "subagent" {
			return nil, nil
		}
		// fail-open:Load 出错或 progress 为空时一律放行，không因瞬时读lỗi卡死正常派发.
		// 唯一cái giá是 complete 期恰逢读thất bại时khóa chết可能复现(概率极低，可接受).
		progress, _ := st.Progress.Load()
		if progress != nil && progress.Phase == domain.PhaseComplete {
			return &agentcore.GateDecision{
				Allowed: false,
				Reason: "全书đãhoàn thành(phase=complete)，không能trực tiếp派子đại diện.若用户要返工đã写chương，请先调用 reopen_book(chapters=[...]) 把书重新mởvào返工态(之sau会tự động派 writer 重写);若用户要新增kịch bản，告知需新建dự án.",
			}, nil
		}
		return nil, nil
	}
}

func combineToolGates(gates ...agentcore.ToolGate) agentcore.ToolGate {
	return func(ctx context.Context, req agentcore.GateRequest) (*agentcore.GateDecision, error) {
		for _, gate := range gates {
			if gate == nil {
				continue
			}
			decision, err := gate(ctx, req)
			if err != nil {
				return nil, err
			}
			if decision != nil && !decision.Allowed {
				return decision, nil
			}
		}
		return nil, nil
	}
}

func writerExpandedChapterGate(st *store.Store) agentcore.ToolGate {
	return func(_ context.Context, req agentcore.GateRequest) (*agentcore.GateDecision, error) {
		if req.Call.Name != "subagent" {
			return nil, nil
		}
		var args struct {
			Agent string `json:"agent"`
			Task string `json:"task"`
		}
		if err := json.Unmarshal(req.Call.Args, &args); err != nil || args.Agent != "writer" {
			return nil, nil
		}
		chapter := chapterFromTask(args.Task)
		if chapter <= 0 {
			chapter = writerFallbackChapter(st)
		}
		if chapter <= 0 {
			return nil, nil
		}
		if err := tools.EnsureChapterExpanded(st, chapter); err != nil {
			return &agentcore.GateDecision{
				Allowed: false,
				Reason: err.Error() + ".请改派 architect_long，调用 save_foundation(type=expand_arc) mở下一chuỗi，或 type=append_volume thêm vào并mở下一tậpsau再派 writer.",
			}, nil
		}
		return nil, nil
	}
}

func writerFallbackChapter(st *store.Store) int {
	if st == nil {
		return 0
	}
	progress, err := st.Progress.Load()
	if err != nil || progress == nil {
		return 0
	}
	if len(progress.PendingRewrites) > 0 {
		return progress.PendingRewrites[0]
	}
	return progress.NextChapter()
}

var chapterTaskRe = regexp.MustCompile(`第\s*(\d+)\s*章`)

func chapterFromTask(task string) int {
	m := chapterTaskRe.FindStringSubmatch(task)
	if len(m) < 2 {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

type saveFoundationResult struct {
	Type string `json:"type"`
	FoundationReady bool `json:"foundation_ready"`
}

func decodeSaveFoundationResult(toolName string, result json.RawMessage) saveFoundationResult {
	if toolName != "save_foundation" {
		return saveFoundationResult{}
	}
	var r saveFoundationResult
	_ = json.Unmarshal(result, &r)
	return r
}

func architectLongShouldStopAfterToolResult(toolName string, result json.RawMessage) bool {
	r := decodeSaveFoundationResult(toolName, result)
	switch r.Type {
	case "expand_arc", "complete_book":
		return true
	default:
		return false
	}
}
