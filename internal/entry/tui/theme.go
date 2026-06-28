package tui

import "github.com/charmbracelet/lipgloss"

// Bảng màu chủ đề — sắc ấm học vị
// AdaptiveColor: Light = giá nền sáng, Dark = giá nền tối
//
// Nguyên tắc thiết kế: Light giữ nguyên (nền sáng đã điều chỉnh hiệu quả ưng ý);
// Dark nhất quán tăng ~25% lightness so với Light, hơi tăng saturation,
// đảm bảo nền tối có đủ độ tương phản (colorDim trước đây #6b6355
// trên nền đen #1c1c1c gần như không thấy, đường phân cách/chữ phụ trợ biến mất).
//
// colorAccent2 nền tối đổi từ #7a9e7e sang xanh lá #5fb8a3, tách biệt với
// "xanh khỏe mạnh" của colorSuccess — trước đây cả hai hoàn toàn cùng màu,
// khiến màu nhãn architect agent và cảm giác vui vẻ "tỷ lệ trúng cao" bị nhầm lẫn.
//
// bodyTextColor là chiến lược tiền cảnh cho "văn bản trung tính":
//   - Terminal tối → NoColor, kế thừa tiền cảnh mặc định của terminal,
//     tránh nhét #e8e0d0 trắng kem vào theme nền ấm/lạnh người dùng tự cài
//     (người dùng thực tế đo nền tối mặc định dễ đọc hơn).
//   - Terminal sáng → dùng Light của colorText (nâu đậm #3d3529), giữ sắc ấm thương hiệu;
//     nền sáng mặc định đen tương phản quá cứng, nâu đậm đã điều chỉnh
//     trên nền sáng thị giác mềm hơn.
//
// AdaptiveColor cả hai phía phải cung cấp giá trị màu, không có mức "không màu",
// nên ở đây lúc khởi động xác định nền một lần,
// sau đó tất cả giá trị tổng quan/văn bản chương/mô tả lệnh
// thuộc "văn bản trung tính" đều tham chiếu bodyTextColor.
var bodyTextColor lipgloss.TerminalColor = func() lipgloss.TerminalColor {
	if lipgloss.HasDarkBackground() {
		return lipgloss.NoColor{}
	}
	return lipgloss.Color("#3d3529")
}()

var (
	colorText    = lipgloss.AdaptiveColor{Light: "#3d3529", Dark: "#e8e0d0"}
	colorDim     = lipgloss.AdaptiveColor{Light: "#8a7e6b", Dark: "#8a8175"}
	colorMuted   = lipgloss.AdaptiveColor{Light: "#7a7060", Dark: "#b8b09c"}
	colorAccent  = lipgloss.AdaptiveColor{Light: "#b8860b", Dark: "#e5b449"}
	colorAccent2 = lipgloss.AdaptiveColor{Light: "#3d7a42", Dark: "#5fb8a3"}
	colorRunning = lipgloss.AdaptiveColor{Light: "#6f8641", Dark: "#b5d075"}
	colorSuccess = lipgloss.AdaptiveColor{Light: "#3d7a42", Dark: "#7ec488"}
	colorError   = lipgloss.AdaptiveColor{Light: "#b5433a", Dark: "#e07060"}
	colorReview  = lipgloss.AdaptiveColor{Light: "#b07530", Dark: "#e09b5a"}
	colorContext = lipgloss.AdaptiveColor{Light: "#6b5a9e", Dark: "#a890d8"}
	colorTool    = lipgloss.AdaptiveColor{Light: "#3a7a8a", Dark: "#7ec5d8"}
)

// Ánh xạ màu nhãn trạng thái
var statusColors = map[string]lipgloss.AdaptiveColor{
	"READY":    colorDim,
	"PAUSING":  colorAccent,
	"PAUSED":   colorAccent,
	"RUNNING":  colorRunning,
	"REVIEW":   colorReview,
	"REWRITE":  colorReview,
	"COMPLETE": colorSuccess,
	"ERROR":    colorError,
}

// Hiển thị trạng thái: icon + nhãn tiếng Việt. Phù hợp theme ấm tổng thể, tránh khối màu quá nổi bật.
// Icon RUNNING để trống, do spinner frame điền động, để cảm giác động hòa vào chính chỉ báo trạng thái.
var statusDisplay = map[string]struct {
	icon  string
	label string
}{
	"READY":    {"○", "Sẵn sàng"},
	"RUNNING":  {"", "Đang chạy"},
	"REVIEW":   {"◆", "Xem xét"},
	"REWRITE":  {"◆", "Viết lại"},
	"COMPLETE": {"●", "Hoàn thành"},
	"PAUSED":   {"⏸", "Tạm dừng"},
	"PAUSING":  {"⏸", "Đang tạm dừng"},
	"ERROR":    {"✕", "Lỗi"},
}

// Ánh xạ màu phân loại sự kiện
var categoryColors = map[string]lipgloss.AdaptiveColor{
	"DISPATCH": colorAccent,
	"DONE":     colorSuccess,
	"TOOL":     colorTool,
	"SYSTEM":   colorAccent,
	"USER":     colorAccent2,
	"REVIEW":   colorReview,
	"CHECK":    colorSuccess,
	"ERROR":    colorError,
	"AGENT":    colorMuted,
	"CONTEXT":  colorContext,
	"COMPACT":  colorContext,
}

// Kiểu cơ bản
var (
	baseBorder = lipgloss.RoundedBorder()

	topBarStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Padding(0, 1)

	statusIconStyle = lipgloss.NewStyle().
			Bold(true)

	statusLabelStyle = lipgloss.NewStyle().
				Foreground(colorText)

	panelTitleStyle = lipgloss.NewStyle().
			Foreground(colorAccent).
			Bold(true)

	fieldLabelStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Width(10)

	// fieldValueStyle / cardContentStyle dùng bodyTextColor — giá vùng tổng quan
	// (trạng thái chạy, số chuong đã hoàn thành, số từ, v.v.), mục đại cuong, danh sách
	// nhan vat, tóm tắt chuong v.v. thuộc "nội dung văn bản trung tính"
	// trên nền tối theo mặc định terminal (tránh nhét trắng kem cản theme), nền sáng đi nâu đậm giữ sắc ấm.
	// Phần tử mang tính ngữ nghĩa mạnh (tiêu đề, giá trị nổi bật, trạng thái, lỗi,
	// tỷ lệ trúng được tô màu v.v.) vẫn đi colorAccent / colorError v.v. màu chủ đề.
	fieldValueStyle = lipgloss.NewStyle().Foreground(bodyTextColor)

	highlightValueStyle = lipgloss.NewStyle().
				Foreground(colorAccent).
				Bold(true)

	contextUsageMetaStyle = lipgloss.NewStyle().
				Foreground(colorDim)

	cardTitleStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Italic(true)

	cardContentStyle = lipgloss.NewStyle().Foreground(bodyTextColor)
)
