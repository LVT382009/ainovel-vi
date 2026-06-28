package host

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/models"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// recentSampleCap 是滑动窗大小:只保留每个 role 最近 N 次调用 (cacheRead, input)
// 样本，用于在左栏对比"累计 vs 近 N 次"命trong率，识别"trước期拖累"vs"稳态低命trong".
const recentSampleCap = 10

// UsageTracker 累计整个会话所有 agent  LLM nhập/xuất token với美元成本.
//
// 工作机制:
//   - 每次 agent  OnMessage 回调kích hoạt时调用 Record(agentName, msg)
//   - agentName ánh xạ到 role（architect_* 归一为 architect），查 ModelSet hiện tại该 role 绑定model
//   - 用 models.DefaultRegistry 查model价格，按非bộ đệmnhập/xuất/bộ đệm读/bộ đệm写四项累乘
//   - 注册表không có此model时，退回 msg.Usage.Cost.Total（provider 自带，可能为 0）
//   - model热切换（/model）tiếp theo消息自动按新model算价，旧消息保留旧成本
//
// 同时维护 per-role 维度（writer/editor/architect/coordinator）:
//   - 累计命trongdữ liệu → 整体优化效果
//   - 滑动窗最近 N 次 → 区分trước期拖累 vs 稳态低命trong
//   - CacheCapable 标记 → 区分"chưa启用"和"真 0% 命trong"
//
// 线程an toàn.
type UsageTracker struct {
	mu       sync.Mutex
	overall  agentTotals
	perAgent map[string]*agentTotals // key 为 agentRoleName 归一sau role 名
	perModel map[string]*agentTotals // key 为 provider/model;provider chưa知时退化为 model
	modelSet *bootstrap.ModelSet
	store    *storepkg.Store // 可为 nil（测试cảnh），nil 时所有持久化phương thức静默 noop

	// missingAssistantUsage 累计"收到 assistant 消息但 Usage 为 nil"次数.
	// 实测下来主要发生在自建 OpenAI 兼容 backend 没在 streaming 末尾按 OpenAI
	// stream_options.include_usage 协议发那条 final usage chunk 时——partial.Usage
	// 始终为 nil，所有累计字段全部停在 0.计数器让 UI 能直接告诉用户"是上游không返
	// usage không是这边坏了"，而không是死磕bộ đệm面板代码.
	missingAssistantUsage int
	loggedMissingUsage    bool // 整个会话只 warn 一次，避免 tui.log được刷屏

	// saveCh 由 Record 在累加sau非chặnkích hoạt;autoSaveLoop 监听并按 debounce ghi xuống.
	// buffered=1:连续多次 Record 折叠为一次ghi xuốngtín hiệu;满了直接丢，下个 tick 一并写.
	saveCh chan struct{}

	// onCost 在每次记账sau于锁外携带最新累计成本调用（BudgetSentinel 越线检测）.
	// phải在đồng thời Record bắt đầutrước通过 SetOnCost 设置，之sau只读.
	onCost func(total float64)

	// onMissingUsage 在首次发现"assistant 消息không có Usage"时调用一次（với slog warn
	// 同时机）.预算启用时这意味着计费盲区——成本恒 0,预算永khôngkích hoạt，phải喊人.
	onMissingUsage func()
}

// usageSample 是单次 OnMessage 命trong样本，仅ghi chép命trong率分子分母.
type usageSample struct {
	CacheRead int
	Input     int
}

// agentTotals 是一个 agent 累计计数.
//   - Saved 是按hiện tại命trongdữ liệu反算"如果按非bộ đệm价计费"差额
//   - CacheCapable 仅在该 role 至少经过一次"đã知支持 cache model"调用sau置 true
//   - samples 是定长 ring buffer，trước recentSampleCap 次直接追加，之sau按 sampleIdx 轮转
type agentTotals struct {
	Input        int
	Output       int
	CacheRead    int
	CacheWrite   int
	Cost         float64
	Saved        float64
	CacheCapable bool
	samples      []usageSample
	sampleIdx    int
}

func NewUsageTracker(set *bootstrap.ModelSet, store *storepkg.Store) *UsageTracker {
	return &UsageTracker{
		modelSet: set,
		store:    store,
		perAgent: make(map[string]*agentTotals, 4),
		perModel: make(map[string]*agentTotals, 4),
		saveCh:   make(chan struct{}, 1),
	}
}

// Record 把一条 agent 消息分发到累加 / 诊断两条đường dẫn.
//
// 累加只看 Usage 是否存在——"哪条消息带 Usage" 是 agentcore/litellm adapter
// 装配细节（上游协议把 usage 放在响应顶层），chưa来装配规则变了也không用动这里.
// 诊断要求 Role=Assistant 且 Content 非空，避免 AbortMsg / 异常khôi phục / tool /
// user 消息污染 missingAssistantUsage 计数.
func (t *UsageTracker) Record(agentName string, msg agentcore.AgentMessage) {
	if t == nil {
		return
	}
	m, ok := msg.(agentcore.Message)
	if !ok {
		return
	}
	if m.Usage == nil {
		if m.Role == agentcore.RoleAssistant && len(m.Content) > 0 {
			t.flagMissingUsage(agentName)
		}
		return
	}
	role := agentRoleName(agentName)
	provider, modelName := usageActualModel(m.Usage)
	t.accumulate(role, provider, modelName, *m.Usage)
}

func usageActualModel(u *agentcore.Usage) (provider, modelName string) {
	if u == nil {
		return "", ""
	}
	return strings.TrimSpace(u.Provider), strings.TrimSpace(u.Model)
}

// flagMissingUsage 累计一次"看似真 LLM 响应却没拿到 usage"sự kiện，整会话只打一次
// warn nhật ký避免 tui.log được刷屏.
func (t *UsageTracker) flagMissingUsage(agentName string) {
	t.mu.Lock()
	t.missingAssistantUsage++
	shouldLog := !t.loggedMissingUsage
	t.loggedMissingUsage = true
	t.mu.Unlock()
	if shouldLog {
		slog.Warn("LLM 响应chưa携带 usage dữ liệu，bộ đệm/成本面板sẽkhông có累计——通常是上游 streaming chưa按 OpenAI include_usage 协议发 final usage chunk",
			"module", "usage", "agent", agentName)
		if t.onMissingUsage != nil {
			t.onMissingUsage()
		}
	}
	t.notifyDirty()
}

// SetOnMissingUsage 注册"首次发现 usage 缺失"一次性回调.
// phải在 Host 构造期,đồng thời Record bắt đầutrước调用一次.
func (t *UsageTracker) SetOnMissingUsage(cb func()) {
	if t == nil {
		return
	}
	t.onMissingUsage = cb
}

// notifyDirty 非chặnkích hoạt一次ghi xuốngtín hiệu，由 autoSaveLoop 按 debounce 实际ghi.
// tín hiệu通道 buffered=1:连续多次 Record 折叠成一次lưu请求即可.
func (t *UsageTracker) notifyDirty() {
	if t == nil || t.saveCh == nil {
		return
	}
	select {
	case t.saveCh <- struct{}{}:
	default:
	}
}

// accumulate 把一条带 Usage 消息累计到 overall / per-role / per-model 三份计数.
// provider/model 为空表示"用hiện tại ModelSet 拿 role 对应model"（实时đường dẫn）;非空表示
// "强制按指定model算价"（replay đường dẫn用 session jsonl 里 _meta）.
// resolveCost 在锁外thực thi（它只读 modelSet/Registry），锁内只做加法.
func (t *UsageTracker) accumulate(role, provider, modelName string, u agentcore.Usage) {
	provider, modelName = t.effectiveModel(role, provider, modelName)
	cost, saved, capable := t.resolveCost(modelName, u)

	t.mu.Lock()
	addUsage(&t.overall, u, cost, saved, capable)

	per := t.perAgent[role]
	if per == nil {
		per = &agentTotals{}
		t.perAgent[role] = per
	}
	addUsage(per, u, cost, saved, capable)

	if key := modelUsageKey(provider, modelName); key != "" {
		perModel := t.perModel[key]
		if perModel == nil {
			perModel = &agentTotals{}
			t.perModel[key] = perModel
		}
		addUsage(perModel, u, cost, saved, capable)
	}
	total := t.overall.Cost
	t.mu.Unlock()

	t.notifyDirty()
	if t.onCost != nil {
		t.onCost(total)
	}
}

// SetOnCost 注册记账回调（携带最新累计成本，锁外调用）.
// phải在 Host 构造期,đồng thời Record bắt đầutrước调用一次.
func (t *UsageTracker) SetOnCost(cb func(total float64)) {
	if t == nil {
		return
	}
	t.onCost = cb
}

func (t *UsageTracker) effectiveModel(role, provider, modelName string) (string, string) {
	provider = strings.TrimSpace(provider)
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		if t != nil && t.modelSet != nil {
			p, m, _ := t.modelSet.CurrentSelection(role)
			return p, m
		}
		return "", ""
	}
	if provider == "" && t != nil && t.modelSet != nil {
		p, m, _ := t.modelSet.CurrentSelection(role)
		if m == modelName {
			provider = p
		}
	}
	return provider, modelName
}

func modelUsageKey(provider, modelName string) string {
	provider = strings.TrimSpace(provider)
	modelName = strings.TrimSpace(modelName)
	switch {
	case modelName == "":
		return ""
	case provider == "":
		return modelName
	default:
		return provider + "/" + modelName
	}
}

// addUsage 把单次调用 token với成本叠加到一份 totals 上.
// phải在持有 UsageTracker.mu 情况下调用.
//
// CacheCapable 优先用"事实"判定:只要见过 CacheRead 或 CacheWrite > 0，就证明
// 上游确实做了 prompt caching.注册表 CacheReadCostPer1M 仅作 fallback，
// 因为自建 backend model（mimo-v2.5-pro / 国内代理等）通常không在 BerriAI/litellm
// pricing 索引里，但实际 Usage 里完全有 cache dữ liệu，UI không该误判为"chưa启用".
func addUsage(t *agentTotals, u agentcore.Usage, cost, saved float64, capable bool) {
	t.Input += u.Input
	t.Output += u.Output
	t.CacheRead += u.CacheRead
	t.CacheWrite += u.CacheWrite
	t.Cost += cost
	t.Saved += saved
	if capable || u.CacheRead > 0 || u.CacheWrite > 0 {
		t.CacheCapable = true
	}
	pushSample(t, u.CacheRead, u.Input)
}

// pushSample 向 ring buffer 推一个样本.trước recentSampleCap 次纯 append，之sau轮转覆盖.
func pushSample(t *agentTotals, cacheRead, input int) {
	s := usageSample{CacheRead: cacheRead, Input: input}
	if len(t.samples) < recentSampleCap {
		t.samples = append(t.samples, s)
		return
	}
	t.samples[t.sampleIdx] = s
	t.sampleIdx = (t.sampleIdx + 1) % recentSampleCap
}

// recentSums trả về滑动窗内 cacheRead 和 input 总和，作为"近 N 次命trong率"分子分母.
// 用 sum/sum 而非"单次比率平均"以避免小样本（input=几百 token）放大噪声.
func recentSums(t *agentTotals) (cacheRead, input int) {
	for _, s := range t.samples {
		cacheRead += s.CacheRead
		input += s.Input
	}
	return cacheRead, input
}

// Totals trả về累计总量快照.
func (t *UsageTracker) Totals() (cost float64, input, output, cacheRead, cacheWrite int) {
	if t == nil {
		return 0, 0, 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Cost, t.overall.Input, t.overall.Output, t.overall.CacheRead, t.overall.CacheWrite
}

// SavedUSD trả về因bộ đệm命trong节省累计美元数.
func (t *UsageTracker) SavedUSD() float64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Saved
}

// OverallRecent trả về滑动窗内（≤ recentSampleCap 次） cacheRead 总和,input 总和,样本数.
func (t *UsageTracker) OverallRecent() (cacheRead, input, samples int) {
	if t == nil {
		return 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r, in := recentSums(&t.overall)
	return r, in, len(t.overall.samples)
}

// OverallCacheCapable 整体是否至少经过一次đã知支持 cache model.
func (t *UsageTracker) OverallCacheCapable() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.CacheCapable
}

// MissingAssistantUsage trả về累计"收到 assistant 消息但 Usage 为 nil"次数.
// 大于 0 通常意味着上游 streaming 没发 OpenAI  final usage chunk，
// UI 据此显示gợi ý而非误以为bộ đệm模块本身坏了.
func (t *UsageTracker) MissingAssistantUsage() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.missingAssistantUsage
}

// ── 持久化 ──

// Snapshot 拷贝hiện tại累计trạng thái为可序列化 domain.UsageState.
// 滑动窗 samples không进 snapshot——它是短期诊断窗口，跨进程意义không大.
func (t *UsageTracker) Snapshot() domain.UsageState {
	if t == nil {
		return domain.UsageState{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state := domain.UsageState{
		Schema:       domain.UsageSchemaVersion,
		UpdatedAt:    time.Now(),
		Overall:      totalsSnapshot(&t.overall),
		PerAgent:     make(map[string]domain.AgentUsageTotals, len(t.perAgent)),
		PerModel:     make(map[string]domain.AgentUsageTotals, len(t.perModel)),
		MissingUsage: t.missingAssistantUsage,
	}
	for role, v := range t.perAgent {
		state.PerAgent[role] = totalsSnapshot(v)
	}
	for model, v := range t.perModel {
		state.PerModel[model] = totalsSnapshot(v)
	}
	return state
}

// LoadFromStore từ store.Usage đọc持久化快照并回填到内存.trả về true 表示
// 成功tải到了一份非空（schema khớp）trạng thái;false 表示không cótệp或không可用，调用方
// 应继续走 session replay 一次性回填.
func (t *UsageTracker) LoadFromStore() (bool, error) {
	if t == nil || t.store == nil {
		return false, nil
	}
	state, err := t.store.Usage.Load()
	if err != nil {
		return false, err
	}
	if state == nil {
		return false, nil
	}
	t.applyState(*state)
	return true, nil
}

// SaveNow 立刻把hiện tại snapshot ghi xuống.autoSaveLoop / Close đường dẫn都通过它写.
func (t *UsageTracker) SaveNow() error {
	if t == nil || t.store == nil {
		return nil
	}
	return t.store.Usage.Save(t.Snapshot())
}

// StartAutoSave 起一个 goroutine，监听 saveCh + debounce ghi xuống.ctx done trước会
// 把最sau一次chưalưutrạng thái flush 出去.Close 通过 cancel ctx kích hoạt flush + 退出.
func (t *UsageTracker) StartAutoSave(ctx context.Context) {
	if t == nil || t.store == nil {
		return
	}
	go t.autoSaveLoop(ctx)
}

// autoSaveLoop 把高频 dirty tín hiệu节流为 500ms 一次ghi xuống.
//
// 设计说明:500ms 是经验值——每章 1-2 个 LLM turn，ghi xuống 1-2 次完全可接受;
// 即便用户手动 ctrl+C 退出来không及kích hoạt timer，ctx 取消đường dẫn也会 flush 最sau一次.
// 真正崩溃（OS kill -9）会丢最近 0.5s 内累计——上游 session jsonl 仍是
// 完整事实，下次khởi động会từ sessions/ replay 修补差额.
func (t *UsageTracker) autoSaveLoop(ctx context.Context) {
	const debounce = 500 * time.Millisecond
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	var pending bool
	flush := func() {
		if err := t.SaveNow(); err != nil {
			slog.Warn("usage ghi xuống失败", "module", "usage", "err", err)
		}
		pending = false
	}
	for {
		select {
		case <-ctx.Done():
			if pending {
				flush()
			}
			return
		case <-t.saveCh:
			if pending {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
			}
			timer.Reset(debounce)
			pending = true
		case <-timer.C:
			flush()
		}
	}
}

// applyState 把持久化快照写回内存.仅在khởi động时调用（LoadFromStore / replay sau），
// 此时尚chưakhởi động autoSaveLoop / Record 也không会đồng thờikích hoạt，可không持锁;但保留 mu 以防
// 测试或chưa来调用顺序变化引入đồng thời.
func (t *UsageTracker) applyState(state domain.UsageState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.overall = totalsFromState(state.Overall)
	if state.PerAgent == nil {
		t.perAgent = make(map[string]*agentTotals, 4)
	} else {
		t.perAgent = make(map[string]*agentTotals, len(state.PerAgent))
		for role, v := range state.PerAgent {
			tot := totalsFromState(v)
			t.perAgent[role] = &tot
		}
	}
	if state.PerModel == nil {
		t.perModel = make(map[string]*agentTotals, 4)
	} else {
		t.perModel = make(map[string]*agentTotals, len(state.PerModel))
		for model, v := range state.PerModel {
			tot := totalsFromState(v)
			t.perModel[model] = &tot
		}
	}
	t.missingAssistantUsage = state.MissingUsage
}

// totalsSnapshot 把内存 agentTotals 拷贝成可持久化 domain.AgentUsageTotals.
// samples ring buffer nên意không带出去——见 UsageState 注释.
func totalsSnapshot(t *agentTotals) domain.AgentUsageTotals {
	if t == nil {
		return domain.AgentUsageTotals{}
	}
	return domain.AgentUsageTotals{
		Input:        t.Input,
		Output:       t.Output,
		CacheRead:    t.CacheRead,
		CacheWrite:   t.CacheWrite,
		Cost:         t.Cost,
		Saved:        t.Saved,
		CacheCapable: t.CacheCapable,
	}
}

// totalsFromState 把持久化形态还原为内存 agentTotals.samples 留空，重启sau
// 重新từ 0 bắt đầu积累，几轮 Record sau即可khôi phục"近 N 次命trong率"语义.
func totalsFromState(s domain.AgentUsageTotals) agentTotals {
	return agentTotals{
		Input:        s.Input,
		Output:       s.Output,
		CacheRead:    s.CacheRead,
		CacheWrite:   s.CacheWrite,
		Cost:         s.Cost,
		Saved:        s.Saved,
		CacheCapable: s.CacheCapable,
	}
}

// AgentUsage 是一个 agent 累计用量快照（向 UI 暴露）.
type AgentUsage struct {
	Role            string
	Model           string
	Input           int
	Output          int
	CacheRead       int
	CacheWrite      int
	Cost            float64
	Saved           float64
	CacheCapable    bool
	RecentCacheRead int
	RecentInput     int
	RecentSamples   int
}

// PerAgent trả về各 role 累计用量.kết quả按 CacheRead 数量降序，chưa消费过 token  role 跳过.
func (t *UsageTracker) PerAgent() []AgentUsage {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]AgentUsage, 0, len(t.perAgent))
	for role, v := range t.perAgent {
		if v.Input == 0 && v.Output == 0 {
			continue
		}
		recentRead, recentInput := recentSums(v)
		out = append(out, AgentUsage{
			Role:            role,
			Input:           v.Input,
			Output:          v.Output,
			CacheRead:       v.CacheRead,
			CacheWrite:      v.CacheWrite,
			Cost:            v.Cost,
			Saved:           v.Saved,
			CacheCapable:    v.CacheCapable,
			RecentCacheRead: recentRead,
			RecentInput:     recentInput,
			RecentSamples:   len(v.samples),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CacheRead != out[j].CacheRead {
			return out[i].CacheRead > out[j].CacheRead
		}
		return out[i].Input > out[j].Input
	})
	return out
}

// PerModel trả về各model累计用量.kết quả按成本降序，其次按nhập量降序.
func (t *UsageTracker) PerModel() []AgentUsage {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]AgentUsage, 0, len(t.perModel))
	for model, v := range t.perModel {
		if v.Input == 0 && v.Output == 0 {
			continue
		}
		out = append(out, AgentUsage{
			Model:        model,
			Input:        v.Input,
			Output:       v.Output,
			CacheRead:    v.CacheRead,
			CacheWrite:   v.CacheWrite,
			Cost:         v.Cost,
			Saved:        v.Saved,
			CacheCapable: v.CacheCapable,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cost != out[j].Cost {
			return out[i].Cost > out[j].Cost
		}
		return out[i].Input > out[j].Input
	})
	return out
}

// resolveCost 同时trả về本次消息 cost / saved / capable.
//   - cost: 注册表命trong按 4 项累乘;chưa命trong回落 provider 自带 cost
//   - saved: 仅注册表命trong,CacheRead > 0,且 InputCost > CacheReadCost 时 > 0
//   - capable: 注册表命trong且该model CacheReadCostPer1M > 0 → đã知支持 prompt caching
//
// modelName 优先用调用方传入（replay 时来自 session jsonl  _meta.model）.
func (t *UsageTracker) resolveCost(modelName string, u agentcore.Usage) (cost, saved float64, capable bool) {
	if entry, ok := models.DefaultRegistry().Resolve(modelName); ok {
		c := computeCost(u, *entry)
		s := computeSaved(u, *entry)
		canCache := entry.CacheReadCostPer1M > 0
		if c > 0 {
			return c, s, canCache
		}
	}
	if u.Cost != nil {
		return u.Cost.Total, 0, false
	}
	return 0, 0, false
}

// agentRoleName 把 subagent 名字归一到 role 名.
// architect_short/mid/long 都归到 architect;其他原样trả về.
func agentRoleName(agentName string) string {
	if strings.HasPrefix(agentName, "architect_") {
		return "architect"
	}
	return agentName
}

// computeCost 按 $/1M tokens 单价计算本次调用美元开销.
//
// 语义trước提（由 litellm 各 provider 统一保证，参见 anthropic.go / bedrock.go /
// openai.go / gemini.go / compat.go  Usage 装配点）:
//
//	u.Input  = 全部nhập token，**chứa** CacheRead;không含 CacheWrite
//	u.Output = xuất token
//
// 因此 nonCachedInput = u.Input - u.CacheRead 在所有 provider 都成立.
// phòng hờ分支保留是为了应对chưa来某个 provider 误返脏dữ liệu时không至于崩.
func computeCost(u agentcore.Usage, e models.ModelEntry) float64 {
	nonCachedInput := u.Input - u.CacheRead
	if nonCachedInput < 0 {
		nonCachedInput = u.Input
	}
	c := 0.0
	c += float64(nonCachedInput) * e.InputCostPer1M / 1_000_000
	c += float64(u.Output) * e.OutputCostPer1M / 1_000_000
	c += float64(u.CacheRead) * e.CacheReadCostPer1M / 1_000_000
	c += float64(u.CacheWrite) * e.CacheWriteCostPer1M / 1_000_000
	return c
}

// computeSaved 估算 CacheRead 命trong相对于"按普通nhập价计费"省下美元.
// 注意 CacheWrite 溢价không抵扣 — 它属于"为tiếp theo命trong铺路"必要投入，
// 真实收益靠tiếp theo CacheRead 累计thu hồi.
func computeSaved(u agentcore.Usage, e models.ModelEntry) float64 {
	if u.CacheRead <= 0 || e.InputCostPer1M <= 0 {
		return 0
	}
	delta := e.InputCostPer1M - e.CacheReadCostPer1M
	if delta <= 0 {
		return 0
	}
	return float64(u.CacheRead) * delta / 1_000_000
}
