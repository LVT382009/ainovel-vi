package host

import (
	"fmt"
	"math"
	"sync/atomic"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
)

// Bang trang thai ngan sach: tang don dieu, moi lan chuyen trang kich hoat dung mot tac dung phu, khong quay lai.
// Tang ngan sach = nguoi dung uy quyen lai; thay doi cau hinh roi khoi dong lai/tao Host moi, khong quay lai trang thai trong instance hien tai.
const (
	budgetNormal int32 = iota // Chua den muc canh bao
	budgetWarned              // Da phat canh bao, chua vuot muc
	budgetStopPending         // Da vuot muc, cho dung o bien dai ly con
	budgetStopped             // Da thuc hien dung may
)

// BudgetSentinel giam sat chi phi tich luy, thuc thi chinh sach ngan sach cua nguoi dung (khoi config budget).
//
// Dinh vi phap ly (architecture.md §8.3/§10): khong danh gia hanh vi mo hinh — dung may khi vuot muc tuong duong voi nguoi dung
// thu cong Abort tai thoi diem ay, Host chi thay thuc thi mot lenh da ky truoc. No anh huong luong dieu khien, vi vay
// khong phai quan sat vien, duoc dinh vi la thanh phan chinh sach cung cap voi flow.Dispatcher; tang Route/cong cu khong nhan biet.
//
// Thoi diem dung may: mac dinh o bien dai ly con (HandleEvent lang nghe EventToolExecEnd(tool=subagent),
// cung diem kich hoat voi Dispatcher), khong lang phi chuong dang thuc hien; khi hardStop=true thi vuot muc dung ngay lap tuc.
// Rang buoc thu tu dang ky: Sentinel phai dang ky truoc Dispatcher — sau khi Abort duoc dat
// FollowUp tu dong khong thuc hien, khong can them nhan biet ngan sach o tang dinh tuyen.
type BudgetSentinel struct {
	limit     float64
	warnRatio float64
	hardStop  bool

	costNow func() float64             // Chi phi tich luy hien tai (usage.Totals wrapper; co the inject test stub)
	abort   func(reason string)        // Wrapper dung may Host (kem su kien ly do)
	report  func(level, summary string) // Dau ra canh bao (emitEvent + notify, duoc Host inject)

	state atomic.Int32

	// Phat hien mù chi phi: Mo hinh khong co gia trong dang ky va provider khong tu bao cao cost, moi lan ghi nhan tang chi phi la $0,
	// ngan sach mac dinh vo hieu. Xac dinh theo "nhieu lan tang bang 0 lien tiep" thay vi total==0 — cach sau khong bat duoc truong hop
	// /model chuyen sang mo hinh khong gia giua chay (total dung o gia lich su khac 0 nhung khong tang nua).
	// Mo hinh mien phi cung bi anh huong, thong bao "ngan sach se khong kich hoat" van ap dung tuong tu.
	lastTotal   atomic.Uint64 // math.Float64bits(chi phi tich luy cua lan goi lai truoc)
	zeroStreak  atomic.Int32
	blindWarned atomic.Bool
}

// blindZeroStreak So lan ghi nhan tang bang 0 lien tiep truoc khi canh bao. Mo hinh binh thuong moi lan tang phai > 0
// (cost la float tich luy khong lam tron), chon 5 chi de tranh muc lac cuc ky, khong phai la nguong chinh sach dieu chinh duoc.
const blindZeroStreak = 5

// NewBudgetSentinel tao linh canh ngan sach; khi chinh sach khong duoc bat tra ve nil (tat ca phuong thuc an toan voi nil).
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

// OnCost duoc UsageTracker goi sau moi lan ghi nhan, kem chi phi tich luy moi nhat (ngoai khoa).
// Mot lan goi lai co the vuot qua hai cap (normal→warned→stopPending), hai tac dung phu kich hoat tung mot lan.
func (s *BudgetSentinel) OnCost(total float64) {
	if s == nil {
		return
	}
	if prev := s.lastTotal.Swap(math.Float64bits(total)); total == math.Float64frombits(prev) {
		if s.zeroStreak.Add(1) >= blindZeroStreak && s.blindWarned.CompareAndSwap(false, true) {
			s.report("warn", fmt.Sprintf("Vung mù ngan sach: ghi nhan lien tuc nhung chi phi tich luy dung o $%.2f khong tang nua (mo hinh hien tai khong co gia trong dang ky va provider khong tu bao cao cost, hoac la mo hinh mien phi) — ngan sach toi da se khong kich hoat", total))
		}
	} else {
		s.zeroStreak.Store(0)
	}
	if total >= s.limit*s.warnRatio && s.state.CompareAndSwap(budgetNormal, budgetWarned) {
		s.report("warn", fmt.Sprintf("Canh bao ngan sach: da chi $%.2f, dat %.0f%% ngan sach $%.2f", total, s.warnRatio*100, s.limit))
	}
	if total >= s.limit && s.state.CompareAndSwap(budgetWarned, budgetStopPending) {
		if s.hardStop {
			s.report("error", fmt.Sprintf("Ngan sach da het: da chi $%.2f, vuot ngan sach $%.2f, dung may ngay lap tuc", total, s.limit))
			s.stop(total)
			return
		}
		s.report("error", fmt.Sprintf("Ngan sach da het: da chi $%.2f, vuot ngan sach $%.2f, se dung may sau khi nhiem vu dai ly con hien tai ket thuc", total, s.limit))
	}
}

// HandleEvent thuc hien dung may dang cho o bien dai ly con. Dang ky phai truoc Dispatcher.
// Khong bo qua IsError — tra ve loi cung la bien, dung may khong nen bi tre vi dai ly con that bai.
func (s *BudgetSentinel) HandleEvent(ev agentcore.Event) {
	if s == nil {
		return
	}
	if ev.Type != agentcore.EventToolExecEnd || ev.Tool != "subagent" {
		return
	}
	if s.state.Load() != budgetStopPending {
		return
	}
	s.stop(s.costNow())
}

func (s *BudgetSentinel) stop(total float64) {
	if s.state.CompareAndSwap(budgetStopPending, budgetStopped) {
		s.abort(fmt.Sprintf("Dung may ngan sach: da chi $%.2f, vuot ngan sach $%.2f; tang budget.book_usd de co the tiep tuc chay", total, s.limit))
	}
}

// Refuse kiem tra truoc khi khoi dong: ngan sach da vuot tra ve loi tu choi (Start/Resume/Continue goi tren duong phuc hoi).
// Nguoi dung tang ngan sach = uy quyen lai, trong cau hinh moi Refuse tu dong cho phep.
func (s *BudgetSentinel) Refuse() error {
	if s == nil {
		return nil
	}
	if cost := s.costNow(); cost >= s.limit {
		return fmt.Errorf("Sach nay da chi $%.2f, dat ngan sach toi da $%.2f; vui long tang cau hinh budget.book_usd roi thu lai", cost, s.limit)
	}
	return nil
}

// Limit tra ve ngan sach toi da (de UI hien thi); khi khong bat tra ve 0.
func (s *BudgetSentinel) Limit() float64 {
	if s == nil {
		return 0
	}
	return s.limit
}
