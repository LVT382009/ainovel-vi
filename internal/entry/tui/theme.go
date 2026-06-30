package tui

import "github.com/charmbracelet/lipgloss"

// chủ đề色板 — 暖调书tập气
// AdaptiveColor: Light = 亮底色值, Dark = 暗底色值
//
// thiết kế原则:Light 一档ổn địnhkhông动(亮底đã调出hài lònghiệu quả);Dark 一档thống nhất比 Light
// 提亮 ~25% lightness,略升饱和，bảo đảm暗底有足够so sánh度(colorDim 之trước #6b6355
// 在 #1c1c1c 黑底上几乎không可见，分隔线/bổ trợ文字全消失).
//
// colorAccent2 暗底từ #7a9e7e 改为青绿 #5fb8a3，跟 colorSuccess "khỏe绿"拉
// 开 — 之trước两者完全同色，让 architect agent 色标和"高命trong"喜悦感混淆.
// bodyTextColor 是"trong性nội dung chính"trước景chiến lược:
// - 暗色终端 → NoColor，kế thừa终端mặc địnhtrước景，避免我们硬塞 #e8e0d0 米白在用户自配
// 暖底/冷底chủ đề上撞色(用户实测暗底mặc định色更耐读).
// - 亮色终端 → 用 colorText Light 档(深棕 #3d3529)，保留品牌暖调;
// 亮底mặc định黑色so sánh度太硬，原本调过深棕在亮底视觉更柔和.
//
// AdaptiveColor hai đầu都phải给màu值，没有"không có色"档，所以这里khởi động时判一次背景，
// 之sau所有概览值/chươngnội dung chính/lệnhmô tả等"trong性nội dung chính"thống nhấttham chiếu bodyTextColor.
var bodyTextColor lipgloss.TerminalColor = func() lipgloss.TerminalColor {
	if lipgloss.HasDarkBackground() {
		return lipgloss.NoColor{}
	}
	return lipgloss.Color("#3d3529")
}()

var (
	colorText = lipgloss.AdaptiveColor{Light: "#3d3529", Dark: "#e8e0d0"}
	colorDim = lipgloss.AdaptiveColor{Light: "#8a7e6b", Dark: "#8a8175"}
	colorMuted = lipgloss.AdaptiveColor{Light: "#7a7060", Dark: "#b8b09c"}
	colorAccent = lipgloss.AdaptiveColor{Light: "#b8860b", Dark: "#e5b449"}
	colorAccent2 = lipgloss.AdaptiveColor{Light: "#3d7a42", Dark: "#5fb8a3"}
	colorRunning = lipgloss.AdaptiveColor{Light: "#6f8641", Dark: "#b5d075"}
	colorSuccess = lipgloss.AdaptiveColor{Light: "#3d7a42", Dark: "#7ec488"}
	colorError = lipgloss.AdaptiveColor{Light: "#b5433a", Dark: "#e07060"}
	colorReview = lipgloss.AdaptiveColor{Light: "#b07530", Dark: "#e09b5a"}
	colorContext = lipgloss.AdaptiveColor{Light: "#6b5a9e", Dark: "#a890d8"}
	colorTool = lipgloss.AdaptiveColor{Light: "#3a7a8a", Dark: "#7ec5d8"}
)

// trạng tháinhãnmàuánh xạ
var statusColors = map[string]lipgloss.AdaptiveColor{
	"READY": colorDim,
	"PAUSING": colorAccent,
	"PAUSED": colorAccent,
	"RUNNING": colorRunning,
	"REVIEW": colorReview,
	"REWRITE": colorReview,
	"COMPLETE": colorSuccess,
	"ERROR": colorError,
}

// trạng thái展示:图标 + trong文nhãn.vớitổng thể暖调chủ đềnhất quán，避免实心色块突兀.
// RUNNING icon 留空，由 spinner frame độngđệm，让động感融入trạng thái指示本身.
var statusDisplay = map[string]struct {
	icon string
	label string
}{
	"READY": {"○", "sẵn sàng"},
	"RUNNING": {"", "đang chạytrong"},
	"REVIEW": {"◆", "xem xét"},
	"REWRITE": {"◆", "返工"},
	"COMPLETE": {"●", "hoàn thành"},
	"PAUSED": {"⏸", "tạm dừng"},
	"PAUSING": {"⏸", "tạm dừngtrong"},
	"ERROR": {"✕", "lỗi"},
}

// sự kiệnphân loạimàuánh xạ
var categoryColors = map[string]lipgloss.AdaptiveColor{
	"DISPATCH": colorAccent,
	"DONE": colorSuccess,
	"TOOL": colorTool,
	"SYSTEM": colorAccent,
	"USER": colorAccent2,
	"REVIEW": colorReview,
	"CHECK": colorSuccess,
	"ERROR": colorError,
	"AGENT": colorMuted,
	"CONTEXT": colorContext,
	"COMPACT": colorContext,
}

// cơ bảnkiểu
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

	// fieldValueStyle / cardContentStyle 用 bodyTextColor — — 概览区值(đang chạy态,
	// đãhoàn thànhchương数,字数等),đại cương条目,nhân vật列表,chươngtóm tắt等"trong性nội dung chính内容"
	// 在暗底跟随终端mặc địnhtrước景色(避免硬塞米白撞chủ đề)，亮底走深棕保留暖调.
	// 语义性强phần tử(标题,nổi bật值,trạng thái,lỗi,命trong率染色等)仍走 colorAccent /
	// colorError 等chủ đề色.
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
