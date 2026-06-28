package host

import (
	"fmt"
	"math"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
)

// 预算trạng thái机:单调递进，每次迁移恰好kích hoạt一次副作用，khôngquay lại.
// 上调预算 = 用户重新ủy quyền = 改cấu hìnhsau重启/新 Host 实例，không在本实例内quay lạitrạng thái.
const (
	budgetNormal      int32 = iota // chưa到告警水位
	budgetWarned                   // đã发告警，chưa越线
	budgetStopPending              // đã越线，等子代理边界停机
	budgetStopped                  // đãthực thi停机
)

// BudgetSentinel 监视累计成本，thực thi用户预算政策（config budget 块）.
//
// 合宪定位（architecture.md §8.3/§10）:không评估model行为——越线停机等同于用户在
// 那一刻手动 Abort，Host 只是代为thực thi一条预先签署指令.它影响控制流，因此
// không是观察者，定位为với flow.Dispatcher 平级 Host 政策组件;Route/công cụ层không感知.
//
// 停机时机:mặc định在子代理边界（Host đồng bộ调用 HandleBoundary），không浪费 in-flight chương;
// hardStop=true 时越线立即停.边界xử lý先于 flow.Dispatcher 派发下一步，Route/công cụ层không感知预算.
type BudgetSentinel struct {
	limit     float64
	warnRatio float64
	hardStop  bool

	costNow func() float64              // hiện tại累计成本（usage.Totals 包装;可注入测试桩）
	abort   func(reason string)         // Host 停机包装（带原因sự kiện）
	report  func(level, summary string) // 告警出口（emitEvent + notify，由 Host 注入）

	state atomic.Int32

	// 计费盲区检测:注册表không có价且 provider không自报 cost model每笔记账增量为 $0，
	// 预算静默失效.按"连续多笔零增量"判定而非 total==0——sau者抓không住长跑trong途
	// /model 切到không có价modelcảnh（total 停在历史值非零但không再增长）.
	// 免费model同样命trong，gợi ý"预算không会kích hoạt"对其同样成立.
	lastTotal   atomic.Uint64 // math.Float64bits(上次回调累计成本)
	zeroStreak  atomic.Int32
	blindWarned atomic.Bool
}

// blindZeroStreak 连续零增量记账多少笔sau告警.正常计价model每笔增量必 > 0
// （cost 是 float 累计không取整），取 5 仅为避免极端毛刺，không是可调策略阈值.
const blindZeroStreak = 5

// NewBudgetSentinel tạo预算哨兵;政策chưa启用时trả về nil（所有phương thức nil an toàn）.
func NewBudgetSentinel(cfg bootstrap.BudgetConfig, costNow func() float64, abort func(reason string), report func(level, summary string)) *BudgetSentinel {
	if !cfg.Enabled() {
		return nil
	}
	return &BudgetSentinel{
		limit:     cfg.BookUSD,
		warnRatio: cfg.WarnRatio,
		hardStop:  cfg.HardStop,
		costNow:   costNow,
		abort:     abort,
		report:    report,
	}
}

// OnCost 由 UsageTracker 每次记账sau携带最新累计成本调用（锁外）.
// 一次回调可能连跨两级（normal→warned→stopPending），两次副作用各kích hoạt一次.
func (s *BudgetSentinel) OnCost(total float64) {
	if s == nil {
		return
	}
	if prev := s.lastTotal.Swap(math.Float64bits(total)); total == math.Float64frombits(prev) {
		if s.zeroStreak.Add(1) >= blindZeroStreak && s.blindWarned.CompareAndSwap(false, true) {
			s.report("warn", fmt.Sprintf("预算盲区: 连续记账但累计成本停在 $%.2f không再增长（hiện tạimodel注册表không có价且 provider chưa自报 cost，或为免费model）——预算上限không会kích hoạt", total))
		}
	} else {
		s.zeroStreak.Store(0)
	}
	if total >= s.limit*s.warnRatio && s.state.CompareAndSwap(budgetNormal, budgetWarned) {
		s.report("warn", fmt.Sprintf("预算告警: đã花费 $%.2f，达到预算 $%.2f  %.0f%%", total, s.limit, s.warnRatio*100))
	}
	if total >= s.limit && s.state.CompareAndSwap(budgetWarned, budgetStopPending) {
		if s.hardStop {
			s.report("error", fmt.Sprintf("预算用尽: đã花费 $%.2f，超出预算 $%.2f，立即停机", total, s.limit))
			s.stop(total)
			return
		}
		s.report("error", fmt.Sprintf("预算用尽: đã花费 $%.2f，超出预算 $%.2f，sẽ在hiện tại子代理任务kết thúcsau停机", total, s.limit))
	}
}

// HandleEvent 在子代理边界thực thi待定停机.订阅phải先于 Dispatcher.
// không跳过 IsError——出错trả về同样是边界，停机không应因子代理失败而推迟.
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

// Refuse khởi độngtiên quyếtkiểm tra:预算đã超trả về拒绝lỗi（Start/Resume/Continue khôi phụcđường dẫn调用）.
// 用户上调预算 = 重新ủy quyền，新cấu hình下 Refuse 自然放行.
func (s *BudgetSentinel) Refuse() error {
	if s == nil {
		return nil
	}
	if cost := s.costNow(); cost >= s.limit {
		return fmt.Errorf("本书đã花费 $%.2f，达到预算上限 $%.2f;请上调cấu hình budget.book_usd sauthử lại", cost, s.limit)
	}
	return nil
}

// Limit trả về预算上限（UI 展示用）;chưa启用trả về 0.
func (s *BudgetSentinel) Limit() float64 {
	if s == nil {
		return 0
	}
	return s.limit
}
