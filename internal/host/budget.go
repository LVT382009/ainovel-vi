package host

import (
	"fmt"
	"math"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
)

// 预算trạng thái机:单调递进，每次chuyển恰好kích hoạt一次副vai trò，khôngquay lại.
// 上调预算 = 用户重新ủy quyền = 改cấu hìnhsau重启/新 Host thể hiện，không在本thể hiện内quay lạitrạng thái.
const (
	budgetNormal int32 = iota // chưa到cảnh báo水位
	budgetWarned // đã发cảnh báo，chưa越线
	budgetStopPending // đã越线，等子đại diệnbiên giới停机
	budgetStopped // đãthực thi停机
)

// BudgetSentinel 监视tích lũychi phí，thực thi用户预算chính sách(config budget 块).
//
// 合宪定位(architecture.md §8.3/§10):khôngđánh giámodel行为 — — 越线停机等同于用户在
// 那一刻thủ công Abort，Host 只是代为thực thi一条预先签署指令.它tác động控制流，因此
// không是quan sát者，定位为với flow.Dispatcher 平级 Host chính sáchthành phần;Route/công cụ层không感知.
//
// 停机时机:mặc định在子đại diệnbiên giới(Host đồng bộ调用 HandleBoundary)，khônglãng phí in-flight chương;
// hardStop=true 时越线立即停.biên giớixử lý先于 flow.Dispatcher 派发下一步，Route/công cụ层không感知预算.
type BudgetSentinel struct {
	limit float64
	warnRatio float64
	hardStop bool

	costNow func() float64 // hiện tạitích lũychi phí(usage.Totals 包装;可注入kiểm thử桩)
	abort func(reason string) // Host 停机包装(带nguyên nhânsự kiện)
	report func(level, summary string) // cảnh báo出口(emitEvent + notify，由 Host 注入)

	state atomic.Int32

	// 计费盲区phát hiện:đăng ký表không có价且 provider không自报 cost model每笔记账tăng为 $0，
	// 预算静默失效.按"liên tục多笔零tăng"判定而非 total==0 — — sau者抓không住长跑trong途
	// /model 切到không có价modelcảnh(total 停在lịch sử值非零但không再phát triển).
	// 免费model同样命trong，gợi ý"预算không会kích hoạt"对其同样成立.
	lastTotal atomic.Uint64 // math.Float64bits(上次gọi lạitích lũychi phí)
	zeroStreak atomic.Int32
	blindWarned atomic.Bool
}

// blindZeroStreak liên tục零tăng记账多少笔saucảnh báo.正常计价model每笔tăng必 > 0
// (cost 是 float tích lũykhông取整)，取 5 仅为避免极端毛刺，không是可调chiến lượcngưỡng.
const blindZeroStreak = 5

// NewBudgetSentinel tạo预算哨兵;chính sáchchưa启用时trả về nil(所有phương thức nil an toàn).
func NewBudgetSentinel(cfg bootstrap.BudgetConfig, costNow func() float64, abort func(reason string), report func(level, summary string)) *BudgetSentinel {
	if !cfg.Enabled() {
		return nil
	}
	return &BudgetSentinel{
		limit: cfg.BookUSD,
		warnRatio: cfg.WarnRatio,
		hardStop: cfg.HardStop,
		costNow: costNow,
		abort: abort,
		report: report,
	}
}

// OnCost 由 UsageTracker 每次记账sau携带mới nhấttích lũychi phí调用(锁外).
// 一次gọi lại可能连跨两级(normal→warned→stopPending)，两次副vai trò各kích hoạt一次.
func (s *BudgetSentinel) OnCost(total float64) {
	if s == nil {
		return
	}
	if prev := s.lastTotal.Swap(math.Float64bits(total)); total == math.Float64frombits(prev) {
		if s.zeroStreak.Add(1) >= blindZeroStreak && s.blindWarned.CompareAndSwap(false, true) {
			s.report("warn", fmt.Sprintf("预算盲区: liên tục记账但tích lũychi phí停在 $%.2f không再phát triển(hiện tạimodelđăng ký表không có价且 provider chưa自报 cost，或为免费model) — — 预算giới hạn trênkhông会kích hoạt", total))
		}
	} else {
		s.zeroStreak.Store(0)
	}
	if total >= s.limit*s.warnRatio && s.state.CompareAndSwap(budgetNormal, budgetWarned) {
		s.report("warn", fmt.Sprintf("预算cảnh báo: đã花费 $%.2f，达到预算 $%.2f %.0f%%", total, s.limit, s.warnRatio*100))
	}
	if total >= s.limit && s.state.CompareAndSwap(budgetWarned, budgetStopPending) {
		if s.hardStop {
			s.report("error", fmt.Sprintf("预算用尽: đã花费 $%.2f，超出预算 $%.2f，立即停机", total, s.limit))
			s.stop(total)
			return
		}
		s.report("error", fmt.Sprintf("预算用尽: đã花费 $%.2f，超出预算 $%.2f，sẽ在hiện tại子đại diệnnhiệm vụkết thúcsau停机", total, s.limit))
	}
}

// HandleEvent 在子đại diệnbiên giớithực thi待定停机.theo dõiphải先于 Dispatcher.
// khôngbỏ qua IsError — — 出错trả về同样是biên giới，停机không应因子đại diệnthất bại而推迟.
func (s *BudgetSentinel) HandleEvent(ev agentcore.Event) {
	if s == nil {
		return
	}
	if ev.Type != agentcore.EventToolExecEnd || ev.Tool != "subagent" {
		return
	}
	s.HandleBoundary()
}

func (s *BudgetSentinel) HandleBoundary() bool {
	if s == nil || s.state.Load() != budgetStopPending {
		return false
	}
	s.stop(s.costNow())
	return true
}

func (s *BudgetSentinel) stop(total float64) {
	if s.state.CompareAndSwap(budgetStopPending, budgetStopped) {
		s.abort(fmt.Sprintf("预算停机: đã花费 $%.2f，超出预算 $%.2f;上调 budget.book_usd sau可khôi phục续跑", total, s.limit))
	}
}

// Refuse khởi độngtiên quyếtkiểm tra:预算đã超trả vềtừ chốilỗi(Start/Resume/Continue khôi phụcđường dẫn调用).
// 用户上调预算 = 重新ủy quyền，新cấu hình下 Refuse 自然放行.
func (s *BudgetSentinel) Refuse() error {
	if s == nil {
		return nil
	}
	if cost := s.costNow(); cost >= s.limit {
		return fmt.Errorf("本书đã花费 $%.2f，达到预算giới hạn trên $%.2f;请上调cấu hình budget.book_usd sauthử lại", cost, s.limit)
	}
	return nil
}

// Limit trả về预算giới hạn trên(UI 展示用);chưa启用trả về 0.
func (s *BudgetSentinel) Limit() float64 {
	if s == nil {
		return 0
	}
	return s.limit
}
