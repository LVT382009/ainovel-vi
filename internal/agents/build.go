package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/voocel/agentcore"
	corecontext "github.com/voocel/agentcore/context"
	"github.com/voocel/agentcore/subagent"
	"github.com/ainovel-vi/ainovel-cli/assets"
	"github.com/ainovel-vi/ainovel-cli/internal/agents/ctxpack"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/host/reminder"
	"github.com/ainovel-vi/ainovel-cli/internal/rules"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
	"github.com/ainovel-vi/ainovel-cli/internal/tools"
)

// logRulesLoaded in ra trạng thái tải quy tắc trong giai đoạn lắp ráp: thư mục quy tắc sách, nguồn thực tế đã đọc, giá trị kiểm tra số chữ đang hiệu lực.
// Tệp quy tắc đặt sai đường dẫn sẽ bị loader bỏ qua im lặng, nguồn lại không đi vào LLM (chỉ nhìn thấy qua bảng /diag), đặt sai mà không phản hồi là
// trở ngại lớn nhất khi người dùng khắc phục. Dòng log khởi động này giúp "sai đường dẫn / số chữ không ghi vào front matter" nhìn thấy ngay.
func logRulesLoaded(opts rules.LoadOptions) {
	b := rules.Merge(rules.Load(opts))
	words := "Chưa cài đặt (không kiểm tra số chữ)"
	if w := b.Structured.ChapterWords; w != nil {
		words = fmt.Sprintf("%d-%d", w.Min, w.Max)
	}
	slog.Info("Tải quy tắc",
		"Thư mục quy tắc sách", opts.ProjectRulesDir,
		"Nguồn đã tải", b.Sources,
		"Số chữ mỗi chương", words)
}

// agentToRole chuẩn hóa subagent name thành role name mà ModelSet nhận biết.
// architect_short / architect_long đều dùng chung cấu hình architect role.
// Đồng nghĩa với host.agentRoleName, vì build và host không phụ thuộc lẫn nhau nên mỗi bên giữ một bản.
func agentToRole(name string) string {
	if strings.HasPrefix(name, "architect_") {
		return "architect"
	}
	return name
}

// subagentMaxRetries đặt giới hạn retry LLM thống nhất cho tất cả SubAgentConfig và Coordinator.
// Chiến lược lùi: lũy thừa 1s/2s/4s/8s/16s (bị giới hạn bởi maxDelay), ưu tiên tuân theo Retry-After của server.
// Kết hợp ToolsAreIdempotent=true cho phép các lỗi retryable như stream-idle / 503 / nhiễu mạng ngắn
// được thử lại tại lớp subagent thay vì đẩy toàn bộ subagent về coordinator để phân phát lại.
// Quy tắc sắt dự án đảm bảo công cụ ghi dùng checkpoint+digest lũy đẳng, thử lại là an toàn.
const subagentMaxRetries = 5

// UsageRecorder là callback tùy chọn của BuildCoordinator; chữ ký giống OnMessage,
// mỗi tin nhắn agent sẽ gọi một lần, do lớp Host chịu trách nhiệm tổng hợp. nil nghĩa là không theo dõi.
type UsageRecorder func(agentName string, msg agentcore.AgentMessage)

// ApplyThinking áp dụng cường độ suy nghĩ của một vai cụ thể lên agent đang chạy (dùng khi điều chỉnh /model lúc chạy).
// coordinator → Agent.SetThinkingLevel; architect → hai subagent architect_*;
// writer/editor → subagent tương ứng. level rỗng = dùng mặc định của model/provider. Các role khác bị bỏ qua.
type ApplyThinking func(role string, level agentcore.ThinkingLevel)

// ParseThinkingLevel chuyển chuỗi cấu hình thành agentcore.ThinkingLevel.
// "" hợp lệ (= không ghi đè/thừa kế); các giá trị khác phải là một trong off/minimal/low/medium/high/xhigh,
// ngược lại trả về error (lúc khởi động hạ cấp thành rỗng và warn, lúc chạy phản hồi error cho người dùng).
func ParseThinkingLevel(s string) (agentcore.ThinkingLevel, error) {
	lv := agentcore.ThinkingLevel(strings.ToLower(strings.TrimSpace(s)))
	switch lv {
	case "", agentcore.ThinkingOff, agentcore.ThinkingMinimal, agentcore.ThinkingLow,
		agentcore.ThinkingMedium, agentcore.ThinkingHigh, agentcore.ThinkingXHigh:
		return lv, nil
	default:
		return "", fmt.Errorf("cường độ suy nghĩ không hợp lệ %q (tùy chọn: off/minimal/low/medium/high/xhigh)", s)
	}
}

// roleThinking phân tích cường độ suy nghĩ hiệu lực của một vai; giá trị không hợp lệ hạ cấp thành rỗng (không ghi đè) và warn.
func roleThinking(cfg bootstrap.Config, role string) agentcore.ThinkingLevel {
	lv, err := ParseThinkingLevel(cfg.ResolveThinking(role))
	if err != nil {
		slog.Warn("Bỏ qua cấu hình cường độ suy nghĩ không hợp lệ", "module", "agent", "role", role, "err", err)
		return ""
	}
	return lv
}

// BuildCoordinator lắp ráp Coordinator Agent và các SubAgent của nó.
// Trả về Agent, AskUserTool, WriterRestorePack, tham chiếu ContextEngine của Coordinator,
// và closure ApplyThinking — lớp Host cần gọi trực tiếp SetContextWindow +
// SetReserveTokens khi chuyển /model để liên động cửa sổ model mới (writer/architect/editor
// đi qua ContextManagerFactory tự xây lại, không cần ref; chỉ coordinator thường trú cần),
// và qua ApplyThinking liên động cường độ suy nghĩ từng vai. Lớp Host lấy luồng sự kiện qua Agent.Subscribe, không cần callback emit nữa.
func BuildCoordinator(
	cfg bootstrap.Config,
	store *store.Store,
	models *bootstrap.ModelSet,
	bundle assets.Bundle,
	recordUsage UsageRecorder,
) (*agentcore.Agent, *tools.AskUserTool, *ctxpack.WriterRestorePack, *corecontext.ContextEngine, ApplyThinking) {
	// Công cụ dùng chung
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

	// Provider failover chỉ ghi log, không thông báo cho host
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

	// ContextManager của Coordinator tạo một lần khi xây Agent, phân tích theo model khởi động.
	// Khi /model chuyển sang model có cửa sổ nhỏ hơn lúc chạy, đề xuất người dùng cấu hình context_window rõ ràng để phòng hờ.
	_, coordinatorModelName, _ := models.CurrentSelection("coordinator")
	coordinatorContextWindow, coordinatorSource := cfg.ResolveContextWindow(coordinatorModelName)
	// ContextManager của Writer do factory xây lại mỗi lần gọi, cửa sổ theo model swap động (xem factory bên dưới).
	_, writerModelName, _ := models.CurrentSelection("writer")
	writerContextWindow, writerSource := cfg.ResolveContextWindow(writerModelName)
	bootstrap.LogContextWindowChoice("coordinator", coordinatorModelName, coordinatorContextWindow, coordinatorSource)
	bootstrap.LogContextWindowChoice("writer", writerModelName, writerContextWindow, writerSource)

	// modelLookup khi ghi vào session đính kèm _meta:{provider,model} cho mỗi tin nhắn assistant,
	// giúp replay không còn phụ thuộc "ModelSet hiện tại" để suy ngược cost lịch sử, chuyển model lúc chạy cũng tính chính xác.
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
	architectThinking := roleThinking(cfg, "architect")
	architectShort := subagent.Config{
		Name:               "architect_short",
		Description:        "Nhà quy hoạch truyện ngắn: tạo cài đặt gọn và dàn ý phẳng cho truyện một tập, một xung đột, mật độ cao",
		Model:              architectModel,
		SystemPrompt:       bundle.Prompts.ArchitectShort,
		Tools:              architectTools,
		MaxTurns:           15,
		MaxRetries:         subagentMaxRetries,
		ThinkingLevel:      architectThinking,
		ToolsAreIdempotent: true,
		OnMessage:          onMsg,
		StopAfterToolResult: func(toolName string, result json.RawMessage) bool {
			r := decodeSaveFoundationResult(toolName, result)
			return r.Type == "outline" && r.FoundationReady
		},
		StopGuardFactory: architectStopGuardFactory,
	}
	architectLong := subagent.Config{
		Name:               "architect_long",
		Description:        "Nhà quy hoạch truyện dài: tạo cài đặt phân tầng và dàn ý cung truyện cho truyện loại xuất bản liên tục, có thể nâng cấp liên tục",
		Model:              architectModel,
		SystemPrompt:       bundle.Prompts.ArchitectLong,
		Tools:              architectTools,
		MaxTurns:           20,
		MaxRetries:         subagentMaxRetries,
		ThinkingLevel:      architectThinking,
		ToolsAreIdempotent: true,
		OnMessage:          onMsg,
		StopAfterToolResult: func(toolName string, result json.RawMessage) bool {
			r := decodeSaveFoundationResult(toolName, result)
			switch r.Type {
			case "update_compass", "expand_arc", "complete_book":
				return true
			default:
				return false
			}
		},
		StopGuardFactory: architectStopGuardFactory,
	}

	writerPrompt := bundle.Prompts.Writer
	if style, ok := bundle.Styles[cfg.Style]; ok {
		writerPrompt += "\n\n" + style
	}

	restore := &ctxpack.WriterRestorePack{}
	restore.Refresh(store)

	writer := subagent.Config{
		Name:               "writer",
		Description:        "Người sáng tác: tự hoàn thành ý tưởng, viết, tự duyệt và nộp một chương",
		Model:              writerModel,
		SystemPrompt:       writerPrompt,
		Tools:              writerTools,
		MaxTurns:           30,
		MaxRetries:         subagentMaxRetries,
		ThinkingLevel:      roleThinking(cfg, "writer"),
		ToolsAreIdempotent: true,
		StopAfterTools:     []string{"commit_chapter"},
		OnMessage:          onMsg,
		StopGuardFactory: func(_, _ string) agentcore.StopGuard {
			return reminder.NewWriterStopGuard(store)
		},
		ContextManagerFactory: func(model agentcore.ChatModel) agentcore.ContextManager {
			// Mỗi lần gọi subagent(writer) sẽ xây lại, đọc tên model mới nhất từ runModel hiện tại.
			// /model chuyển writer thì chương tiếp theo tự động dùng cửa sổ mới.
			window, _ := cfg.ResolveContextWindow(bootstrap.ModelName(model))
			return newContextManager(contextManagerConfig{
				Model:            model,
				ContextWindow:    window,
				ReserveTokens:    bootstrap.CompactReserveTokens(window),
				KeepRecentTokens: 20000,
				Agent:            "writer",
				ToolMicrocompact: &corecontext.ToolResultMicrocompactConfig{
					IdleThreshold: 5 * time.Minute,
				},
				ExtraStrategies: []corecontext.Strategy{
					ctxpack.NewStoreSummaryCompact(ctxpack.StoreSummaryCompactConfig{
						Store:            store,
						KeepRecentTokens: 20000,
					}),
				},
				Summary: &corecontext.FullSummaryConfig{
					PostSummaryHooks:    []corecontext.PostSummaryHook{restore.Hook()},
					SystemPrompt:        ctxpack.WriterSummarySystemPrompt,
					SummaryPrompt:       ctxpack.WriterSummaryPrompt,
					UpdateSummaryPrompt: ctxpack.WriterUpdateSummaryPrompt,
					TurnPrefixPrompt:    ctxpack.WriterTurnPrefixPrompt,
				},
			})
		},
	}

	editor := subagent.Config{
		Name:               "editor",
		Description:        "Người duyệt: đọc bản gốc, phát hiện vấn đề từ cả hai góc độ cấu trúc và thẩm mỹ",
		Model:              editorModel,
		SystemPrompt:       bundle.Prompts.Editor,
		Tools:              editorTools,
		MaxTurns:           20,
		MaxRetries:         subagentMaxRetries,
		ThinkingLevel:      roleThinking(cfg, "editor"),
		ToolsAreIdempotent: true,
		OnMessage:          onMsg,
		// Chỉ sản phẩm cuối dạng tóm tắt trúng sẽ dừng; save_review không dừng cứng nữa — StopAfterTool thoát sẽ vòng qua
		// StopGuard (agentcore loop.go), nếu save_review dừng cứng, editor "được phân phát tạo tóm tắt cung nhưng lại duyệt trước"
		// sẽ bị cắt đứt tại save_review, không tới được save_arc_summary. Việc thu dọn nhiệm vụ duyệt/tóm tắt
		// do NewEditorStopGuard nhận thức nhiệm vụ quản lý.
		StopAfterToolResult: func(toolName string, _ json.RawMessage) bool {
			return toolName == "save_arc_summary" || toolName == "save_volume_summary"
		},
		StopGuardFactory: func(_, task string) agentcore.StopGuard {
			return reminder.NewEditorStopGuard(store, task)
		},
	}

	subagentTool := subagent.New(architectShort, architectLong, writer, editor)

	coordinatorEngine := newContextManager(contextManagerConfig{
		Model:            coordinatorModel,
		ContextWindow:    coordinatorContextWindow,
		ReserveTokens:    bootstrap.CompactReserveTokens(coordinatorContextWindow),
		KeepRecentTokens: 30000,
		Agent:            "coordinator",
		CommitOnProject:  true,
	})

	agent := agentcore.NewAgent(
		agentcore.WithModel(coordinatorModel),
		agentcore.WithSystemPrompt(bundle.Prompts.Coordinator),
		agentcore.WithTools(subagentTool, contextTool, tools.NewSaveDirectiveTool(store), tools.NewReopenBookTool(store)),
		agentcore.WithMaxTurns(100_000),
		agentcore.WithOnMessage(coordinatorOnMessage),
		agentcore.WithToolsAreIdempotent(true),
		// subagent là kênh chính của quy trình; lỗi thực tế nên trả về rõ ràng cho Host, thay vì vô hiệu hóa công cụ vĩnh viễn trong một lần run.
		agentcore.WithMaxToolErrors(0),
		agentcore.WithMaxRetries(subagentMaxRetries),
		agentcore.WithContextManager(coordinatorEngine),
		agentcore.WithStopGuard(reminder.NewStopGuard(store, nil)),
		// Khi phase=complete chặn cứng việc phân phát subagent, ngăn Writer lặp vô hạn.
		agentcore.WithToolGate(completePhaseGate(store)),
	)
	// Cường độ suy nghĩ Coordinator: áp dụng kết quả phân tích vô điều kiện. Khi chưa cấu hình thì rỗng (không gửi thinking, dùng mặc định
	// của provider), nhất quán với các subagent (Config.ThinkingLevel mặc định rỗng) — tránh ghi đè mặc định ThinkingLow
	// của agentcore mà ép gửi low cho tất cả provider (kể cả GLM/Ollama bị ép bật suy nghĩ).
	agent.SetThinkingLevel(roleThinking(cfg, "coordinator"))

	// Liên động cường độ suy nghĩ từng vai lúc chạy: coordinator qua Agent, subagent qua subagentTool override.
	applyThinking := func(role string, level agentcore.ThinkingLevel) {
		switch role {
		case "coordinator":
			agent.SetThinkingLevel(level)
		case "architect":
			subagentTool.SetThinkingLevel("architect_short", level)
			subagentTool.SetThinkingLevel("architect_long", level)
		case "writer", "editor":
			subagentTool.SetThinkingLevel(role, level)
		}
	}

	return agent, askUser, restore, coordinatorEngine, applyThinking
}

// completePhaseGate trả về một ToolGate: khi phase=complete từ chối tất cả phân phát subagent.
// Ngăn Coordinator LLM vẫn gọi Writer/Architect sau khi sách hoàn thành, gây lặp vô hạn.
func completePhaseGate(st *store.Store) agentcore.ToolGate {
	return func(_ context.Context, req agentcore.GateRequest) (*agentcore.GateDecision, error) {
		if req.Call.Name != "subagent" {
			return nil, nil
		}
		// fail-open: khi Load lỗi hoặc progress rỗng thì đều cho qua, không kẹt phân phát bình thường vì lỗi đọc nhất thời.
		// Chi phí duy nhất là khi đọc lỗi đúng lúc complete thì khoá chết có thể tái diễn (xác suất rất thấp, chấp nhận được).
		progress, _ := st.Progress.Load()
		if progress != nil && progress.Phase == domain.PhaseComplete {
			return &agentcore.GateDecision{
				Allowed: false,
				Reason:  "Sách đã hoàn thành (phase=complete), không thể phân phát subagent trực tiếp. Nếu người dùng muốn sửa lại chương đã viết, hãy gọi reopen_book(chapters=[...]) mở lại sách vào trạng thái sửa (sau đó tự động phân phát writer viết lại); nếu người dùng muốn thêm cốt truyện, thông báo cần tạo dự án mới.",
			}, nil
		}
		return nil, nil
	}
}

type saveFoundationResult struct {
	Type            string `json:"type"`
	FoundationReady bool   `json:"foundation_ready"`
}

func decodeSaveFoundationResult(toolName string, result json.RawMessage) saveFoundationResult {
	if toolName != "save_foundation" {
		return saveFoundationResult{}
	}
	var r saveFoundationResult
	_ = json.Unmarshal(result, &r)
	return r
}
