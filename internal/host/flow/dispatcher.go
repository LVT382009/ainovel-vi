package flow

import (
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/voocel/agentcore"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// Dispatcher 在子代理trả vềđồng bộcông cụ边界计算路由并下达 Host 指令.
type Dispatcher struct {
	coordinator *agentcore.Agent
	store       *storepkg.Store

	enabled atomic.Bool // 由 Host 控制是否派发（khởi độnghoàn thànhtrước应关）

	// lặp lại追踪:记住最近一次派发 Agent+Task với连续下达次数.
	// 同一指令lặp lại计算（子代理trả vềsautrạng tháichưa推进，Route 重算kết quảkhông变）không静默吞掉，
	// 而是带次数事实重发——"路由kết quả连续 N 次相同"是只有 Host 能观测到事实;
	// 若沉默，Coordinator 会陷入"禁止自行决定下一步"（coordinator.md）với
	// "禁止停机"（StopGuard）双重矛盾，自由发挥即 #24 类 freelance 死vòng lặp.
	// 裁定权仍在 LLM:重发消息只附事实với核对许可，không设阈值,không熔断（架构 §10.13）.
	// 消息因带次数而互không相同，không会把字面相同指令lặp lại压进 steeringQ.
	lastMu   sync.Mutex
	lastSent *Instruction
	repeats  int

	// onRepeat 是纯 telemetry 回调（không có人值守告警用），在同一指令第 repeatNotifyAt
	// 次下达时kích hoạt一次;không反向影响派发，派发logic对它存在không có感知.
	onRepeat func(agent, task string, n int)
}

// repeatNotifyAt 写死không进cấu hình:它không是控制流阈值（khôngkích hoạt任何动作，只是"喊人"），
// 调它没有收益;进cấu hình反而暗示可调出行为差异.
const repeatNotifyAt = 3

// NewDispatcher tạo Dispatcher.
func NewDispatcher(coordinator *agentcore.Agent, store *storepkg.Store) *Dispatcher {
	d := &Dispatcher{coordinator: coordinator, store: store}
	return d
}

// Enable mở路由派发;đóng时 Dispatch không产生指令.
// Host 在 Start/Resume hoàn thành首条 prompt 之sau启用，避免vớikhởi động流程冲突.
func (d *Dispatcher) Enable() { d.enabled.Store(true) }

// Dispatch 立即计算路由并下达指令;可được Host 在特殊时机（如 Resume sau）主动调用.
func (d *Dispatcher) Dispatch() {
	if !d.enabled.Load() {
		return
	}
	state := LoadState(d.store)
	inst := Route(state)
	if inst == nil {
		return
	}
	n := d.trackRepeat(inst)
	// Writer 任务:在派发同一刻把chương标为进行trong，UI 右侧đại cương立即反映"▸ 进行trong"，
	// không用等 plan_chapter 真正thực thi（plan_chapter 会再调一次 StartChapter，幂等）.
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
	d.coordinator.Steer(agentcore.UserMsg(msg))
}

// formatDispatchMessage 组装下达给 Coordinator 指令消息.
// n>1 时附加lặp lại事实——告知"上次派发sau路由事实chưa变化"并放开核对许可，
// 让 LLM 自己裁定照常thực thi还是改派;không在 Host 层做任何强制分支.
func formatDispatchMessage(inst *Instruction, n int) string {
	msg := FormatMessage(inst)
	if n > 1 {
		msg += fmt.Sprintf("\n（注意:本指令为第 %d 次下达——上次派发sau路由事实chưa变化.本次允许先调 novel_context 核对事实，再裁定照常thực thi或改派其它子代理.）", n)
	}
	return msg
}

// SetOnRepeat 注册lặp lại指令 telemetry 回调.须在派发bắt đầutrước调用一次.
func (d *Dispatcher) SetOnRepeat(cb func(agent, task string, n int)) {
	d.onRepeat = cb
}

// trackRepeat ghi chép连续相同指令下达次数并trả vềhiện tại次数（1 = 新指令）.
// 用 Agent+Task 相等性（không比 Reason，因为 Reason 是给人看辅助văn bản）.
// 次数恰好到 repeatNotifyAt 时在锁外kích hoạt一次 onRepeat（键变更重计数sau重新武装）.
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

// ResetRepeat 清空lặp lại追踪.Resume / 新 Start 时 Host 调用，
// 确保khôi phục或新建sau首条指令以"第 1 次"语义下达.
func (d *Dispatcher) ResetRepeat() {
	d.lastMu.Lock()
	defer d.lastMu.Unlock()
	d.lastSent = nil
	d.repeats = 0
}
