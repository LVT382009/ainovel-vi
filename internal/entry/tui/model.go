package tui

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/voocel/ainovel-cli/internal/host"
	"github.com/voocel/ainovel-cli/internal/tools"
	"github.com/voocel/ainovel-cli/internal/utils"
)

const maxEvents = 500

// maxStreamRounds giới hạn số vòng giữ lại của bảng luồng. mỗi LLM call kết thúckích hoạt một lần streamClear
// mở vòng mới, writer đơn chương khoảng 3~5 vòng (agent header / suy nghĩ / draft / commit), 32 vòng khoảng bằng
// xem lại gần đây 6~10 chương luồng xuất. đã commit chương nội dung chính ghi xuống trong store/drafts, vượt quá sẽ bỏ để tránh
// mỗi token delta kích hoạt O(toàn văn) render lại. giới hạn bộ nhớ trạng thái ổn định khoảng 512KB, thấp hơn nhiều so với ngưỡng giật.
const maxStreamRounds = 32

type focusPane int

const (
	focusEvents focusPane = iota
	focusStream
	focusDetail
	focusState // thanh bên trạng thái bên trái (có thể cuộn)

	focusPaneCount // tổng số tiêu điểm, dùng cho Tab xoay vòng
)

type appMode int

const (
	modeNew appMode = iota // chờ người dùng nhập yêu cầu tiểu thuyết
	modeRunning // đang sáng tác (bao gồm lỗi dừng, nhập có thể khôi phục)
	modeDone // sáng tác hoàn thành
)

// thanh trên / hoạt động luồng dùng chung chuỗi khung spinner (bubbles.Spinner.MiniDot).
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// sự kiện luồng "đang thực hiện trong" hàng dùng riêng chuỗi khung spinner (bubbles.Spinner.Dot).
// 7 chấm + 1 khoảng trống xoay theo chiều kim đồng hồ dọc lưới 3x3, thị giác giống như tải vòng tròn hoàn chỉnh.
// dùng chỉ số khung độc lập + tick nhanh hơn, không ảnh hưởng đến nhịp thanh trên và hiệu ứng ngôi sao.
var toolSpinnerFrames = []string{"⣾", "⣽", "⣻", "⢿", "⡿", "⣟", "⣯", "⣷"}

// Model là trạng thái tầng cao nhất của TUI.
type Model struct {
	runtime *host.Host
	askBridge *askUserBridge
	askState *askUserState
	cocreate *cocreateState
	help *helpState
	modelSwitch *modelSwitchState
	report *reportState
	version string
	importer *importState
	importSeq int
	simulator *simulationState
	simSeq int
	compItems []commandPaletteItem
	compIdx int
	compActive bool
	snapshot host.UISnapshot
	events []host.Event
	eventIndex map[string]int // event.ID → chỉ mục m.events; loại gọi sự kiện khi đến cập nhật tại chỗ
	viewport viewport.Model // sự kiện流 viewport
	streamVP viewport.Model // viewport xuất luồng
	detailVP viewport.Model // viewport chi tiết bên phải
	stateVP viewport.Model // viewport thanh bên trạng thái bên trái (có thể cuộn)
	streamBuf *strings.Builder // bộ đệm tích lũy văn bản luồng
	streamRounds []string
	textarea textarea.Model
	width int
	height int
	autoScroll bool
	streamScroll bool // bảng luồng tự động theo dõi
	streamDirty bool // streamRounds có chưa làm mới delta; bởi streamFlushTick 60fps gộp
	lastKeyAt time.Time // thời gian nhấn phím không phải Enter lần trước; KeyEnter tiết lưu phòng dán \n luồng nhầm kích hoạt nộp
	inputHistory []string // lịch sử nhập đã nộp (loại trùng lặp: liền kề không lặp lại)
	historyIdx int // chỉ mục duyệt hiện tại; == len(inputHistory) nghĩa là "chưa duyệt, đang sửa bản nháp"
	historyDraft string // vào duyệt lịch sử trước lưu bản nháp, khi quay lại cuối khôi phục
	focusPane focusPane
	hoverPane focusPane
	hoverActive bool
	mode appMode
	startupMode startupMode
	cocreateSeq int
	reportSeq int
	err error
	spinnerIdx int
	toolSpinnerIdx int // chỉ số khung độc lập hàng sự kiện luồng đang thực hiện trong (150ms tick, không ảnh hưởng thanh trên/ngôi sao)
	cursorIdx int // chỉ số khung con trỏ luồng (tick độc lập)
	streamRound int // bộ đếm vòng xuất luồng
	quitPending bool // xác nhận thoát hai lần Ctrl+C
	abortPending bool // chờ Done quay lại tạm dừng thủ công
	mouseOff bool // true khi đã vô hiệu hóa báo cáo chuột, để người dùng tự nhiên kéo chọn trong sao chép; chuyển đổi lần nữa khôi phục
}

// NewModel tạo TUI Model.
func NewModel(rt *host.Host, bridge *askUserBridge, version string) Model {
	ta := textarea.New()
	ta.Placeholder = placeholderForNewMode(startupModeQuick)
	ta.CharLimit = 2000
	ta.SetHeight(1)
	// MaxHeight=6 để nhập siêu dài tự động wrap theo chiều rộng hiển thị thành nhiều dòng (giới hạn thị giác 6 dòng).
	ta.MaxHeight = 6
	ta.ShowLineNumbers = false
	ta.Focus()

	// mặc định Enter không xuống dòng (bởi handleEnterKey nộp);
	// chủ động xuống dòng gán lại vào ctrl+j (unix \n) và alt+enter (thói quen GUI).
	// tầng giao thức terminal không có cách phân biệt Shift+Enter với Enter, vì vậy không hỗ trợ Shift+Enter.
	ta.KeyMap.InsertNewline.SetKeys("ctrl+j", "alt+enter")

	vp := viewport.New(80, 20)
	vp.SetContent("")

	svp := viewport.New(80, 10)
	svp.SetContent("")

	dvp := viewport.New(40, 20)
	dvp.SetContent("")

	stvp := viewport.New(32, 20)
	stvp.SetContent("")

	return Model{
		runtime: rt,
		askBridge: bridge,
		version: strings.TrimSpace(version),
		autoScroll: true,
		streamScroll: true,
		mode: modeNew,
		startupMode: startupModeQuick,
		textarea: ta,
		viewport: vp,
		streamVP: svp,
		detailVP: dvp,
		stateVP: stvp,
		streamBuf: &strings.Builder{},
		eventIndex: make(map[string]int),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		textarea.Blink,
		listenEvents(m.runtime),
		listenAskUser(m.askBridge),
		listenDone(m.runtime),
		listenStream(m.runtime),
		tickSnapshot(m.runtime),
		bootstrapRuntime(m.runtime),
		tickSpinner(),
		tickToolSpinner(),
		tickCursor(),
		tickStreamFlush(),
	)
}

func (m *Model) paneAtMouse(x, y int) (focusPane, bool) {
	if m.width == 0 || m.height == 0 {
		return focusEvents, false
	}

	topH, _, bodyH := m.layoutHeights()
	if bodyH < 1 {
		return focusEvents, false
	}

	bodyStartY := topH
	bodyEndY := topH + bodyH
	if y < bodyStartY || y >= bodyEndY {
		return focusEvents, false
	}

	leftW := m.sidebarWidth()
	rightW := m.detailWidth()
	centerStartX := leftW
	rightStartX := m.width - rightW

	if x >= rightStartX {
		return focusDetail, true
	}
	if x < centerStartX {
		return focusState, true
	}

	eventH, _ := m.splitHeights(bodyH)
	if y-bodyStartY < eventH {
		return focusEvents, true
	}
	return focusStream, true
}

func (m *Model) paneHighlighted(pane focusPane) bool {
	if m.focusPane == pane {
		return true
	}
	return m.hoverActive && m.hoverPane == pane
}

// hasRunningEvent có tồn tại sự kiện chưa hoàn thành (spinner vẫn đang quay) loại gọi hay không.
// toolSpinnerTick dùng này xác định có đáng render lại hay không: không có running sự kiện thì khung spinner không ảnh hưởng xuất,
// cả refreshEventViewport là công việc không có hiệu quả xác định.
func (m *Model) hasRunningEvent() bool {
	for i := range m.events {
		if m.events[i].Running() {
			return true
		}
	}
	return false
}

// flushStreamIfDirty sẽ tích lũy streamRounds render vào viewport; đánh dấu là đã làm mới.
// trả về có thực sự làm mới hay không, để bên gọi quyết định có GotoBottom hay không.
func (m *Model) flushStreamIfDirty() bool {
	if !m.streamDirty {
		return false
	}
	m.refreshStreamViewport()
	m.streamDirty = false
	return true
}

// refreshEventViewport render lại nội dung luồng sự kiện và đặt viewport.
func (m *Model) refreshEventViewport() {
	centerW := m.eventFlowWidth()
	content := renderEventContent(m.events, centerW, m.toolSpinnerIdx)
	if activity := renderEventActivity(m.snapshot, m.spinnerIdx, centerW); activity != "" {
		if strings.TrimSpace(content) != "" {
			content += "\n" + activity
		} else {
			content = activity
		}
	}
	m.viewport.SetContent(content)
	if m.autoScroll {
		m.viewport.GotoBottom()
	}
}

func (m *Model) refreshStreamViewport() {
	cursor := ""
	if m.snapshot.IsRunning {
		cursor = renderStreamCursor(m.cursorIdx)
	}
	m.streamVP.SetContent(renderStreamContent(m.streamRounds, m.streamVP.Width, cursor))
}

func (m *Model) refreshDetailViewport() {
	rightW := m.detailWidth()
	if rightW <= 4 {
		return
	}
	m.detailVP.SetContent(renderDetailContent(m.snapshot, rightW-4))
}

// refreshStateViewport đưa nội dung thanh bên trạng thái bên trái làm mới vào viewport.
// nội dung thanh bên hoàn toàn từ snapshot phái sinh, nên khi ảnh chụp hoặc kích thước thay đổi đều phải làm mới lại.
func (m *Model) refreshStateViewport() {
	leftW := m.sidebarWidth()
	if leftW <= 4 {
		return
	}
	m.stateVP.SetContent(renderStateContent(m.snapshot, leftW-4))
}

// updateViewportSize theo kích thước cửa sổ hiện tại cập nhật kích thước viewport.
func (m *Model) updateViewportSize() {
	centerW := m.eventFlowWidth()
	rightW := m.detailWidth()
	bodyH := m.bodyHeight()
	eventH, streamH := m.splitHeights(bodyH)
	m.viewport.Width = centerW - 2
	m.viewport.Height = eventH - 1 // -1 là dòng header bảng sự kiện
	m.streamVP.Width = centerW - 2
	m.streamVP.Height = streamH - 1 // -1 là dòng header bảng luồng
	m.detailVP.Width = rightW - 2
	m.detailVP.Height = bodyH
	leftW := m.sidebarWidth()
	m.stateVP.Width = max(1, leftW-2)
	m.stateVP.Height = max(1, bodyH-2) // -2 là khoảng trắng Padding(1,1) trên dưới thanh trạng thái
}

// splitHeights tính toán phân bổ chiều cao luồng sự kiện và xuất luồng.
func (m *Model) splitHeights(bodyH int) (eventH, streamH int) {
	eventH = bodyH * 40 / 100
	if eventH < 3 {
		eventH = 3
	}
	streamH = bodyH - eventH - 1 // -1 为分隔线
	if streamH < 3 {
		streamH = 3
	}
	return
}

func (m *Model) inputWidth() int {
	if m.width == 0 {
		return 60
	}
	return m.width - 6 // border + padding + ký tự gợi ý "❯ "
}

func (m *Model) currentInputWidth() int {
	if m.cocreate != nil {
		return coCreateInputWidth(m.width, m.height)
	}
	return m.inputWidth()
}

// refitTextareaHeight theo nội dung hiện tại ước tính số dòng thị giác, động thái SetHeight.
// dòng thị giác = dòng logic (\n cắt) mỗi đoạn theo chiều rộng wrap sau tổng cộng. phối hợp MaxHeight=6
// thực hiện "nội dung siêu dài/chủ động xuống dòng tự động hiển thị nhiều dòng, tối đa 6 dòng".
func (m *Model) refitTextareaHeight() {
	w := m.textarea.Width()
	if w <= 0 {
		return
	}
	// chế độ共创 input cố định 1 dòng: nội dung nhiều dòng của textarea sẽ được textarea tự thân theo con trỏ
	// cuộn hiển thị. nếu không chiều cao inputBox theo nội dung thay đổi, sẽ khiến hội thoại thanh bên trái thu nhỏ,
	// input trôi dạt theo chiều dọc, phá hỏng ổn định bố cục.
	if m.cocreate != nil {
		m.textarea.SetHeight(1)
		return
	}
	text := m.textarea.Value()
	if text == "" {
		m.textarea.SetHeight(1)
		return
	}
	// trừ 2 cột dư thừa (textarea nội bộ prompt symbol + con trỏ), sai lệch hơn 1 dòng có thể chấp nhận.
	contentW := w - 2
	if contentW < 1 {
		contentW = 1
	}
	total := 0
	for line := range strings.SplitSeq(text, "\n") {
		lw := lipgloss.Width(line)
		if lw == 0 {
			total++
			continue
		}
		total += (lw + contentW - 1) / contentW
	}
	if total < 1 {
		total = 1
	}
	m.textarea.SetHeight(total) // SetHeight nội bộ按 MaxHeight clamp
}

// resizeTextarea đồng bộcài đặtchiều rộngvới基于内容chiều cao.
// thay thế các lời gọi SetWidth(currentInputWidth()) rải rác, đảm bảo khi chiều rộng thay đổi thì chiều cao theo kịp.
func (m *Model) resizeTextarea() {
	m.textarea.SetWidth(m.currentInputWidth())
	m.refitTextareaHeight()
}

// maxInputHistory giới hạn độ dài lịch sử, tránh tăng bộ nhớ phiên dài.
const maxInputHistory = 200

// pushInputHistory thêm nội dung đã nộp thành công vào lịch sử, liền kề loại trùng lặp. đồng bộ đặt lại chỉ mục duyệt.
func (m *Model) pushInputHistory(text string) {
	if text == "" {
		return
	}
	if n := len(m.inputHistory); n == 0 || m.inputHistory[n-1] != text {
		m.inputHistory = append(m.inputHistory, text)
		if len(m.inputHistory) > maxInputHistory {
			m.inputHistory = m.inputHistory[len(m.inputHistory)-maxInputHistory:]
		}
	}
	m.historyIdx = len(m.inputHistory)
	m.historyDraft = ""
}

// tryHistoryUp đi về lịch sử trước một bước; trả về có xử lý phím hay không.
// lần đầu vào duyệt lịch sử sẽ lưu nội dung textarea hiện tại làm bản nháp, khi quay lại cuối khôi phục.
// bên gọi cần tự xác định trong cảnh nhiều dòng có nên né hay không (để textarea xử lý di chuyển con trỏ trong dòng).
func (m *Model) tryHistoryUp() bool {
	if len(m.inputHistory) == 0 || m.historyIdx <= 0 {
		return false
	}
	if m.historyIdx == len(m.inputHistory) {
		m.historyDraft = m.textarea.Value()
	}
	m.historyIdx--
	m.textarea.SetValue(m.inputHistory[m.historyIdx])
	m.textarea.CursorEnd()
	m.refitTextareaHeight()
	return true
}

// tryHistoryDown đi về lịch sử sau một bước; khi đến cuối khôi phục bản nháp.
func (m *Model) tryHistoryDown() bool {
	if m.historyIdx >= len(m.inputHistory) {
		return false
	}
	m.historyIdx++
	if m.historyIdx == len(m.inputHistory) {
		m.textarea.SetValue(m.historyDraft)
		m.historyDraft = ""
	} else {
		m.textarea.SetValue(m.inputHistory[m.historyIdx])
	}
	m.textarea.CursorEnd()
	m.refitTextareaHeight()
	return true
}

// textareaIsMultiline nội dung textarea hiện tại có chứa chủ động xuống dòng hay không; dùng quyết định mũi tên lên/xuống đi lịch sử hay di chuyển trong dòng.
func (m *Model) textareaIsMultiline() bool {
	return strings.Contains(m.textarea.Value(), "\n")
}

// inputHints theo trạng thái hiện tại sinh văn bản gợi ý dưới cùng.
// cuối cùng thống nhất nối thêm copySuffix, để người dùng trong bất kỳ trạng thái không khẩn cấp nào cũng thấy phương thức chọn trong sao chép;
// khi chuột đã tắt hiển thị chữ đỏ nổi bật gợi ý, nhắc lần nữa nhấn phím khôi phục tương tác chuột.
func (m *Model) inputHints() string {
	dimStyle := lipgloss.NewStyle().Foreground(colorDim)
	if m.quitPending {
		return lipgloss.NewStyle().Foreground(lipgloss.Color("243")).Bold(true).Render("Press Ctrl+C again to exit")
	}
	// trang chào (modeNew) không bật báo cáo chuột, kéo chọn tự nhiên của terminal là có thể sao chép, không cần gợi ý Ctrl+R;
	// bàn làm việc mới bật báo cáo, sao chép cần Ctrl+R tạm thời đóng.
	suffix := " · Ctrl+R chuyển sang chế độ chọn trong sao chép"
	if m.mode == modeNew {
		suffix = ""
	}
	if m.mouseOff && m.mode != modeNew {
		// bàn làm việc thủ công chuyển sang chọn trong sao chép: dùng màu nhấn mạnh gợi ý hiện tại đang ở trạng thái "kéo chọn tự do trong", nhấn Ctrl+R khôi phục
		return lipgloss.NewStyle().Foreground(colorAccent).Bold(true).
			Render("✂ chế độ chọn trong sao chép: có thể kéo chọn trong văn bản sao chép · Ctrl+R thoát khôi phục tương tác chuột")
	}
	if m.cocreate != nil {
		scrollHint := " · Tab cuộn: hội thoại"
		if m.cocreate.focusPrompt {
			scrollHint = " · Tab cuộn: lệnh sáng tác"
		}
		switch {
		case m.cocreate.awaiting:
			return dimStyle.Render("chờ AI trả lời · Esc thoát共创" + scrollHint + suffix)
		case m.cocreate.canStart():
			startLabel := "Ctrl+S bắt đầu sáng tác"
			if m.cocreate.stage {
				startLabel = "Ctrl+S áp dụng và tiếp tục"
			}
			return dimStyle.Render("Enter gửi · " + startLabel + " · Esc thoát共创" + scrollHint + suffix)
		default:
			return dimStyle.Render("Enter gửi · Esc thoát共创" + scrollHint + suffix)
		}
	}
	if m.mode == modeNew {
		if m.startupMode == startupModeQuick {
			return dimStyle.Render("Tab chuyển chế độ khởi động · nhập / tìm kiếm lệnh · Enter trực tiếp bắt đầu sáng tác · Esc xóa nhập" + suffix)
		}
		return dimStyle.Render("Tab chuyểnkhởi độngmô hình · nhập / tìm kiếmlệnh · Enter bắt đầu共创hội thoại · Esc xóa sạchnhập" + suffix)
	}
	switch m.snapshot.RuntimeState {
	case "pausing":
		return dimStyle.Render("đang tạm dừng sáng tác · vui lòng chờ vòng hiện tại kết thúc" + suffix)
	case "paused":
		return dimStyle.Render("nhập / tìm kiếm lệnh · Enter tiếp tục sáng tác · Esc xóa nhập" + suffix)
	}
	return dimStyle.Render("nhập / tìm kiếm lệnh · nhấn/Tab chuyển bảng · ↑↓ cuộn · End nhảy cuối · Ctrl+L xóa màn hình · Esc tạm dừng · Enter gửi" + suffix)
}

func (m *Model) eventFlowWidth() int {
	if m.width == 0 {
		return 80
	}
	leftW := m.sidebarWidth()
	rightW := m.detailWidth()
	return m.width - leftW - rightW
}

func (m *Model) sidebarWidth() int {
	if m.width == 0 {
		return 32
	}
	return m.width * 23 / 100
}

func (m *Model) detailWidth() int {
	if m.width == 0 {
		return 40
	}
	return m.width * 27 / 100
}

func (m *Model) bodyHeight() int {
	_, _, bodyH := m.layoutHeights()
	return bodyH
}

func (m *Model) currentSpinnerFrame() string {
	if !m.snapshot.IsRunning {
		return ""
	}
	return spinnerFrames[m.spinnerIdx%len(spinnerFrames)]
}

func (m *Model) outputDir() string {
	if m.runtime == nil {
		return ""
	}
	return m.runtime.Dir()
}

func defaultSteerPlaceholder() string {
	return "nhậpkịch bản干预，例如:把感情线提trước到第4章"
}

func (m *Model) syncRuntimePlaceholder() {
	if m.mode != modeRunning || m.cocreate != nil {
		return
	}
	switch m.snapshot.RuntimeState {
	case "completed":
		m.textarea.Placeholder = "sáng tácđãhoàn thành"
	case "pausing":
		m.textarea.Placeholder = "正在tạm dừngsáng tác..."
	case "paused":
		m.textarea.Placeholder = "sáng tácđãtạm dừng，nhập任意内容tiếpsáng tác"
	default:
		if !m.snapshot.IsRunning {
			m.textarea.Placeholder = "đang chạytrong断，nhập任意内容khôi phụcsáng tác"
		} else {
			m.textarea.Placeholder = defaultSteerPlaceholder()
		}
	}
}

func (m *Model) renderBottomBar() string {
	inputBox := renderInputBox(
		m.textarea.View(),
		m.inputHints(),
		m.snapshot,
		m.outputDir(),
		m.width,
	)
	if m.mode != modeNew || m.cocreate != nil {
		return inputBox
	}
	return renderStartupModeBar(m.width, m.startupMode) + "\n" + inputBox
}

func (m *Model) layoutHeights() (topH, inputH, bodyH int) {
	if m.width == 0 || m.height == 0 {
		return 1, 4, 20
	}
	topH = lipgloss.Height(renderTopBar(m.snapshot, m.width, m.currentSpinnerFrame(), m.version))
	inputH = lipgloss.Height(m.renderBottomBar())
	bodyH = m.height - topH - inputH
	if bodyH < 3 {
		bodyH = 3
	}
	return
}

func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return "tảitrong..."
	}
	if m.width < 100 {
		return lipgloss.NewStyle().
			Width(m.width).Height(m.height).
			AlignHorizontal(lipgloss.Center).
			AlignVertical(lipgloss.Center).
			Render("终端chiều rộngkhông足，请至少mở rộng到 100 列")
	}
	if m.askState != nil {
		return renderAskUserModal(m.width, m.height, m.askState)
	}
	if m.cocreate != nil {
		return renderCoCreateModal(m.width, m.height, m.cocreate, errorText(m.err), m.textarea.View(), m.spinnerIdx, m.quitPending)
	}
	if m.help != nil {
		return renderHelpModal(m.width, m.height, m.help)
	}
	if m.report != nil {
		return renderReportModal(m.width, m.height, m.report)
	}
	if m.importer != nil {
		return renderImportModal(m.width, m.height, m.importer)
	}
	if m.simulator != nil {
		return renderSimulationModal(m.width, m.height, m.simulator)
	}

	topBar := renderTopBar(m.snapshot, m.width, m.currentSpinnerFrame(), m.version)
	inputBox := m.renderBottomBar()
	_, inputH, bodyH := m.layoutHeights()

	var body string
	if m.mode == modeNew {
		errMsg := ""
		if m.err != nil {
			errMsg = m.err.Error()
		}
		body = renderWelcome(m.width, bodyH, errMsg, m.startupMode)
	} else {
		leftW := m.sidebarWidth()
		rightW := m.detailWidth()
		centerW := m.width - leftW - rightW
		eventH, streamH := m.splitHeights(bodyH)

		if m.viewport.Width != centerW-2 || m.viewport.Height != eventH-1 {
			m.viewport.Width = centerW - 2
			m.viewport.Height = eventH - 1 // -1 là dòng header bảng sự kiện
		}
		if m.streamVP.Width != centerW-2 || m.streamVP.Height != streamH-1 {
			m.streamVP.Width = centerW - 2
			m.streamVP.Height = streamH - 1 // -1 là dòng header bảng luồng
		}

		eventFlow := renderEventFlowViewport(m.viewport, centerW, eventH, m.paneHighlighted(focusEvents))
		streamPanel := renderStreamPanel(m.streamVP, centerW, streamH, m.paneHighlighted(focusStream), m.snapshot.IsRunning, m.spinnerIdx)
		center := lipgloss.JoinVertical(lipgloss.Left, eventFlow, streamPanel)

		left := renderStatePanel(m.stateVP, leftW, bodyH, m.paneHighlighted(focusState))
		right := renderDetailPanel(m.detailVP, rightW, bodyH, m.paneHighlighted(focusDetail))
		body = lipgloss.JoinHorizontal(lipgloss.Top, left, center, right)
	}

	view := lipgloss.JoinVertical(lipgloss.Left, topBar, body, inputBox)

	// 弹窗覆盖叠加:浮在 body 底部上方，khôngtác độngbố cục
	if m.modelSwitch != nil {
		commandBar := renderModelSwitchBar(m.width, m.modelSwitch)
		view = overlayAboveInput(view, commandBar, inputH)
	} else if m.compActive {
		commandBar := renderCommandPalette(m.width, m.compItems, m.compIdx)
		view = overlayAboveInput(view, commandBar, inputH)
	}
	return view
}

// sendCoCreate khởi xướng一轮共创yêu cầu，thống nhấtxử lý reqID,textarea,placeholder.
func (m *Model) sendCoCreate() tea.Cmd {
	m.cocreateSeq++
	m.cocreate.reqID = m.cocreateSeq
	m.cocreate.awaiting = true
	m.resizeTextarea()
	m.textarea.Placeholder = placeholderForCoCreate(m.cocreate)
	m.textarea.Blur()
	return runCoCreate(m.runtime, m.cocreate)
}

func (m Model) handleCoCreateKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.cocreate == nil {
		return m, nil
	}
	state := m.cocreate

	// 键盘 ↑↓/PgUp/PgDn/Home/End cuộn;Tab 在左hội thoại栏 ↔ 右sáng tác指令栏间chuyểncuộn焦点
	// (mặc định左栏，用户回看phần chính).欢迎页đã关鼠标上报以保留原生复制，右栏tràn时靠 Tab
	// 切焦点sau用键盘滚.左栏:上滚关 follow，滚到底重开 follow(流式跟随).
	switch msg.Type {
	case tea.KeyTab:
		state.focusPrompt = !state.focusPrompt
		return m, nil
	case tea.KeyUp, tea.KeyPgUp:
		if state.focusPrompt {
			var cmd tea.Cmd
			state.promptVP, cmd = state.promptVP.Update(msg)
			return m, cmd
		}
		state.convFollow = false
		var cmd tea.Cmd
		state.convVP, cmd = state.convVP.Update(msg)
		return m, cmd
	case tea.KeyDown, tea.KeyPgDown:
		if state.focusPrompt {
			var cmd tea.Cmd
			state.promptVP, cmd = state.promptVP.Update(msg)
			return m, cmd
		}
		var cmd tea.Cmd
		state.convVP, cmd = state.convVP.Update(msg)
		if state.convVP.AtBottom() {
			state.convFollow = true
		}
		return m, cmd
	case tea.KeyHome:
		if state.focusPrompt {
			state.promptVP.GotoTop()
			return m, nil
		}
		state.convFollow = false
		state.convVP.GotoTop()
		return m, nil
	case tea.KeyEnd:
		if state.focusPrompt {
			state.promptVP.GotoBottom()
			return m, nil
		}
		state.convFollow = true
		state.convVP.GotoBottom()
		return m, nil
	case tea.KeyEsc:
		return m.exitCoCreate()
	}

	// chờ AI 回复时biên tập类(ký tựnhập/退格/光标/Ctrl+U/多行xuống dòng)放行 — — 
	// 用户能在 AI 思考期间预nhập下一句.nộp类屏蔽下沉到各 case nội bộ，
	// 让 Enter 节流先于 awaiting 屏蔽 — — 这样粘贴 \n 残片仍能补空格.

	switch msg.Type {
	case tea.KeyCtrlS:
		if state.awaiting {
			return m, nil
		}
		if !state.canStart() {
			return m, nil
		}
		// phễu共创:把"tiếp theo方向 brief"注入并khôi phụcsáng tác，回到đang chạy台.
		if state.stage {
			draft := state.draftPrompt()
			m.cocreate = nil
			m.err = nil
			m.resizeTextarea()
			m.textarea.Placeholder = defaultSteerPlaceholder()
			return m, tea.Batch(resumeFromCoCreate(m.runtime, draft), m.textarea.Focus())
		}
		// 冷khởi động共创:用整理好sáng tác指令bắt đầusáng tác.
		plan, err := state.buildPlan()
		if err != nil {
			m.err = err
			return m, nil
		}
		state.awaiting = true
		m.textarea.Blur()
		return m, startRuntime(m.runtime, plan)
	case tea.KeyEnter:
		// Alt+Enter → chủ độngxuống dòng，让 textarea.Update 接管(KeyMap.InsertNewline đã绑此键)
		if msg.Alt {
			break
		}
		// với上一次ký tự按键khoảng cách过短 → 视为粘贴流 \n 残片:补空格代替nộp.
		// phải在 awaiting 屏蔽之trước判断 — — 否则 awaiting 期间粘贴 \n 残片会được屏蔽，
		// 导致 "abc\ndef" được吞成 "abcdef"，với base đường dẫn语义khôngnhất quán.
		if !m.lastKeyAt.IsZero() && time.Since(m.lastKeyAt) < 50*time.Millisecond {
			var cmd tea.Cmd
			m.textarea, cmd = m.textarea.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{' '}})
			m.refitTextareaHeight()
			return m, cmd
		}
		// 真正nộp意图:awaiting 期间屏蔽(không能đồng thời发yêu cầu)
		if state.awaiting {
			return m, nil
		}
		text := utils.CleanInputLine(m.textarea.Value())
		if text == "" {
			return m, nil
		}
		m.err = nil
		state.appendUser(text)
		m.textarea.Reset()
		m.refitTextareaHeight()
		cmd := m.sendCoCreate()
		return m, cmd
	case tea.KeyCtrlU:
		m.textarea.Reset()
		m.refitTextareaHeight()
		return m, nil
	}

	// 数字键 1/2/3 在 textarea 为空且有đề nghị时 → 填入对应đề nghị(khônggửi，可biên tập).
	// 仅在空nhập框时chặn，避免tác động用户chủ động打数字.awaiting 时đề nghịkhông展示，
	// 这里也không có需额外判断(state.suggestions 为空即bỏ qua).
	if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 && !state.awaiting {
		if r := msg.Runes[0]; r >= '1' && r <= '3' {
			if strings.TrimSpace(m.textarea.Value()) == "" {
				if sugs := state.suggestions(); int(r-'0') <= len(sugs) {
					m.textarea.SetValue(sugs[r-'1'])
					m.refitTextareaHeight()
					return m, nil
				}
			}
		}
	}

	// 常规nhậpchuyển tiếp给 textarea
	if msg.Type == tea.KeyRunes && (containsSGRFragment(string(msg.Runes)) || isCSILeak(msg.Runes)) {
		return m, nil
	}
	var ok bool
	if msg, ok = cleanHumanKeyRunes(msg); !ok {
		return m, nil
	}
	if msg.Type == tea.KeyRunes {
		m.lastKeyAt = time.Now()
	}
	var cmd tea.Cmd
	m.textarea, cmd = m.textarea.Update(msg)
	m.refitTextareaHeight()
	return m, cmd
}

// exitCoCreate thoát共创mô hình，bỏ进行trong LLM yêu cầu，khôi phụcnhập框trạng thái.
func (m Model) exitCoCreate() (tea.Model, tea.Cmd) {
	if m.cocreate.cancel != nil {
		m.cocreate.cancel()
	}
	stage := m.cocreate.stage
	initial := m.cocreate.initialInput()
	m.cocreate = nil
	m.resizeTextarea()
	// phễu共创bỏ:清chiếmđánh dấu,保持tạm dừng，回到đang chạy台nhập态(không回填合成开场).
	if stage {
		m.textarea.SetValue("")
		m.textarea.Placeholder = defaultSteerPlaceholder()
		return m, tea.Batch(cancelCoCreate(m.runtime), fetchSnapshot(m.runtime), m.textarea.Focus())
	}
	m.textarea.SetValue(initial)
	m.textarea.Placeholder = placeholderForNewMode(m.startupMode)
	return m, m.textarea.Focus()
}

func (m Model) handleAskUserKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.askState == nil {
		return m, nil
	}
	state := m.askState
	q := state.currentQuestion()

	if state.typing {
		switch msg.Type {
		case tea.KeyEsc:
			state.cancelCurrentTyping()
			return m, nil
		case tea.KeyEnter:
			if state.finishCurrentAnswer() {
				state.submit()
				m.askState = nil
				return m, m.textarea.Focus()
			}
			return m, nil
		case tea.KeyBackspace, tea.KeyCtrlH:
			if state.input != "" {
				_, size := utf8.DecodeLastRuneInString(state.input)
				state.input = state.input[:len(state.input)-size]
			}
			return m, nil
		default:
			if msg.Type == tea.KeyRunes {
				state.input += utils.CleanInputRunes(msg.Runes)
			}
			return m, nil
		}
	}

	switch msg.Type {
	case tea.KeyEsc:
		// đóng弹窗，trả về空答案
		state.request.resultCh <- askUserResult{
			resp: &tools.AskUserResponse{
				Answers: make(map[string]string),
				Notes: make(map[string]string),
			},
		}
		m.askState = nil
		return m, m.textarea.Focus()
	case tea.KeyUp:
		state.moveCursor(-1)
	case tea.KeyDown:
		state.moveCursor(1)
	case tea.KeySpace:
		if q.MultiSelect {
			state.toggleSelection()
			if state.cursor == len(q.Options) && !state.selected[state.cursor] {
				state.input = ""
			}
		}
	case tea.KeyEnter:
		if q.MultiSelect {
			if state.cursor == len(q.Options) {
				state.toggleSelection()
				if state.selected[state.cursor] {
					state.typing = true
				}
				return m, nil
			}
			if len(state.selected) == 0 {
				state.toggleSelection()
			}
		}
		if state.finishCurrentAnswer() {
			state.submit()
			m.askState = nil
			return m, m.textarea.Focus()
		}
	}
	return m, nil
}

// overlayAboveInput sẽ overlay 浮动叠加在 base 视图底部(inputBox 上方)，
// không改变tổng thểbố cụcchiều cao.仅覆盖 overlay 卡片自身chiều rộng，右侧透出底层内容.
func overlayAboveInput(base, overlay string, inputLineCount int) string {
	baseLines := strings.Split(base, "\n")
	overLines := strings.Split(strings.TrimRight(overlay, "\n"), "\n")

	endY := len(baseLines) - inputLineCount
	startY := endY - len(overLines)
	if startY < 0 {
		startY = 0
	}

	for i, ol := range overLines {
		y := startY + i
		if y >= 0 && y < endY {
			olW := lipgloss.Width(ol)
			// 截掉基线左侧 olW 个可见ký tự，nối overlay + còn lại右侧内容
			right := ansi.TruncateLeft(baseLines[y], olW, "")
			baseLines[y] = ol + right
		}
	}
	return strings.Join(baseLines, "\n")
}

// isCSILeak phát hiện KeyRunes 是否为 CSI 转义chuỗirò rỉ残片.
// 终端gửi方向键 \x1b[A 时，快速按键可能导致chuỗi拆分:
// \x1b đượcphân tích为 Escape，"[" 或 "[A" 作为 KeyRunes rò rỉ到 textarea.
func isCSILeak(runes []rune) bool {
	if len(runes) == 0 || runes[0] != '[' {
		return false
	}
	for _, r := range runes[1:] {
		if (r >= '0' && r <= '9') || r == ';' ||
			(r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || r == '~' {
			continue
		}
		return false
	}
	return true
}

// containsSGRFragment phát hiệnvăn bản是否chứa SGR 鼠标chuỗi残片("<数字;数字;" mô hình).
func containsSGRFragment(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		j := i + 1
		if j >= len(s) || s[j] < '0' || s[j] > '9' {
			continue
		}
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j < len(s) && s[j] == ';' {
			return true
		}
	}
	return false
}

func cleanHumanKeyRunes(msg tea.KeyMsg) (tea.KeyMsg, bool) {
	if msg.Type != tea.KeyRunes {
		return msg, true
	}
	cleaned := utils.CleanInputRunes(msg.Runes)
	if cleaned == "" {
		return msg, false
	}
	msg.Runes = []rune(cleaned)
	return msg, true
}
