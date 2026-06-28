package flow

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/voocel/agentcore"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
)

// Dispatcher đăng ký sự kiện Coordinator, khi agent con trả về thì tính toán định tuyến và gửi chỉ thị Host.
//
// Vòng đời: Attach trả về hàm detach; khi đóng Host thì gọi để giải phóng đăng ký.
type Dispatcher struct {
	coordinator *agentcore.Agent
	store       *storepkg.Store

	enabled atomic.Bool // do Host kiểm soát có hay không dispatch (phải tắt trước khi khởi động xong)

	// Theo dõi lặp: ghi nhớ lần dispatch gần nhất Agent+Task và số lần liên tiếp gửi.
	// Cùng một chỉ thị lặp lại tính toán (sau khi agent con trả về, trạng thái không tiến triển, Route tính lại kết quả không đổi)
	// không im lặng nuốt, mà mang theo số lần sự thật gửi lại——"kết quả định tuyến liên tiếp N lần giống nhau"
	// là sự thật chỉ Host mới quan sát được; nếu im lặng, Coordinator sẽ rơi vào mâu thuẫn kép giữa
	// "cấm tự quyết định bước tiếp" (coordinator.md) và "cấm dừng máy" (StopGuard),
	// tự do phát huy chính là vòng lặp vô hạn freelance kiểu #24.
	// Quyền phán xét vẫn thuộc LLM: tin nhắn gửi lại chỉ đính kèm sự thật và cho phép kiểm tra, không đặt ngưỡng, không ngắt mạch (kiến trúc §10.13).
	// Tin nhắn vì mang số lần nên khác nhau, sẽ không nhét chỉ thị giống nhau chữ lặp vào followUpQ.
	lastMu   sync.Mutex
	lastSent *Instruction
	repeats  int

	onRepeat      func(agent, task string, n int) // telemetry: số lần lặp đạt repeatNotifyAt thì gọi
	repeatNotifyAt int
}

// NewDispatcher tạo Dispatcher; repeatNotifyAt=0 thì không báo lặp.
func NewDispatcher(coord *agentcore.Agent, st *storepkg.Store, repeatNotifyAt int) *Dispatcher {
	d := &Dispatcher{
		coordinator:    coord,
		store:          st,
		repeatNotifyAt: repeatNotifyAt,
	}
	d.enabled.Store(false)
	return d
}

// SetEnabled bật/tắt việc dispatch.
func (d *Dispatcher) SetEnabled(on bool) { d.enabled.Store(on) }

// Attach đăng ký sự kiện Coordinator; hàm trả về gọi khi đóng để tháo gỡ.
func (d *Dispatcher) Attach() func() {
	return d.coordinator.Subscribe(d.handle)
}

func (d *Dispatcher) handle(ev agentcore.Event) {
	if !d.enabled.Load() {
		return
	}
	// Điểm kích hoạt chính xác:agent con trả về thành công, hoặc reopen_book mở lại sách đã hoàn thành vào trạng thái làm lại.
	// Cả hai đều thúc đẩy lớp sự thật, cần theo sát một lần Route tính bước tiếp——reopen_book không phải subagent
	// (giai đoạn complete cần vượt qua completePhaseGate), nếu không kích hoạt ở đây, sau khi mở lại hàng đợi làm lại không có người dispatch.
	// Không dùng EventModelResponse, vì agentcore mỗi lần xong LLM call đều emit nó,
	// sẽ nhét cùng một chỉ thị lặp lại vào followUpQ; Steer kiểu truy vấn do coordinator.md ràng buộc
	// trong cùng turn tiếp tục gọi subagent, từ đó trúng điểm kích hoạt này.
	if ev.Type != agentcore.EventToolExecEnd || ev.IsError {
		return
	}
	if ev.Tool != "subagent" && ev.Tool != "reopen_book" {
		return
	}
	d.Dispatch()
}

// Dispatch ngay lập tức tính toán định tuyến và gửi chỉ thị; có thể Host chủ động gọi lúc đặc biệt (như sau Resume).
func (d *Dispatcher) Dispatch() {
	state := LoadState(d.store)
	inst := Route(state)
	if inst == nil {
		return
	}
	n := d.trackRepeat(inst)
	// Nhiệm vụ Writer: ngay lúc dispatch đánh dấu chương đang thực hiện, UI bên phải đại cương lập tức hiện "▸ đang thực hiện",
	// không cần đợi plan_chapter thực sự chạy (plan_chapter sẽ gọi StartChapter lần nữa, lũy đẳng).
	if inst.Agent == "writer" && inst.Chapter > 0 && d.store != nil {
		if err := d.store.Progress.ValidateChapterWork(inst.Chapter); err != nil {
			slog.Error("flow router refuses invalid writer dispatch", "module", "host.flow", "chapter", inst.Chapter, "err", err)
			return
		}
		if err := d.store.Progress.StartChapter(inst.Chapter); err != nil {
			slog.Warn("flow router pre-mark in-progress failed", "module", "host.flow", "chapter", inst.Chapter, "err", err)
		}
	}
	msg := formatDispatchMessage(inst, n)
	slog.Debug("flow router dispatch", "module", "host.flow", "agent", inst.Agent, "reason", inst.Reason, "repeat", n)
	d.coordinator.FollowUp(agentcore.UserMsg(msg))
}

// formatDispatchMessage tổ hợp tin nhắn chỉ thị gửi cho Coordinator.
// Khi n>1 đính kèm sự thật lặp——thông báo "sau lần dispatch trước sự thật định tuyến không thay đổi" và cho phép kiểm tra,
// để LLM tự phán xét thực hiện như cũ hay đổi agent; không làm bất kỳ phân nhánh cưỡng bức nào ở tầng Host.
func formatDispatchMessage(inst *Instruction, n int) string {
	msg := FormatMessage(inst)
	if n > 1 {
		msg += fmt.Sprintf("\n（Lưu ý: chỉ thị này là lần thứ %d được gửi——sau lần dispatch trước sự thật định tuyến không thay đổi. Lần này cho phép gọi novel_context trước để kiểm tra sự thật, rồi phán xét thực hiện như cũ hay đổi agent con khác.）", n)
	}
	return msg
}

// SetOnRepeat đăng ký callback telemetry cho chỉ thị lặp lại. Phải gọi một lần trước Attach/bắt đầu dispatch.
func (d *Dispatcher) SetOnRepeat(cb func(agent, task string, n int)) {
	d.onRepeat = cb
}

// trackRepeat ghi lại số lần gửi liên tiếp cùng chỉ thị và trả về số lần hiện tại (1 = chỉ thị mới).
// Dùng đẳng thức Agent+Task (không so Reason, vì Reason là văn bản phụ trợ cho người đọc).
// Khi số lần vừa đúng đạt repeatNotifyAt thì kích hoạt onRepeat một lần ngoài khóa (sau khi khóa thay đổi tính lại số lần rồi vũ trang lại).
func (d *Dispatcher) trackRepeat(next *Instruction) int {
	d.lastMu.Lock()
	if d.lastSent != nil && d.lastSent.Agent == next.Agent && d.lastSent.Task == next.Task {
		d.repeats++
	} else {
		cp := *next
		d.lastSent = &cp
		d.repeats = 1
	}
	n := d.repeats
	d.lastMu.Unlock()

	if n == repeatNotifyAt && d.onRepeat != nil {
		d.onRepeat(next.Agent, next.Task, n)
	}
	return n
}

// ResetRepeat xóa theo dõi lặp lại. Host gọi lúc Resume / Start mới,
// đảm bảo sau khi khôi phục hoặc tạo mới chỉ thị đầu tiên mang ngữ nghĩa "lần thứ 1" được gửi.
func (d *Dispatcher) ResetRepeat() {
	d.lastMu.Lock()
	defer d.lastMu.Unlock()
	d.lastSent = nil
	d.repeats = 0
}
