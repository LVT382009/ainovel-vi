// flow triển khai định tuyến dọc: Host quyết định theo sự thật xem tiếp theo gọi sub-agent nào làm gì.
//
// Nguyên tắc thiết kế:
// - Route là hàm thuần: đầu vào State, đầu ra *Instruction. Không IO, không gọi Store, có thể unit-test.
// - State do LoadState (không thuần) xây từ Store, đọc tất cả sự thật cần thiết cho định tuyến trong một lần.
// - Trả về nil là hợp lệ: nghĩa là "để Coordinator LLM tự quyết định".
//
// Router bao gồm các quyết định "tra bảng" (chương tiếp theo mỗi chương, xử lý hậu kỳ cuối chuỗi, theo hàng đợi),
// không bao gồm các quyết định "hiểu ngữ nghĩa" (chọn người quy hoạch, xử lý Steer từ người dùng, xuất tổng kết).
package flow

import (
	"fmt"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	storepkg "github.com/ainovel-vi/ainovel-cli/internal/store"
)

// Instruction chỉ thị sub-agent mà Coordinator cần gọi ở bước tiếp theo và nhiệm vụ.
type Instruction struct {
	Agent   string // architect_long / architect_short / writer / editor
	Task    string // mô tả nhiệm vụ cho sub-agent
	Reason  string // lý do dành cho Coordinator (tùy chọn, thuận tiện debug và log)
	Chapter int    // số chương liên quan đến nhiệm vụ writer (viết tiếp/viết lại/tinh chỉnh); 0 nghĩa là không liên quan (nhiệm vụ editor/architect)
}

// State đầu vào của Route: mọi sự thật phải được khai báo tường minh tại đây, cấm Route đọc Store nội bộ.
type State struct {
	Progress *domain.Progress

	// chương đã hoàn thành gần nhất (Progress.CompletedChapters)
	LatestChapter *domain.Chapter

	HasArcReview    bool   //xem xet chuoi đã lưu?
	ArcReviewVerdict string // phán quyết xem xet chuoi
	HasArcSummary   bool   // tóm tắt chuoi đã lưu?
	HasVolumeSummary bool  // tóm tắt tap đã lưu?

	ArcBoundary *ArcBoundary // biên giới chuoi hiện tại (nil nếu không phải cuối chuoi)
	IsLayered   bool         // Rebels/Modules có phân tầng không
}

// ArcBoundary mô tả vị trí phân chia chuoi/tap hiện tại.
type ArcBoundary struct {
	Volume    int
	Arc      int
	IsArcEnd     bool
	IsVolumeEnd  bool
	NeedsExpansion bool // chuoi tiếp theo cần triển khai sườn?
	NextVolume    int
	NextArc      int
	NeedsNewVolume bool // cần quyết định thêm tap mới?
}

// Route là hàm định tuyến thuần——quyết định bước tiếp theo dựa trên sự thật.
//
// Phân nhánh ưu tiên (quy hoạch ưu tiên):
//
//  1. Phase=Complete → nil（LLM xuất tổng kết）
//  2. Phase!=Writing → nil（LLM quyết định chọn kiểu quy hoạch / bổ sung quy hoạch）
//  3. PendingRewrites không rỗng → writer theo hàng đợi viết lại/tinh chỉnh
//  4. Flow=Reviewing → nil（editor vừa lưu review, phân nhánh phán quyết do tool layer xử lý）
//  5. Flow=Steering → nil（đang xử lý can thiệp người dùng）
// 6. cuối chuoi xem xet thiếu → editor(arc review)
// 7. cuối chuoi xem xet có nhưng tóm tắt chuoi thiếu → editor(arc summary)
// 8. cuối tap, tong chuoi co nhung tóm tắt tap thiếu → editor(volume summary)
// 9. chuoi tiếp theo là sườn → architect_long(expand_arc)
//
// 10. cuối tap cần quyết định tap tiếp → architect_long(append_volume / complete_book)
// 11. writer(viết next_chapter)
func Route(s State) *Instruction {
	p := s.Progress
	if p == nil {
		return nil
	}

	// 1. Trạng thái kết: để LLM xuất tổng kết
	if p.Phase == domain.PhaseComplete {
		return nil
	}

	// 2. Giai đoạn quy hoạch do Coordinator quyết định（chọn architect_long/short + vòng bổ sung）
	if p.Phase != domain.PhaseWriting {
		return nil
	}

	// 3. Hàng đợi viết lại/tinh chỉnh ưu tiên（sự thật đã được ghi nhận ở tool layer, Router chỉ phân phối theo danh sách）
	if len(p.PendingRewrites) > 0 {
		ch := p.PendingRewrites[0]
		verb := "viết lại"
		if p.Flow == domain.FlowPolishing {
			verb = "tinh chỉnh"
		}
		return &Instruction{
			Agent:   "writer",
			Task:    fmt.Sprintf("%s chương %d", verb, ch),
			Reason:  fmt.Sprintf("hàng đợi PendingRewrites còn %d chương", len(p.PendingRewrites)),
			Chapter: ch,
		}
	}

	// 4. Đang xem xet: save_review vừa được ghi, phán quyết nâng cấp/hạ cấp do tool layer xử lý, định tuyến không can thiệp
	if p.Flow == domain.FlowReviewing {
		return nil
	}

	// 5. Đang xử lý can thiệp người dùng: Coordinator đang quyết định, Host không chiếm
	if p.Flow == domain.FlowSteering {
		return nil
	}

	// 6-10. Xử lý hậu kỳ cuối chuoi của chế độ phân tầng
	if p.Layered && s.ArcBoundary != nil && s.ArcBoundary.IsArcEnd {
		b := s.ArcBoundary
		switch {
		case !s.HasArcReview:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("xem xet cấp chuoi cho tap %d chuoi %d (scope=arc)", b.Volume, b.Arc),
				Reason: "xem xet cuối chuoi chưa hoàn thành",
			}
		case !s.HasArcSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("tạo tóm tắt tap %d chuoi %d (save_arc_summary)", b.Volume, b.Arc),
				Reason: "tóm tắt chuoi chưa hoàn thành",
			}
		case b.IsVolumeEnd && !s.HasVolumeSummary:
			return &Instruction{
				Agent:  "editor",
				Task:   fmt.Sprintf("tạo tóm tắt tap %d (save_volume_summary)", b.Volume),
				Reason: "tóm tắt tap chưa hoàn thành",
			}
		case b.NeedsExpansion && b.NextArc > 0:
			return &Instruction{
				Agent:  "architect_long",
				Task:   fmt.Sprintf("triển khai tap %d chuoi %d (save_foundation type=expand_arc)", b.NextVolume, b.NextArc),
				Reason: "sườn chuoi tiếp theo chưa được triển khai",
			}
		case b.NeedsNewVolume:
			return &Instruction{
				Agent:  "architect_long",
				Task:   "đánh giá rồi gọi save_foundation type=append_volume（tiếp tục viết）hoặc type=complete_book（kết thúc toàn sách）",
				Reason: "cuối tap cần quyết định thêm tap mới hoặc kết thúc toàn sách",
			}
		}
	}

	// 12. Tiếp tục viết bình thường
	next := p.NextChapter()
	if next <= 0 {
		return nil
	}
	return &Instruction{
		Agent:   "writer",
		Task:    fmt.Sprintf("viết chương %d", next),
		Reason:  "viết tiếp chương tiếp theo",
		Chapter: next,
	}
}

// FormatMessage định dạng Instruction thành tin nhắn người dùng gửi cho Coordinator.
// Định dạng cố định, tiện cho prompt của Coordinator nhận diện và LLM phản hồi trực tiếp.
func FormatMessage(i *Instruction) string {
	return fmt.Sprintf(
		"[Host ra lệnh] Bước tiếp theo: gọi subagent(%s, %q)\nLý do: %s\nĐây là chỉ thị rõ ràng từ tầng quy trình, hãy thực hiện ngay, không cần gọi novel_context trước, không cần xuất suy luận trước.",
		i.Agent, i.Task, i.Reason,
	)
}
