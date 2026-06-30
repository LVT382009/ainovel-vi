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

// recentSampleCap là kích thước cửa sổ: chỉ giữ lại N lần gọi gần nhất cho mỗi role (cacheRead, input)
// mẫu, dùng cho cột trái so sánh "tích lũy vs gần N lần" tỷ lệ trúng, nhận diện "giai đoạn trước kéo lùi" vs "trạng thái ổn định tỷ lệ trúng thấp".
const recentSampleCap = 10

// UsageTracker tích lũy toàn bộ hội thoại tất cả agent LLM nhập/xuất token với chi phí USD.
//
// Cơ chế hoạt động:
// - Mỗi lần agent OnMessage gọi lại kích hoạt Record(agentName, msg)
// - agentName ánh xạ đến role (architect_* quy về architect), tra ModelSet hiện tại role ràng buộc model
// - Dùng models.DefaultRegistry tra giá model, nhân lần lượt phi-bộ đệm nhập/xuất/bộ đệm đọc/bộ đệm ghi bốn hạng mục
// - Bảng đăng ký không có model này, trả lại msg.Usage.Cost.Total (do provider tự mang, có thể là 0)
// - model chuyển (/model) tin nhắn tiếp theo tự động tính giá theo model mới, tin nhắn cũ giữ chi phí cũ
//
// Đồng thời duy trì theo từng role (writer/editor/architect/coordinator):
// - tích lũy dữ liệu tỷ lệ trúng → tổng thể tối ưu hóa hiệu quả
// - cửa sổ gần N lần → phân biệt "giai đoạn trước kéo lùi" vs "trạng thái ổn định tỷ lệ trúng thấp"
// - CacheCapable đánh dấu → phân biệt "chưa kích hoạt" và "thực sự 0% tỷ lệ trúng"
//
// luồng an toàn.
type UsageTracker struct {
	mu sync.Mutex
	overall agentTotals
	perAgent map[string]*agentTotals // key là tên role chuẩn hóa sau khi quy về
	perModel map[string]*agentTotals // key là provider/model; khi provider chưa biết thì suy thành model
	modelSet *bootstrap.ModelSet
	store *storepkg.Store // có thể nil (cảnh kiểm thử), khi nil tất cả phương thức bền vững im lặng không làm gì

	// missingAssistantUsage tích lũy số lần "nhận tin nhắn assistant nhưng Usage nil".
	// Thực tế cho thấy chủ yếu xảy ra ở OpenAI tương thích backend tự xây không theo ở cuối streaming
	// stream_options.include_usage giao ước phát đoạn final usage chunk — partial.Usage
	// luôn nil, tất cả trường tích lũy dừng ở 0. Số đếm để UI có thể trực tiếp nói với người dùng "là上游 không trả
	// usage chứ không phải bên này hỏng", mà không phải cố chấp bộ đệm mã bảng điều khiển.
	missingAssistantUsage int
	loggedMissingUsage bool // toàn bộ hội thoại chỉ warn 1 lần, tránh tui.log bị tràn log

	// saveCh do Record kích hoạt sau khi cộng dồn không chặn; autoSaveLoop lắng nghe và ghi xuống theo debounce.
	// buffered=1: Record liên tục nhiều lần gộp thành 1 tín hiệu ghi xuống; khi đầy thì trực tiếp bỏ, tick tiếp ghi chung.
	saveCh chan struct{}

	// onCost sau mỗi lần tính chi phí ngoài khóa mang theo chi phí tích lũy mới nhất gọi (BudgetSentinel phát hiện vượt giới hạn).
	// phải ở trước khi đồng thời Record bắt đầu đi qua SetOnCost cài đặt, sau khi cài chỉ đọc.
	onCost func(total float64)

	// onMissingUsage lần đầu khám phá "thông báo assistant không có Usage" khi gọi 1 lần (với slog warn
	// đồng thời cơ). Khi ngân sách kích hoạt điều này nghĩa là vùng mù tính phí — chi phí luôn 0, ngân sách vĩnh viễn không kích hoạt, phải gọi người.
	onMissingUsage func()
}

// usageSample là mẫu tỷ lệ trúng đơn lần OnMessage, chỉ ghi chép tử số mẫu số tỷ lệ trúng.
type usageSample struct {
	CacheRead int
	Input int
}

// agentTotals là số tích lũy của một agent.
// - Saved là theo dữ liệu tỷ lệ trúng hiện tại tính ngược "nếu tính phí theo giá phi bộ đệm" chênh lệch
// - CacheCapable 仅在该 role 至少经过一次"đã知ủng hộ cache model"调用sau置 true
// - samples là vòng đệm độ dài cố định, trước recentSampleCap lần trực tiếp thêm vào, sau theo sampleIdx xoay
type agentTotals struct {
	Input int
	Output int
	CacheRead int
	CacheWrite int
	Cost float64
	Saved float64
	CacheCapable bool
	samples []usageSample
	sampleIdx int
}

func NewUsageTracker(set *bootstrap.ModelSet, store *storepkg.Store) *UsageTracker {
	return &UsageTracker{
		modelSet: set,
		store: store,
		perAgent: make(map[string]*agentTotals, 4),
		perModel: make(map[string]*agentTotals, 4),
		saveCh: make(chan struct{}, 1),
	}
}

// Record phân phối một tin nhắn agent đến tích lũy / chẩn đoán hai đường dẫn.
//
// Cộng dồn chỉ xem Usage có tồn tại hay không — "tin nhắn nào mang Usage" là do agentcore/litellm adapter
// lắp ráp chi tiết (giao ước upstream đặt usage ở tầng cao nhất đáp ứng), sau này quy tắc lắp ráp thay đổi cũng không cần sửa ở đây.
// Chẩn đoán yêu cầu Role=Assistant và Content không rỗng, tránh AbortMsg / khôi phục bất thường / tool /
// tin nhắn user làm bẩn số missingAssistantUsage.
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

// flagMissingUsage tích lũy một lần sự kiện "có vẻ là LLM đáp ứng thật nhưng không lấy được usage", toàn hội thoại chỉ in 1 lần
// warn nhật ký tránh tui.log bị tràn log.
func (t *UsageTracker) flagMissingUsage(agentName string) {
	t.mu.Lock()
	t.missingAssistantUsage++
	shouldLog := !t.loggedMissingUsage
	t.loggedMissingUsage = true
	t.mu.Unlock()
	if shouldLog {
		slog.Warn("LLM đáp ứng chưa mang usage dữ liệu, bảng điều khiển bộ đệm/chi phí sẽ không có tích lũy — thường là do upstream streaming chưa theo giao ước OpenAI include_usage phát final usage chunk",
			"module", "usage", "agent", agentName)
		if t.onMissingUsage != nil {
			t.onMissingUsage()
		}
	}
	t.notifyDirty()
}

// SetOnMissingUsage đăng ký "lần đầu khám phá usage mất" gọi lại một lần.
// phải trong kỳ Host cấu tạo, trước khi đồng thời Record bắt đầu gọi 1 lần.
func (t *UsageTracker) SetOnMissingUsage(cb func()) {
	if t == nil {
		return
	}
	t.onMissingUsage = cb
}

// notifyDirty kích hoạt không chặn 1 tín hiệu ghi xuống, do autoSaveLoop theo debounce thực tế ghi.
// kênh tín hiệu buffered=1: liên tục nhiều lần Record gộp thành 1 yêu cầu tích lũy là được.
func (t *UsageTracker) notifyDirty() {
	if t == nil || t.saveCh == nil {
		return
	}
	select {
	case t.saveCh <- struct{}{}:
	default:
	}
}

// accumulate cộng dồn một tin nhắn mang Usage đến overall / per-role / per-model ba số.
// provider/model rỗng nghĩa là "dùng ModelSet hiện tại lấy role tương ứng model" (đường dẫn thời gian thực); không rỗng nghĩa là
// "cưỡng bức tính giá theo model chỉ định" (replay đường dẫn dùng session jsonl trong _meta).
// resolveCost thực thi ngoài khóa (nó chỉ đọc modelSet/Registry), trong khóa chỉ làm phép cộng.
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

// SetOnCost đăng ký ghi nhớ gọi lại (mang theo chi phí tích lũy mới nhất, ngoài khóa gọi).
// phải trong kỳ Host cấu tạo, trước khi đồng thời Record bắt đầu gọi 1 lần.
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

// addUsage cộng dồn token và chi phí của một lần gọi lên một totals.
// phải trong tình trạng nắm giữ UsageTracker.mu mới gọi.
//
// CacheCapable ưu tiên dùng "sự thật" phán định: chỉ cần từng thấy CacheRead hoặc CacheWrite > 0, thì chứng minh
// upstream xác thực đã làm prompt caching. Bảng đăng ký CacheReadCostPer1M chỉ làm fallback,
// vì tự xây backend model (mimo-v2.5-pro / đại diện trong nước v.v.) thường không có ở BerriAI/litellm
// pricing chỉ dẫn trong, nhưng thực tế Usage hoàn toàn có cache dữ liệu, UI không nên nhầm phán định là "chưa kích hoạt".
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

// pushSample đẩy 1 mẫu vào vòng đệm. Trước recentSampleCap lần chỉ append, sau xoay ghi đè.
func pushSample(t *agentTotals, cacheRead, input int) {
	s := usageSample{CacheRead: cacheRead, Input: input}
	if len(t.samples) < recentSampleCap {
		t.samples = append(t.samples, s)
		return
	}
	t.samples[t.sampleIdx] = s
	t.sampleIdx = (t.sampleIdx + 1) % recentSampleCap
}

// recentSums trả về tổng cacheRead và input trong cửa sổ, làm tử số mẫu số "tỷ lệ trúng gần N lần".
// 用 sum/sum 而非"单次比率trung bình"以避免小样本(input=几百 token)phóng to噪声.
func recentSums(t *agentTotals) (cacheRead, input int) {
	for _, s := range t.samples {
		cacheRead += s.CacheRead
		input += s.Input
	}
	return cacheRead, input
}

// Totals trả vềtích lũy总量ảnh chụp nhanh.
func (t *UsageTracker) Totals() (cost float64, input, output, cacheRead, cacheWrite int) {
	if t == nil {
		return 0, 0, 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Cost, t.overall.Input, t.overall.Output, t.overall.CacheRead, t.overall.CacheWrite
}

// SavedUSD trả về số USD tích lũy tiết kiệm nhờ tỷ lệ trúng bộ đệm.
func (t *UsageTracker) SavedUSD() float64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Saved
}

// OverallRecent trả về trong cửa sổ (leq recentSampleCap lần) cacheRead tổng, input tổng, số mẫu.
func (t *UsageTracker) OverallRecent() (cacheRead, input, samples int) {
	if t == nil {
		return 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r, in := recentSums(&t.overall)
	return r, in, len(t.overall.samples)
}

// OverallCacheCapable tổng thể có ít nhất 1 lần đã biết hỗ trợ cache model hay không.
func (t *UsageTracker) OverallCacheCapable() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.CacheCapable
}

// MissingAssistantUsage trả về tích lũy "nhận tin nhắn assistant nhưng Usage nil" số lần.
// 大于 0 通常意味着上游 streaming 没发 OpenAI final usage chunk，
// UI 据此hiểngợi ý而非误以为bộ đệmmô đun本身坏了.
func (t *UsageTracker) MissingAssistantUsage() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.missingAssistantUsage
}

// ── bền化 ──

// Snapshot chép trạng thái tích lũy hiện tại thành có thể tuần tự hóa domain.UsageState.
// cửa sổ samples không vào snapshot -- nó là cửa sổ chẩn đoán ngắn hạn, ý nghĩa xuyên tiến trình không lớn.
func (t *UsageTracker) Snapshot() domain.UsageState {
	if t == nil {
		return domain.UsageState{}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	state := domain.UsageState{
		Schema: domain.UsageSchemaVersion,
		UpdatedAt: time.Now(),
		Overall: totalsSnapshot(&t.overall),
		PerAgent: make(map[string]domain.AgentUsageTotals, len(t.perAgent)),
		PerModel: make(map[string]domain.AgentUsageTotals, len(t.perModel)),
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

// LoadFromStore từ store.Usage đọc ảnh chụp nhanh bền vững và điền lại vào bộ nhớ. trả về true nghĩa là
// thành công tải đến một trạng thái không rỗng (schema khớp); false nghĩa là không có tệp hoặc không khả dụng, bên gọi
// nên tiếp tục đi session replay một lần điền lại.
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

// SaveNow lập tức ghi ảnh chụp nhanh hiện tại xuống. autoSaveLoop / Close đường dẫn đều đi qua nó ghi.
func (t *UsageTracker) SaveNow() error {
	if t == nil || t.store == nil {
		return nil
	}
	return t.store.Usage.Save(t.Snapshot())
}

// StartAutoSave 起一个 goroutine，lắng nghe saveCh + debounce ghi xuống.ctx done trước会
// 把最sau一次chưalưutrạng thái flush 出去.Close đi qua cancel ctx kích hoạt flush + thoát.
func (t *UsageTracker) StartAutoSave(ctx context.Context) {
	if t == nil || t.store == nil {
		return
	}
	go t.autoSaveLoop(ctx)
}

// autoSaveLoop 把高频 dirty tín hiệu节流为 500ms 一次ghi xuống.
//
// thiết kếgiải thích:500ms 是经验值 — — 每章 1-2 个 LLM turn，ghi xuống 1-2 次完全可接受;
// 即便用户thủ công ctrl+C thoát来không及kích hoạt timer，ctx bỏđường dẫn也会 flush 最sau一次.
// 真正sập(OS kill -9)会丢最近 0.5s 内tích lũy — — 上游 session jsonl 仍是
// đầy đủ事实，下次khởi động会từ sessions/ replay 修补差额.
func (t *UsageTracker) autoSaveLoop(ctx context.Context) {
	const debounce = 500 * time.Millisecond
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	var pending bool
	flush := func() {
		if err := t.SaveNow(); err != nil {
			slog.Warn("usage ghi xuốngthất bại", "module", "usage", "err", err)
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

// applyState 把bền化ảnh chụp nhanh写回bộ nhớ.仅在khởi động时调用(LoadFromStore / replay sau)，
// 此时尚chưakhởi động autoSaveLoop / Record 也không会đồng thờikích hoạt，可không持锁;但保留 mu 以防
// kiểm thử或chưa来调用thứ tựthay đổi引入đồng thời.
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

// totalsSnapshot 把bộ nhớ agentTotals 拷贝成可bền化 domain.AgentUsageTotals.
// samples ring buffer nên意không带出去 — — 见 UsageState chú thích.
func totalsSnapshot(t *agentTotals) domain.AgentUsageTotals {
	if t == nil {
		return domain.AgentUsageTotals{}
	}
	return domain.AgentUsageTotals{
		Input: t.Input,
		Output: t.Output,
		CacheRead: t.CacheRead,
		CacheWrite: t.CacheWrite,
		Cost: t.Cost,
		Saved: t.Saved,
		CacheCapable: t.CacheCapable,
	}
}

// totalsFromState 把bền化形态hoàn nguyên为bộ nhớ agentTotals.samples 留空，重启sau
// 重新từ 0 bắt đầu积累，几轮 Record sau即可khôi phục"近 N 次命trong率"语义.
func totalsFromState(s domain.AgentUsageTotals) agentTotals {
	return agentTotals{
		Input: s.Input,
		Output: s.Output,
		CacheRead: s.CacheRead,
		CacheWrite: s.CacheWrite,
		Cost: s.Cost,
		Saved: s.Saved,
		CacheCapable: s.CacheCapable,
	}
}

// AgentUsage 是一个 agent tích lũy用量ảnh chụp nhanh(向 UI 暴露).
type AgentUsage struct {
	Role string
	Model string
	Input int
	Output int
	CacheRead int
	CacheWrite int
	Cost float64
	Saved float64
	CacheCapable bool
	RecentCacheRead int
	RecentInput int
	RecentSamples int
}

// PerAgent trả về各 role tích lũy用量.kết quả按 CacheRead số lượng降序，chưa消费过 token role bỏ qua.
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
			Role: role,
			Input: v.Input,
			Output: v.Output,
			CacheRead: v.CacheRead,
			CacheWrite: v.CacheWrite,
			Cost: v.Cost,
			Saved: v.Saved,
			CacheCapable: v.CacheCapable,
			RecentCacheRead: recentRead,
			RecentInput: recentInput,
			RecentSamples: len(v.samples),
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

// PerModel trả về各modeltích lũy用量.kết quả按chi phí降序，其次按nhập量降序.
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
			Model: model,
			Input: v.Input,
			Output: v.Output,
			CacheRead: v.CacheRead,
			CacheWrite: v.CacheWrite,
			Cost: v.Cost,
			Saved: v.Saved,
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
// - cost: đăng ký表命trong按 4 项累乘;chưa命trong回落 provider 自带 cost
// - saved: 仅đăng ký表命trong,CacheRead > 0,且 InputCost > CacheReadCost 时 > 0
// - capable: đăng ký表命trong且该model CacheReadCostPer1M > 0 → đã知ủng hộ prompt caching
//
// modelName ưu tiên用调用方传入(replay 时来自 session jsonl _meta.model).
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

// computeCost 按 $/1M tokens 单价计算本次调用美元phí tổn.
//
// 语义trước提(由 litellm 各 provider thống nhấtbảo đảm，参见 anthropic.go / bedrock.go /
// openai.go / gemini.go / compat.go Usage 装配点):
//
//	u.Input = toàn bộnhập token，**chứa** CacheRead;không含 CacheWrite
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
// thậtlợi nhuận靠tiếp theo CacheRead tích lũythu hồi.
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
