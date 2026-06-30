package domain

import (
	"fmt"

	"github.com/voocel/ainovel-cli/internal/errs"
)

// trạng tháichuyểnquy tắc(最小版)
//
// Phase 表示大phễu，采用“只trước进khôngquay lại”ràng buộc:
//
//	init -> premise -> outline -> writing -> complete
//	 \---------> outline ------^
//	 \-----------------> writing
//
// Flow 表示hiện tạihoạt độngquy trình，cho phép在写作期内chuyển，但khôngcho phép明显反常跳转:
//
//	writing -> reviewing / rewriting / polishing / steering / writing
//	reviewing -> writing / rewriting / polishing / steering / reviewing
//	rewriting -> writing / steering / rewriting
//	polishing -> writing / steering / polishing
//	steering -> writing / reviewing / rewriting / polishing / steering
//
// 空trạng thái(零值)视为“chưakhởi tạo”，cho phépchuyển到任意hợp pháp非空trạng thái.

var phaseOrder = map[Phase]int{
	PhaseInit: 1,
	PhasePremise: 2,
	PhaseOutline: 3,
	PhaseWriting: 4,
	PhaseComplete: 5,
}

// CanTransitionPhase 判断 Phase 是否cho phépchuyển.
// quy tắc保持đơn giản:cho phép同态chuyển,cho phéptrước进，khôngcho phépquay lại.
func CanTransitionPhase(from, to Phase) bool {
	if to == "" {
		return false
	}
	if from == "" || from == to {
		return true
	}
	fromOrder, fromOK := phaseOrder[from]
	toOrder, toOK := phaseOrder[to]
	if !fromOK || !toOK {
		return false
	}
	return toOrder >= fromOrder
}

// ValidatePhaseTransition kiểm chứng Phase chuyển是否hợp pháp.
func ValidatePhaseTransition(from, to Phase) error {
	if CanTransitionPhase(from, to) {
		return nil
	}
	return fmt.Errorf("invalid phase transition: %q -> %q: %w", from, to, errs.ErrPhaseTransition)
}

// CanTransitionFlow 判断 FlowState 是否cho phépchuyển.
func CanTransitionFlow(from, to FlowState) bool {
	if to == "" {
		return false
	}
	if from == "" || from == to {
		return true
	}

	switch from {
	case FlowWriting:
		return to == FlowReviewing || to == FlowRewriting || to == FlowPolishing || to == FlowSteering
	case FlowReviewing:
		return to == FlowWriting || to == FlowRewriting || to == FlowPolishing || to == FlowSteering
	case FlowRewriting:
		return to == FlowWriting || to == FlowSteering
	case FlowPolishing:
		return to == FlowWriting || to == FlowSteering
	case FlowSteering:
		return to == FlowWriting || to == FlowReviewing || to == FlowRewriting || to == FlowPolishing
	default:
		return false
	}
}

// ValidateFlowTransition kiểm chứng FlowState chuyển是否hợp pháp.
func ValidateFlowTransition(from, to FlowState) error {
	if CanTransitionFlow(from, to) {
		return nil
	}
	return fmt.Errorf("invalid flow transition: %q -> %q: %w", from, to, errs.ErrFlowTransition)
}
