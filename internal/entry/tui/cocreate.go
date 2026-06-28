package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"github.com/ainovel-vi/ainovel-cli/internal/entry/startup"
	"github.com/ainovel-vi/ainovel-cli/internal/host"
)

type startupMode int

const (
	startupModeQuick     startupMode = iota
	startupModeCoCreate
)

func (m startupMode) label() string {
	switch m {
	case startupModeCoCreate:
		return "Đồng sáng tạo"
	default:
		return "Bắt đầu nhanh"
	}
}

func (m startupMode) subtitle() string {
	switch m {
	case startupModeCoCreate:
		return "Trò chuyện với AI để làm rõ trước, sau đó bắt đầu sáng tạo"
	default:
		return "Nhập một câu để bắt đầu viết ngay"
	}
}

func placeholderForNewMode(mode startupMode) string {
	switch mode {
	case startupModeCoCreate:
		return "Nhập ý tưởng cốt lõi của bạn, Enter để bắt đầu đồng sáng tạo với AI"
	default:
		return "Nhập yêu cầu tiểu thuyết, Enter để bắt đầu sáng tạo ngay"
	}
}

func placeholderForCoCreate(state *cocreateState) string {
	if state == nil {
		return placeholderForNewMode(startupModeCoCreate)
	}
	switch {
	case state.awaiting:
		return "AI đang sắp xếp yêu cầu của bạn..."
	case state.canStart():
		if state.stage {
			return "Tiếp tục bổ sung, hoặc nhấn Ctrl+S để áp dụng hướng và tiếp tục sáng tạo"
		}
		return "Tiếp tục bổ sung, hoặc nhấn Ctrl+S để bắt đầu sáng tạo"
	default:
		return "Tiếp tục bổ sung yêu cầu, Enter để gửi cho AI"
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}

type cocreateState struct {
	session      *startup.CoCreateSession
	stage        bool          // true=đồng sáng tạo giai đoạn (lên kế hoạch hướng đi tiếp theo trong khi chạy); false=đồng sáng tạo khởi động (làm rõ yêu cầu trước khi khởi động)
	awaiting     bool
	reqID        int
	cancel       context.CancelFunc // Huỷ yêu cầu LLM hiện tại
	deltaCh      chan cocreateStreamItem
	doneCh       chan cocreateDoneMsg
	convVP       viewport.Model
	promptVP     viewport.Model
	convFollow   bool  // true: nội dung phát trực tuyến tự động cuộn xuống đáy; người dùng cuộn lên thì đặt false để dừng theo dõi
	// focusPrompt quyết định ↑↓/PgUp/PgDn/Home/End cuộn cột nào: false=cột hội thoại bên trái (mặc định),
	// true=cột chỉ lệnh sáng tạo bên phải. Trang chào mừng đã tắt báo cáo chuột (giữ sao chép gốc), cột bên phải tràn dùng Tab chuyển tiêu điểm rồi cuộn bàn phím.
	focusPrompt  bool
}

func newCoCreateState(initial string) *cocreateState {
	makeVP := func() viewport.Model {
		vp := viewport.New(0, 0)
		vp.MouseWheelEnabled = true
		vp.MouseWheelDelta = 3
		return vp
	}
	return &cocreateState{
		session:    startup.NewCoCreateSession(strings.TrimSpace(initial)),
		awaiting:   true,
		convVP:     makeVP(),
		promptVP:   makeVP(),
		convFollow: true,
	}
}

// stageCoCreateOpener là câu mở đầu đồng sáng tạo giai đoạn do hệ thống tổng hợp, gửi cho LLM
// như lượt user trong kickoff, để trợ chủ động mở cuộc thay vì đợi người dùng nói trước.
const stageCoCreateOpener = "Tôi tạm dừng một chút, muốn cùng bạn lên kế hoạch cho hướng đi tiếp theo."

// stageCoCreateSystemLine là cách hiển thị trung tính của câu mở đầu trong UI: câu mở đầu bản chất
// là do hệ thống tổng hợp, người dùng không thực sự nhập, nên không ngụy tạo thành phát ngôn
// "bạn", thay vào đó dùng dòng hệ thống giao tiếp ngữ cảnh (nó vẫn gửi cho LLM bằng
// stageCoCreateOpener, xem xử lý đặc biệt i==0 trong renderCoCreateConversationPanel).
const stageCoCreateSystemLine = "Đã tạm dừng sáng tạo, vào giai đoạn đồng sáng tạo — AI sẽ kết hợp tiến độ câu chuyện hiện tại để cùng bạn lên kế hoạch hướng đi tiếp theo."

// newStageCoCreateState tạo trạng thái đồng sáng tạo giai đoạn: dùng câu mở đầu seed và đánh dấu stage,
// khiến runCoCreate đi StageCoCreateStream, Ctrl+S đi ResumeFromCoCreate.
func newStageCoCreateState() *cocreateState {
	s := newCoCreateState(stageCoCreateOpener)
	s.stage = true
	return s
}

func (s *cocreateState) appendUser(text string) {
	s.session.AppendUser(text)
}

func (s *cocreateState) apply(reply host.CoCreateReply) {
	s.awaiting = false
	s.session.ApplyReply(reply)
}

func (s *cocreateState) applyDelta(kind, text string) {
	s.session.ApplyDelta(kind, text)
}

func (s *cocreateState) canStart() bool {
	return s.session.CanStart()
}

func (s *cocreateState) initialInput() string {
	return s.session.InitialInput()
}

func (s *cocreateState) streamReply() string {
	return s.session.StreamReply()
}

func (s *cocreateState) draftPrompt() string {
	return s.session.DraftPrompt()
}

func (s *cocreateState) ready() bool {
	return s.session.Ready()
}

func (s *cocreateState) suggestions() []string {
	return s.session.Suggestions()
}

func (s *cocreateState) buildPlan() (startup.Plan, error) {
	return s.session.BuildPlan()
}

func renderStartupModeBar(width int, mode startupMode) string {
	quick := renderStartupModePill(mode == startupModeQuick, "Bắt đầu nhanh")
	cocreate := renderStartupModePill(mode == startupModeCoCreate, "Đồng sáng tạo")
	title := lipgloss.NewStyle().
		Foreground(colorAccent).
		Bold(true).
		Render("Chế độ khởi động")
	divider := lipgloss.NewStyle().
		Foreground(colorDim).
		Render("·")
	line := title + " " + divider + " " + quick + "  " + cocreate
	return lipgloss.NewStyle().
		Width(width).
		Padding(0, 1).
		Render(line)
}

func renderStartupModePill(active bool, label string) string {
	style := lipgloss.NewStyle().Padding(0, 1)
	if active {
		style = style.Foreground(lipgloss.Color("#1c1a14")).Background(colorAccent).Bold(true)
	} else {
		style = style.Foreground(colorMuted)
	}
	return style.Render(label)
}

// coCreateColumns cắt vùng nội dung modal thành hai cột trái phải.
// Cột trái chứa hội thoại và ô nhập (xếp dọc), cột phải chứa bản nháp chỉ lệnh sáng tạo; tổng bằng chiều rộng nội dung modal.
func coCreateColumns(bodyW int) (leftW, rightW int) {
	leftW = bodyW * 58 / 100
	if leftW < 42 {
		leftW = bodyW / 2
	}
	rightW = bodyW - leftW
	if rightW < 28 {
		rightW = 28
		leftW = bodyW - rightW
	}
	return leftW, rightW
}

func renderCoCreateBody(width, height int, state *cocreateState, errMsg, inputView string, spinnerFrame int) string {
	if state == nil {
		return ""
	}
	leftW, rightW := coCreateColumns(width)

	// Viền phải do container leftCol bên ngoài vẽ, xuyên suốt từ trên cùng xuống dưới cùng body;
	// conversation / suggestions / input đều không vẽ viền phải riêng. input vẫn là khung bo tròn đầy đủ,
	// mỗi bên trái phải 1 cột margin căn lề với padding của conversation, trông nhất quán với khoảng cách hai bên viền.
	// Trong chế độ đồng sáng tạo, textarea cố định 1 dòng (xem nhánh model.refitTextareaHeight),
	// chiều cao input = 1 (textarea) + 2 (viền trên/dưới) = 3 dòng, không bao giờ trôi dạt.
	innerW := leftW - 1 // Dành 1 cột cho viền dọc phải bên ngoài

	inputBox := lipgloss.NewStyle().
		Width(innerW-6). // -2 margin -2 padding -2 border
		Border(baseBorder).
		BorderForeground(colorDim).
		Padding(0, 1).
		Margin(0, 1).
		Render(inputView)

	suggestionsBox := renderCoCreateSuggestions(innerW, state)
	suggestionsH := 0
	if suggestionsBox != "" {
		suggestionsH = lipgloss.Height(suggestionsBox)
	}

	convH := height - lipgloss.Height(inputBox) - suggestionsH
	if convH < 4 {
		convH = 4
	}

	convPanel := renderCoCreateConversationPanel(innerW, convH, state, errMsg, spinnerFrame)

	var stack string
	if suggestionsBox == "" {
		stack = lipgloss.JoinVertical(lipgloss.Left, convPanel, inputBox)
	} else {
		stack = lipgloss.JoinVertical(lipgloss.Left, convPanel, suggestionsBox, inputBox)
	}

	leftCol := lipgloss.NewStyle().
		Border(baseBorder, false, true, false, false).
		BorderForeground(colorDim).
		Render(stack)

	rightPanel := renderCoCreatePromptPanel(rightW, height, state)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftCol, rightPanel)
}

// extractReplyForDisplay cắt đoạn <reply>...</reply> từ nội dung lịch sử assistant.
// Các thẻ khác (<draft>/<ready>/<suggestions>) là trường giao thức cho mô hình lượt tiếp theo, không nên phơi trần cho người dùng.
// Khi mô hình tuân thủ một phần (thiếu thẻ mở <reply>), phần từ đầu đến </reply> hoặc thẻ mở tiếp theo đều tính là reply.
// Khi hoàn toàn không chứa thẻ nào (đường diễn degraded), trả về nguyên bản.
func extractReplyForDisplay(content string) string {
	rest := content
	if rIdx := strings.Index(content, "<reply>"); rIdx >= 0 {
		rest = content[rIdx+len("<reply>"):]
	}
	if cIdx := strings.Index(rest, "</reply>"); cIdx >= 0 {
		return strings.TrimSpace(rest[:cIdx])
	}
	cut := len(rest)
	for _, mark := range []string{"<draft>", "<ready>", "<suggestions>"} {
		if idx := strings.Index(rest, mark); idx >= 0 && idx < cut {
			cut = idx
		}
	}
	if cut == len(rest) && !strings.Contains(content, "<") {
		return content
	}
	return strings.TrimSpace(rest[:cut])
}

// renderCoCreateSuggestions hiển thị các gợi ý AI phía trên ô nhập. Khi đang awaiting hoặc không có gợi ý,
// trả về chuỗi rỗng để layout tự thu gọn không để dòng trống. Tối đa 3 gợi ý, chọn bằng phím số 1/2/3.
func renderCoCreateSuggestions(width int, state *cocreateState) string {
	if state == nil || state.awaiting {
		return ""
	}
	sugs := state.suggestions()
	if len(sugs) == 0 {
		return ""
	}
	if len(sugs) > 3 {
		sugs = sugs[:3]
	}

	digits := []string{"❶", "❷", "❸"}
	digitStyle := lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	bodyStyle := lipgloss.NewStyle().Foreground(colorMuted)
	hintStyle := lipgloss.NewStyle().Foreground(colorDim).Italic(true)

	lines := []string{hintStyle.Render("Gợi ý AI (nhấn phím số để điền vào ô nhập):")}
	for i, s := range sugs {
		lines = append(lines, digitStyle.Render(digits[i]+" ")+bodyStyle.Render(strings.TrimSpace(s)))
	}

	// Căn lề với margin/padding trái phải của inputBox: trái 2 cột (margin1+padding1), phải tương tự.
	return lipgloss.NewStyle().
		Width(width-2).
		Padding(0, 2).
		Render(strings.Join(lines, "\n"))
}

func coCreateModalSize(width, height int) (boxW, boxH int) {
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 24
	}
	boxW = minInt(maxInt(width*76/100, 88), width-4)
	boxH = minInt(maxInt(height*72/100, 22), height-4)
	if boxW < 64 {
		boxW = maxInt(width-2, 42)
	}
	if boxH < 14 {
		boxH = maxInt(height-2, 12)
	}
	return boxW, boxH
}

// coCreateInputWidth tính chiều rộng ký tự thực tế có thể nhập của textarea.
// Trang trí cột trái: viền dọc phải bên ngoài 1 + margin trái phải input 2 + viền 2 + padding 2 = 7 cột;
// textarea chính có prompt+cursor chiếm 2 cột; nên textareaW = leftW - 9.
func coCreateInputWidth(width, height int) int {
	boxW, _ := coCreateModalSize(width, height)
	bodyW := boxW - 4
	leftW, _ := coCreateColumns(bodyW)
	inputW := leftW - 9
	if inputW < 20 {
		inputW = 20
	}
	return inputW
}

func renderCoCreateModal(width, height int, state *cocreateState, errMsg, inputView string, spinnerFrame int, quitPending bool) string {
	if state == nil {
		return ""
	}

	boxW, boxH := coCreateModalSize(width, height)

	// title / subtitle / hint đặt ngoài modal (trên và dưới căn giữa), để bên trong modal
	// hoàn toàn giao cho body — viền dọc phải cột trái và cột phải xuyên suốt từ trên xuống dưới modal.
	// modal thực tế chiếm = boxH (nội dung) + 2 (padding 1*2) + 2 (viền) = boxH+4 dòng;
	// toàn bộ stack = title(1) + subtitle(1) + trống(1) + modal(boxH+4) + trống(1) + hint(1) = boxH+9.
	// Do đó giảm boxH 5 dòng ngân sách cho trang trí ngoài modal, tránh tràn terminal.
	contentH := boxH - 5
	if contentH < 10 {
		contentH = 10
	}

	titleText, subtitleText := "Đồng sáng tạo", "Trò chuyện làm rõ yêu cầu trước, sau đó bắt đầu sáng tạo"
	if state.stage {
		titleText, subtitleText = "Đồng sáng tạo giai đoạn", "Lên kế hoạch hướng đi tiếp theo, rồi tiếp tục sáng tạo"
	}
	headerStyle := lipgloss.NewStyle().Width(boxW).AlignHorizontal(lipgloss.Center)
	title := headerStyle.Foreground(colorMuted).Bold(true).Render(titleText)
	subtitle := headerStyle.Foreground(colorDim).Italic(true).Render(subtitleText)

	var hintLine string
	hintStyle := lipgloss.NewStyle().Width(boxW).AlignHorizontal(lipgloss.Center)
	if quitPending {
		// quitPending nhất quán với inputHints(); nếu không modal đồng sáng tạo sẽ che thanh dưới,
		// người dùng không cảm nhận được "nhấn Ctrl+C thêm lần nữa".
		hintLine = hintStyle.Foreground(lipgloss.Color("243")).Bold(true).Render("Press Ctrl+C again to exit")
	} else {
		hintLine = hintStyle.Foreground(colorDim).Italic(true).Render(coCreateHint(state))
	}

	body := renderCoCreateBody(boxW-4, contentH, state, errMsg, inputView, spinnerFrame)
	box := lipgloss.NewStyle().
		Width(boxW).
		Height(contentH).
		Border(baseBorder).
		BorderForeground(colorAccent).
		Padding(1, 2).
		Render(body)

	stack := lipgloss.JoinVertical(lipgloss.Center, title, subtitle, "", box, "", hintLine)
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, stack)
}

// coCreateHint sinh gợi ý phím tắt ngắn gọn theo trạng thái, tránh trùng lặp ngữ nghĩa với placeholder.
func coCreateHint(state *cocreateState) string {
	switch {
	case state == nil:
		return "Enter gửi · Esc thoát"
	case state.awaiting:
		return "AI đang trả lời · ↑↓ cuộn hội thoại · cuộn chỉ lệnh · Esc thoát"
	case state.canStart():
		action := "Ctrl+S bắt đầu sáng tạo"
		if state.stage {
			action = "Ctrl+S áp dụng và tiếp tục"
		}
		return "Enter tiếp tục bổ sung · " + action + " · ↑↓ cuộn hội thoại · cuộn chỉ lệnh · Esc thoát"
	default:
		return "Enter gửi · ↑↓ cuộn hội thoại · cuộn chỉ lệnh · Esc thoát"
	}
}

func renderCoCreateConversationPanel(width, height int, state *cocreateState, errMsg string, spinnerFrame int) string {
	// Không vẽ viền riêng — viền dọc phải do container leftCol bên ngoài vẽ thống nhất.
	// Tổng chiều rộng cột = width; style.Width = contentW = width-2; sau Padding(0,1) vùng nội dung = contentW-2.
	// Trong dòng còn phải trừ tiền tố 2 cột như "▌ " / "  ", nếu không sau wrap mỗi dòng + tiền tố sẽ tràn 2 cột,
	// kích hoạt ngắt dòng vật lý terminal — lipgloss vẫn nghĩ chiều cao modal cố định, nhưng terminal thực tế render cao hơn,
	// khi thinking phát liên tục sẽ biểu hiện viền ngoài "rung độ cao". Nên wrapW = contentW - 4.
	contentW := width - 2
	if contentW < 12 {
		contentW = 12
	}
	wrapW := max(12, contentW-4)

	userRole := lipgloss.NewStyle().Foreground(colorAccent2).Bold(true).Render("Bạn")
	aiRole := lipgloss.NewStyle().Foreground(colorAccent).Bold(true).Render("AI")
	userBody := lipgloss.NewStyle().Foreground(colorAccent2)
	aiBody := lipgloss.NewStyle().Foreground(bodyTextColor)
	thinkingStyle := lipgloss.NewStyle().Foreground(colorDim).Italic(true)
	thinkingTag := lipgloss.NewStyle().Foreground(colorDim).Bold(true).Render("AI suy nghĩ")

	sysStyle := lipgloss.NewStyle().Foreground(colorDim).Italic(true)

	var lines []string
	for i, item := range state.session.History() {
		isUser := item.Role != "assistant"
		// Câu mở đầu do hệ thống tổng hợp trong đồng sáng tạo giai đoạn (luôn là history[0] dạng tin nhắn user)
		// hiển thị bằng dòng hệ thống trung tính, không ngụy tạo thành nhập liệu người dùng;
		// nó vẫn gửi cho LLM như lượt user kickoff.
		if isUser && state.stage && i == 0 {
			for j, line := range wrapStreamText(stageCoCreateSystemLine, wrapW) {
				prefix := "· "
				if j > 0 {
					prefix = "  "
				}
				lines = append(lines, sysStyle.Render(prefix+line))
			}
			lines = append(lines, "")
			continue
		}
		if isUser {
			lines = append(lines, userRole)
			for _, line := range wrapStreamText(strings.TrimSpace(item.Content), wrapW) {
				// Render cả dòng một lần, tránh ANSI control bleed ở chỗ nối reset màu tiền tố và màu nội văn.
				lines = append(lines, userBody.Render("▌ "+line))
			}
		} else {
			lines = append(lines, aiRole)
			// Trong history, assistant lưu Raw bốn đoạn đầy đủ (dùng cho ngữ cảnh mô hình), UI chỉ hiển thị đoạn [REPLY].
			display := extractReplyForDisplay(item.Content)
			for _, line := range wrapStreamText(strings.TrimSpace(display), wrapW) {
				lines = append(lines, aiBody.Render("  "+line))
			}
		}
		lines = append(lines, "")
	}

	if state.awaiting {
		if t := state.session.StreamThinking(); t != "" {
			lines = append(lines, thinkingTag)
			for _, line := range wrapStreamText(t, wrapW) {
				lines = append(lines, thinkingStyle.Render("  "+line))
			}
			lines = append(lines, "")
		}
		if state.streamReply() != "" {
			lines = append(lines, aiRole)
			for _, line := range wrapStreamText(state.streamReply(), wrapW) {
				lines = append(lines, aiBody.Render("  "+line))
			}
			lines = append(lines, "")
		}
		// Trang trí sparkle: để người dùng luôn thấy "AI đang hoạt động"
		lines = append(lines, strings.TrimLeft(renderEventSparkle(spinnerFrame, contentW), " "))
	}
	if errMsg != "" {
		lines = append(lines, "")
		lines = append(lines, lipgloss.NewStyle().Foreground(colorError).Render("! "+errMsg))
	}

	// Dùng viewport thay vì truncate thủ công, để người dùng có thể cuộn xem lại.
	// Chiều cao vp = chiều cao panel - 1 dòng tiêu đề. Sau SetContent nếu người dùng đang ở đáy,
	// tự động cuộn xuống mới nhất (theo dõi phát trực tuyến); người dùng cuộn lên thì tắt convFollow và dừng theo dõi.
	vpH := height - 1
	if vpH < 1 {
		vpH = 1
	}
	if state.convVP.Width != contentW || state.convVP.Height != vpH {
		state.convVP.Width = contentW
		state.convVP.Height = vpH
	}
	state.convVP.SetContent(strings.Join(lines, "\n"))
	if state.convFollow {
		state.convVP.GotoBottom()
	}

	style := lipgloss.NewStyle().
		Width(contentW).
		Height(height).
		Padding(0, 1)
	return style.Render(panelTitleStyle.Render(":: Hội thoại đồng sáng tạo") + "\n" + state.convVP.View())
}

func renderCoCreatePromptPanel(width, height int, state *cocreateState) string {
	readyLabel := "Đã có thể bắt đầu sáng tạo"
	if state.stage {
		readyLabel = "Đã có thể áp dụng và tiếp tục"
	}
	status := lipgloss.NewStyle().Foreground(colorDim).Render("Đang tiếp tục hội thoại")
	if state.ready() {
		status = lipgloss.NewStyle().Foreground(colorAccent).Render(readyLabel)
	}
	if state.awaiting {
		status = lipgloss.NewStyle().Foreground(colorMuted).Italic(true).Render("AI đang sắp xếp")
	}

	// Chiều rộng nội dung = tổng chiều rộng cột - 2 (padding 0,1 chiếm 2 cột, không có border).
	contentW := width - 2
	if contentW < 8 {
		contentW = 8
	}

	emptyHint := "AI sẽ liên tục sắp xếp tại đây một chỉ lệnh cuối cùng có thể vào sáng tạo ngay."
	panelTitle := ":: Chỉ lệnh sáng tạo hiện tại"
	if state.stage {
		emptyHint = "AI sẽ liên tục sắp xếp tại đây bản tóm tắt hướng cho giai đoạn tiếp theo."
		panelTitle = ":: Hướng đi tiếp theo"
	}
	text := strings.TrimSpace(state.draftPrompt())
	if text == "" {
		text = lipgloss.NewStyle().Foreground(colorDim).Italic(true).Render(emptyHint)
	} else {
		text = renderMarkdownPreview(text, max(12, contentW-2))
	}
	vpHeight := height - 5
	if vpHeight < 3 {
		vpHeight = 3
	}
	if state.promptVP.Width != contentW || state.promptVP.Height != vpHeight {
		state.promptVP.Width = contentW
		state.promptVP.Height = vpHeight
	}
	state.promptVP.MouseWheelEnabled = true
	state.promptVP.SetContent(text)

	hint := ""
	if state.promptVP.TotalLineCount() > state.promptVP.VisibleLineCount() {
		switch {
		case state.promptVP.AtTop():
			hint = "↓ Vẫn còn nội dung bên dưới, cuộn hoặc PgDn để xem"
		case state.promptVP.AtBottom():
			hint = "↑ Vẫn còn nội dung bên trên, cuộn hoặc PgUp để xem"
		default:
			hint = "↑↓ Có thể tiếp tục cuộn để xem"
		}
	}

	style := lipgloss.NewStyle().
		Width(contentW).
		Height(height).
		Padding(0, 1)

	body := panelTitleStyle.Render(panelTitle) + "\n" + status + "\n\n" + state.promptVP.View()
	if hint != "" {
		body += "\n\n" + lipgloss.NewStyle().
			Width(contentW).
			AlignHorizontal(lipgloss.Center).
			Foreground(colorDim).
			Italic(true).
			Render(hint)
	}
	return style.Render(body)
}

func renderMarkdownPreview(text string, width int) string {
	lines := strings.Split(strings.ReplaceAll(strings.TrimSpace(text), "\r\n", "\n"), "\n")
	if len(lines) == 0 {
		return ""
	}

	h1Style := lipgloss.NewStyle().Foreground(colorAccent).Bold(true)
	h2Style := lipgloss.NewStyle().Foreground(colorAccent2).Bold(true)
	h3Style := lipgloss.NewStyle().Foreground(colorMuted).Bold(true)
	bulletStyle := lipgloss.NewStyle().Foreground(colorAccent2).Bold(true)
	codeStyle := lipgloss.NewStyle().Foreground(colorMuted).Italic(true)

	var out []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			out = append(out, "")
			continue
		}

		switch {
		case strings.HasPrefix(line, "# "):
			title := strings.TrimSpace(strings.TrimPrefix(line, "# "))
			out = append(out, h1Style.Render(title))
		case strings.HasPrefix(line, "## "):
			title := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			out = append(out, h2Style.Render(title))
		case strings.HasPrefix(line, "### "):
			title := strings.TrimSpace(strings.TrimPrefix(line, "### "))
			out = append(out, h3Style.Render(title))
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			body := strings.TrimSpace(line[2:])
			wrapped := wrapStreamText(body, max(8, width-4))
			for i, item := range wrapped {
				if i == 0 {
					out = append(out, bulletStyle.Render("• ")+cardContentStyle.Render(item))
				} else {
					out = append(out, "  "+cardContentStyle.Render(item))
				}
			}
		case isOrderedMarkdownItem(line):
			prefix, body := splitOrderedMarkdownItem(line)
			wrapped := wrapStreamText(body, max(8, width-len(prefix)-2))
			for i, item := range wrapped {
				if i == 0 {
					out = append(out, bulletStyle.Render(prefix+" ")+cardContentStyle.Render(item))
				} else {
					out = append(out, strings.Repeat(" ", len(prefix)+1)+cardContentStyle.Render(item))
				}
			}
		case strings.HasPrefix(line, "> "):
			body := strings.TrimSpace(strings.TrimPrefix(line, "> "))
			for _, item := range wrapStreamText(body, max(8, width-4)) {
				out = append(out, codeStyle.Render("│ "+item))
			}
		default:
			for _, item := range wrapStreamText(line, width) {
				out = append(out, cardContentStyle.Render(item))
			}
		}
	}
	return strings.Join(out, "\n")
}

func isOrderedMarkdownItem(line string) bool {
	if len(line) < 3 {
		return false
	}
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && i+1 < len(line) && line[i] == '.' && line[i+1] == ' '
}

func splitOrderedMarkdownItem(line string) (prefix, body string) {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) {
		return "", strings.TrimSpace(line)
	}
	return line[:i+1], strings.TrimSpace(line[i+2:])
}
