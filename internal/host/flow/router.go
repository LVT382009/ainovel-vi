// Package flow 实现垂类路由:Host 根据事实决定下一个调哪个子代理做什么.
//
// 设计原则:
//   - Route 是纯hàm:nhập State，xuất *Instruction.không có IO,không có Store 调用，可单测.
//   - State 由 LoadState（非纯）từ Store 构造，一次性把路由cần事实读齐.
//   - trả về nil 是合法:表示"裁定cảnh，让 Coordinator LLM 自主决策".
//
// Router 覆盖是"查表型"决策（每章下一步,弧末sauxử lý,hàng đợi驱动），
// không覆盖"语义理解型"决策（选规划师,xử lý用户 Steer,xuất总结）.
package flow

import (
	"fmt"

	"github.com/voocel/ainovel-cli/internal/domain"
	storepkg "github.com/voocel/ainovel-cli/internal/store"
)

// Instruction 指示 Host 下一步要求 Coordinator 调用子代理với任务.
type Instruction struct {
	Agent   string // architect_long / architect_short / writer / editor
	Task    string // 给子代理任务mô tả
	Reason  string // 给 Coordinator 看理由（可选，方便调试vớinhật ký）
	Chapter int    // writer 任务涉及chương号（续写/重写/打磨）;0 表示không涉及（editor/architect 任务）
}

// State 是 Route nhập:所有事实phải在此显式声明，禁止 Route nội bộ读 Store.
type State struct {
	Progress *domain.Progress

	// 上一个đãhoàn thànhchương（Progress.CompletedChapters 末尾）;为 0 表示尚chưabắt đầu写作.
	LastCompleted int

	// 上一章弧边界信息;IsArcEnd=false 时其他字段không có意义.
	// 当 LastCompleted=0 或非 Layered 模式时应为 nil.
	ArcBoundary *storepkg.ArcBoundary

	// 弧末sauxử lý三个事实:评审 / 弧tóm tắt / 卷tóm tắt是否đãhoàn thành.
	HasArcReview     bool
	HasArcSummary    bool
	HasVolumeSummary bool

	// cơ bản设定缺项（规划阶段补齐tín hiệu）.
	FoundationMissing []string
}

// Route 根据事实trả về下一步指令;trả về nil 表示让 Coordinator LLM 自主裁定.
//
// 决策ưu tiên（độc quyền，自上而下khớp第一个）:
//  1. Phase=Complete        → nil（LLM xuất总结）
//  2. Phase!=Writing        → nil（LLM 裁定规划师选型 / 规划补齐）
//  3. PendingRewrites 非空  → writer 按hàng đợi重写/打磨
//  4. Flow=Reviewing        → nil（editor 刚lưu review，verdict 分叉由công cụ层xử lý）
//  5. Flow=Steering         → nil（用户干预xử lýtrong）
//  6. 弧末评审缺失           → editor(arc review)
//  7. 弧末评审有但弧tóm tắt缺失  → editor(arc summary)
//  8. 卷末弧tóm tắt有但卷tóm tắt缺失 → editor(volume summary)
//  9. 下一弧是骨架           → architect_long(expand_arc)
//
// 10. 卷末需决策下一卷       → architect_long(append_volume / complete_book)
// 11. 其它                  → writer(写 next_chapter)
func Route(s State) *Instruction {
	p := s.Progress
	if p == nil {
		return nil
	}

	// 1. 终态:让 LLM xuất总结
	if p.Phase == domain.PhaseComplete {
		return nil
	}

	// 2. 规划阶段由 Coordinator 裁定（选 architect_long/short + 补齐vòng lặp）
	if p.Phase != domain.PhaseWriting {
		return nil
	}

	// 3. 重写/打磨hàng đợi优先（事实đã在công cụ层ghi xuống，Router 只照单派发）
	if len(p.PendingRewrites) > 0 {
		ch := p.PendingRewrites[0]
		verb := "重写"
		if p.Flow == domain.FlowPolishing {
			verb = "打磨"
		}
		return &Instruction{
			Agent:   "writer",
			Task:    fmt.Sprintf("%s第 %d 章", verb, ch),
			Reason:  fmt.Sprintf("PendingRewrites hàng đợi剩余 %d 章", len(p.PendingRewrites)),
			Chapter: ch,
		}
	}

	// 4. xem xéttrong:save_review 刚ghi xuống，verdict nâng cấp/降级由công cụ层xử lý，路由không介入
	if p.Flow == domain.FlowReviewing {
		return nil
	}

	// 5. 用户干预xử lýtrong:Coordinator 正在裁定，Host không抢占
	if p.Flow == domain.FlowSteering {
		return nil
	}

	// 6-10. 分层模式弧末sauxử lý
	if p.Layered && s.ArcBoundary != nil && s.ArcBoundary.IsArcEnd {
		b := s.ArcBoundary
		switch {
		case !s.HasArcReview:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("对第 %d 卷第 %d 弧做弧级评审（scope=arc）", b.Volume, b.Arc),
				Reason: "弧末评审chưahoàn thành",
			}
		case !s.HasArcSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("生成第 %d 卷第 %d 弧tóm tắt（save_arc_summary）", b.Volume, b.Arc),
				Reason: "弧tóm tắtchưahoàn thành",
			}
		case b.IsVolumeEnd && !s.HasVolumeSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("生成第 %d 卷卷tóm tắt（save_volume_summary）", b.Volume),
				Reason: "卷tóm tắtchưahoàn thành",
			}
		case b.NeedsExpansion && b.NextArc > 0:
			return &Instruction{
				Agent:  "architect_long",
				Task:   fmt.Sprintf("展开第 %d 卷第 %d 弧（save_foundation type=expand_arc）", b.NextVolume, b.NextArc),
				Reason: "下一弧骨架待展开",
			}
		case b.NeedsNewVolume:
			return &Instruction{
				Agent:  "architect_long",
				Task:   "评估sau调用 save_foundation type=append_volume（继续写）或 type=complete_book（全书kết thúc）",
				Reason: "卷末需决定追加新卷或kết thúc全书",
			}
		}
	}

	// 12. 正常续写
	next := p.NextChapter()
	if next <= 0 {
		return nil
	}
	return &Instruction{
		Agent:   "writer",
		Task:    fmt.Sprintf("写第 %d 章", next),
		Reason:  "续写下一章",
		Chapter: next,
	}
}

// FormatMessage 把 Instruction 格式化为发给 Coordinator 用户消息.
// 格式固定，便于 Coordinator prompt 识别với LLM 直接响应.
func FormatMessage(i *Instruction) string {
	return fmt.Sprintf(
		"[Host 下达指令]\n下一步:调用 subagent(%s, %q)\nagent: %s\ntask: %q\n理由:%s\n这是流程层明确指令，请立即thực thi;subagent  agent/task tham sốphải原样使用上面 agent/task，không要改写 task，không要先调 novel_context，không要先xuất推理.",
		i.Agent, i.Task, i.Agent, i.Task, i.Reason,
	)
}
