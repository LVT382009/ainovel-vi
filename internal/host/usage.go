package host

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/models"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
)

// recentSampleCap là kích thước cửa sổ trượt: chỉ giữ lại (cacheRead, input) của N lần gọi
// gần nhất per role, dùng ở cột trái để so sánh "lũy kế vs gần N lần"tỷ lệ trúng,
// nhận diện "kéo xuống từ đầu" vs "trạng thái ổn địnhtỷ lệ trúng thấp".
const recentSampleCap = 10

// UsageTracker lũy kế token vào/ra LLM và chi phí USD của toàn bộ agent trong phiên.
//
// Cơ chế hoạt động:
//   - Mỗi lần callback OnMessage của agent trigger, gọi Record(agentName, msg)
//   - agentName ánh xạ sang role (architect_* chuẩn hoá thành architect), tra ModelSet xem role đó đang gắn model nào
//   - Dùng models.DefaultRegistry tra giá model, nhân theo 4 hạng mục: đầu vào không lưu/đầu ra/đọc lưu/viết lưu
//   - Khi registry không có model đó, quay lại msg.Usage.Cost.Total (provider tự cung cấp, có thể là 0)
//   - Chuyển model nóng (/model) thì các message sau tự động tính giá theo model mới, message cũ giữ nguyên chi phí cũ
//
// Đồng thời duy trì chiều per-role (writer/editor/architect/coordinator):
//   - Input / Output / CacheRead / CacheWrite / Cost / Saved
//   - recentSampleCap mẫu gần nhất (ring buffer), dùng tính "tỷ lệ lượt trúng gần N lần"
//   - CacheCapable: ít nhất một lần gọi model đã biết hỗ trợ cache
//
// Tất cả tính toán giá trong resolveCost; Record/accumulate chỉ làm cộng gộp dưới khoá.
type UsageTracker struct {
	modelSet bootstrap.ModelSet
	store    *storepkg.Store

	mu                  sync.Mutex
	overall             agentTotals
	perAgent            map[string]*agentTotals
	perModel            map[string]*agentTotals
	missingAssistantUsage int
	loggedMissingUsage  bool // chỉ warn một lần cho cả phiên, tránh tui.log bị tràn

	// saveCh do Record trigger phi chặn sau khi cộng gộp; autoSaveLoop nghe và ghi đĩa theo debounce.
	// buffered=1: nhiều lần Record liên tiếp gộp thành một tín hiệu ghi đĩa; đầy thì bỏ, tick sau ghi cùng.
	saveCh chan struct{}

	// onCost gọi ngoài khoá với chi phí lũy kế mới nhất sau mỗi lần ghi (BudgetSentinel phát hiện vượt ngưỡng).
	// Phải đặt qua SetOnCost trước khi Record chạy concurrently, sau đó chỉ đọc.
	onCost func(total float64)

	// onMissingUsage gọi một lần khilần đầu phát hiện "thông điệp assistant không có Usage"
	// (cùng thời điểm với slog warn). Khi bật ngân sách, đây là vùng mù tính phí —
	// chi phí luôn 0, ngân sách không bao giờ trigger, phải báo người dùng.
	onMissingUsage func()
}

// usageSample là mẫu lượt trúng của một lần OnMessage, chỉ ghi tử/mẫu của tỷ lệ trúng.
type usageSample struct {
	CacheRead int
	Input     int
}

// agentTotals là bộ đếm lũy kế của một agent.
//   - Saved là chênh lệch tính ngược "nếu tính theo giá không lưu" dựa trên dữ liệu lượt trúng hiện tại
//   - CacheCapable chỉ đặt true khi role đó đã qua ít nhất một lần gọi "model đã biết hỗ trợ cache"
//   - samples là ring buffer dài cố định, recentSampleCap lần đầu trực tiếp append, sau đó xoay vòng theo sampleIdx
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

// NewUsageTracker tạo một tracker trống; modelSet/store có thể nil.
func NewUsageTracker(modelSet bootstrap.ModelSet, store *storepkg.Store) *UsageTracker {
	return &UsageTracker{
		modelSet:  modelSet,
		store:     store,
		perAgent:  make(map[string]*agentTotals, 4),
		perModel:  make(map[string]*agentTotals, 4),
		saveCh:    make(chan struct{}, 1),
	}
}

// Record ghi nhận một thông điệp agent vào UsageTracker.
//
// Chi tiết lắp ghép (giao thứcthượng nguồn đặt usage ở tầng gốc của response), tương lai quy tắc lắp ghép thay đổi cũng không cần sửa ở đây.
// Yêu cầu chẩn đoán Role=Assistant và Content không rỗng, tránh AbortMsg / khôi phục bất thường / tool /
// thông điệp user làm bẩn bộ đếm missingAssistantUsage.
func (t *UsageTracker) Record(agentName string, msg agentcore.AgentMessage) {
	if t == nil {
		return
	}
	m, ok := msg.(agentcore.Message)
	if !ok {
		return
	}
	if m.Usage == nil && m.Role == agentcore.RoleAssistant && len(m.Content) > 0 {
		t.flagMissingUsage(agentName)
	}
	if m.Usage == nil {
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

// flagMissingUsage đếm một sự kiện "nhận được phản hồi LLM thật nhưng không có usage",
// cả phiên chỉ log warn một lần để tránh tui.log bị tràn.
func (t *UsageTracker) flagMissingUsage(agentName string) {
	t.mu.Lock()
	t.missingAssistantUsage++
	shouldLog := !t.loggedMissingUsage
	t.loggedMissingUsage = true
	t.mu.Unlock()
	if shouldLog {
		slog.Warn("Phản hồi LLM không kèm dữ liệu usage, bảng cache/chi phí sẽ không có lũy kế — thường do upstream streaming không gửi final chunk theo giao thức OpenAI include_usage",
			"module", "usage", "agent", agentName)
	}
	if t.onMissingUsage != nil && t.missingAssistantUsage == 1 {
		t.onMissingUsage()
	}
}

// SetOnMissingUsage đăng ký callback khilần đầu phát hiện "thông điệp assistant không có Usage".
func (t *UsageTracker) SetOnMissingUsage(cb func()) {
	if t == nil {
		return
	}
	t.onMissingUsage = cb
}

// notifyDirty trigger phi chặn một tín hiệu ghi đĩa, autoSaveLoop sẽ thực tế ghi theo debounce.
// Kênh tín hiệu buffered=1: nhiều lần Record liên tiếp gộp thành một yêu cầu lưu là đủ.
func (t *UsageTracker) notifyDirty() {
	if t == nil || t.saveCh == nil {
		return
	}
	select {
	case t.saveCh <- struct{}{}:
	default:
	}
}

// accumulate cộng gộp một thông điệp có Usage vào ba nhóm đếm: overall / per-role / per-model.
// provider/model rỗng nghĩa là "lấy model tương ứng role từ ModelSet hiện tại" (đường dẫn thời gian thực);
// không rỗng nghĩa là "buộc tính giá theo model chỉ định" (đường replay dùng _meta trong session jsonl).
// resolveCost thực hiện ngoài khoá (nó chỉ đọc modelSet/Registry), trong khoá chỉ làm phép cộng.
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

// SetOnCost đăng ký callback ghi sổ (mang theo chi phí lũy kế mới nhất, gọi ngoài khoá).
// Phải gọi một lần trong giai đoạn cấu trúc Host, trước khi Record chạy concurrently.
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

// addUsage cộng dồn token và chi phí của một lần gọi lên một bản totals.
// Phải gọi trong khiđang giữ UsageTracker.mu.
//
// CacheCapable ưu tiên dùng "thực tế" phán đoán:chỉ cần từng thấy CacheRead hoặc CacheWrite > 0,
// tức là upstream đã thực sự làm prompt caching. CacheReadCostPer1M của registry chỉ dùng
// làm fallback, vì model backend tự xây (mimo-v2.5-pro /đại lý trong nước v.v.) thường không
// nằm trong chỉ mục BerriAI/litellm pricing, nhưng thực tế Usage có đầy đủ dữ liệu cache,
// UI không nên nhầmphán đoán là "chưa bật".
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

// pushSample đẩy một mẫu vào ring buffer. recentSampleCap lần đầu thuần append, sau đó xoay vòng ghi đè.
func pushSample(t *agentTotals, cacheRead, input int) {
	s := usageSample{CacheRead: cacheRead, Input: input}
	if len(t.samples) < recentSampleCap {
		t.samples = append(t.samples, s)
		return
	}
	t.samples[t.sampleIdx] = s
	t.sampleIdx = (t.sampleIdx + 1) % recentSampleCap
}

// recentSums trả về tổng cacheRead và input trong cửa sổ trượt, làm tử/mẫu của "tỷ lệ trúng gần N lần".
// Dùng sum/sum thay vì "trung bình tỷ lệ từng lần" để tránh mẫu nhỏ (input=vài trăm token) khuếc đại nhiễu.
func recentSums(t *agentTotals) (cacheRead, input int) {
	for _, s := range t.samples {
		cacheRead += s.CacheRead
		input += s.Input
	}
	return cacheRead, input
}

// Totals trả về bản chụp của lượng lũy kế.
func (t *UsageTracker) Totals() (cost float64, input, output, cacheRead, cacheWrite int) {
	if t == nil {
		return 0, 0, 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Cost, t.overall.Input, t.overall.Output, t.overall.CacheRead, t.overall.CacheWrite
}

// SavedUSD trả về số USD lũy kế tiết kiệm được nhờ trúng cache.
func (t *UsageTracker) SavedUSD() float64 {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.Saved
}

// OverallRecent trả về tổng cacheRead, tổng input, và số mẫu trong cửa sổ trượt (≤ recentSampleCap lần).
func (t *UsageTracker) OverallRecent() (cacheRead, input, samples int) {
	if t == nil {
		return 0, 0, 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	r, in := recentSums(&t.overall)
	return r, in, len(t.overall.samples)
}

// OverallCacheCapable trả về liệu tổng thể đã qua ít nhất một lần model đã biết hỗ trợ cache hay chưa.
func (t *UsageTracker) OverallCacheCapable() bool {
	if t == nil {
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.overall.CacheCapable
}

// MissingAssistantUsage trả về số lần lũy kế "nhận được thông điệp assistant nhưng Usage nil".
// Lớn hơn 0 thường nghĩa là upstream streaming không gửi final usage chunk của OpenAI,
// UI dựa vào đó hiển thịgợi ý chứ không nhầm là bản thân module cache bị hỏng.
func (t *UsageTracker) MissingAssistantUsage() int {
	if t == nil {
		return 0
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.missingAssistantUsage
}

// ── Persist ──

// Snapshot chép trạng thái lũy kế hiện tại thành domain.UsageState có thể tuần tự hoá.
// Sliding window samples không đưa vào snapshot — nó là cửa sổ chẩn đoán ngắn hạn, ý nghĩa xuyên tiến trình không lớn.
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

// LoadFromStore đọc bản chụp đã persist từ store.Usage và hồi	fill vào bộ nhớ. Trả về true nghĩa là
// đã load được trạng thái không rỗng (schema khớp); false nghĩa là không có file hoặc không khả dụng,
// bên gọi nên tiếp tục đi đường session replay hồi fill một lần.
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

// SaveNowngay lập tức ghi snapshot hiện tại xuống đĩa. autoSaveLoop / Close đều ghi qua hàm này.
func (t *UsageTracker) SaveNow() error {
	if t == nil || t.store == nil {
		return nil
	}
	return t.store.Usage.Save(t.Snapshot())
}

// StartAutoSave khởi chạy một goroutine, nghe saveCh + debounce ghi đĩa. Trước khi ctx done
// sẽ flush trạng thái chưa lưu lần cuối. Closekích hoạt flush + thoát qua ctx cancel.
func (t *UsageTracker) StartAutoSave(ctx context.Context) {
	if t == nil || t.store == nil {
		return
	}
	go t.autoSaveLoop(ctx)
}

// autoSaveLoop điều lưu tín hiệu dirty tần suất cao thành ghi đĩa 500ms một lần.
//
// Ghi chú thiết kế: 500ms là giá trị kinh nghiệm — mỗi chuong 1-2 LLM turn, ghi đĩa 1-2 lần hoàn toàn chấp nhận được;
// ngay cả khingười dùng thủ công ctrl+C thoát không kịp trigger timer, đường ctx cancel cũng sẽ flush lần cuối.
// Crash thật (OS kill -9) sẽ mất lũy kế trong vòng 0.5s gần nhất — nhưng session jsonl upstream vẫn
// là nguồn sự kiện đầy đủ, lần khởi động sau sẽ	replay từ sessions/ để bùchênh lệch.
func (t *UsageTracker) autoSaveLoop(ctx context.Context) {
	const debounce = 500 * time.Millisecond
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	defer timer.Stop()

	var pending bool
	flush := func() {
		if err := t.SaveNow(); err != nil {
			slog.Warn("Ghi đĩa usage thất bại", "module", "usage", "err", err)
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

// applyState hồi fill bản chụp persist vào bộ nhớ. Chỉ gọi lúc khởi động (LoadFromStore / sau replay),
// lúc này chưa khởi động autoSaveLoop / Record cũng không chạy concurrent, có thể không cần khoá;
// nhưng giữ mu phòng trường hợpkiểm tra hoặc tương lai thứ tự gọi thay đổi dẫn đến concurrent.
func (t *UsageTracker) applyState(state domain.UsageState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.overall = totalsFromState(state.Overall)
	t.perAgent = make(map[string]*agentTotals, len(state.PerAgent))
	for role, v := range state.PerAgent {
		tot := totalsFromState(v)
		t.perAgent[role] = &tot
	}
	t.perModel = make(map[string]*agentTotals, len(state.PerModel))
	for model, v := range state.PerModel {
		tot := totalsFromState(v)
		t.perModel[model] = &tot
	}
	t.missingAssistantUsage = state.MissingUsage
}

// totalsSnapshot chép agentTotals trong bộ nhớ thành domain.AgentUsageTotals có thể persist.
// Ring buffer samples cố tình không đưa ra — xem ghi chú UsageState.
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

// totalsFromState hồi phục dạng persist thành agentTotals trong bộ nhớ. Samples để trống,
// sau khi khởi động lại sẽ tích lũy lại từ 0, vài vòng Record sau có thể phục hồi
// ngữ nghĩa "tỷ lệ trúng gần N lần".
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

// AgentUsage là bản chụplượng dùng lũy kế của một agent (expose cho UI).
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

// PerAgent trả về lượng lũy kế per role. Kết quả sắp giảm dần theo CacheRead, bỏ qua role chưa tiêu token.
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

// PerModel trả về lượng lũy kế per model. Kết quả sắp giảm dần theo chi phí, thứ hai theo lượng đầu vào.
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

// resolveCost đồng thời trả về cost / saved / capable của thông điệp lần này.
//   - cost: khớp registry thì nhân theo 4 hạng; không khớp thì quay lại cost từ provider
//   - saved: chỉ khi khớp registry, CacheRead > 0, và InputCost > CacheReadCost thì > 0
//   - capable: khớp registry và CacheReadCostPer1M của model đó > 0 → đã biết hỗ trợ prompt caching
//
// modelName ưu tiên dùng giá trị bên gọi truyền vào (khi replay lấy từ _meta.model trong session jsonl).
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

// agentRoleName chuẩn hoá tên subagent thành tên role.
// architect_short/mid/long đều chuyển về architect; những tên khác giữ nguyên.
func agentRoleName(agentName string) string {
	if strings.HasPrefix(agentName, "architect_") {
		return "architect"
	}
	return agentName
}

// computeCost tính chi phí USD của lần gọi theo đơn giá $/1M tokens.
//
// Tiền đề ngữ nghĩa (do litellm từng provider thống nhất đảm bảo, xem anthropic.go / bedrock.go /
// openai.go / gemini.go / compat.go điểm lắp Usage):
//
//	u.Input  = toàn bộ token đầu vào, **bao gồm** CacheRead; không chứa CacheWrite
//	u.Output = token đầu ra
//
// Vì vậy nonCachedInput = u.Input - u.CacheRead hợp lệ với mọi provider.
// Nhánh dự phòng giữ lại để đối phó khi tương lai có provider trả dữ liệu bẩn không sập.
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

// computeSaved ước tính số USD tiết kiệm được nhờ CacheRead trúng so với "tính theo giá đầu vào thường".
// Lưu ý phí CacheWrite không trừ — nó thuộc khoản đầu tư cần thiết "để dọn đường cho lượt trúng sau",
// lợi nhuận thực tế thu hồi dần qua.CacheRead lũy kế về sau.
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
