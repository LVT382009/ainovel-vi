package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/viewport"
	"github.com/charmbracelet/lipgloss"
	"github.com/voocel/ainovel-cli/internal/entry/startup"
	"github.com/voocel/ainovel-cli/internal/host"
)

type startupMode int

const (
	startupModeQuick startupMode = iota
	startupModeCoCreate
)

func (m startupMode) label() string {
	switch m {
	case startupModeCoCreate:
		return "Cùng sáng tạo quy hoạch"
	default:
		return "Bắt đầu nhanh"
	}
}

func (m startupMode) subtitle() string {
	switch m {
	case startupModeCoCreate:
		return "Trước cùng AI hội thoại làm rõ, rồi bắt đầu sáng tác"
	default:
		return "Một câu trực tiếp bắt đầu viết"
	}
}

func placeholderForNewMode(mode startupMode) string {
	switch mode {
	case startupModeCoCreate:
		return "Nhập ý tưởng cốt lõi của bạn, Enter bắt đầu cùng AI sáng tạo"
	default:
		return "Nhập một câu nhu cầu tiểu thuyết, Enter trực tiếp bắt đầu sáng tác"
	}
}

func placeholderForCoCreate(state *cocreateState) string {
	if state == nil {
		return placeholderForNewMode(startupModeCoCreate)
	}
	switch {
	case state.awaiting:
		return "AI đang tổng hợp yêu cầu của bạn..."
	case state.canStart():
		if state.stage {
			return "Tiếp bổ sung, hoặc Ctrl+S áp dụng hướng và tiếp sáng tác"
		}
		return "Tiếp bổ sung, hoặc Ctrl+S bắt đầu sáng tác"
	default:
		return "Tiếp bổ sung yêu cầu, Enter gửi cho AI"
	}
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return strings.TrimSpace(err.Error())
}

type cocreateState struct {
	session *startup.CoCreateSession
	stage bool // true=phễu cùng sáng tạo(đang chạy trong quy hoạch tiếp theo hướng); false=lạnh khởi động cùng sáng tạo(khởi động trước làm rõ nhu cầu)
	awaiting bool
	reqID int
	cancel context.CancelFunc // bỏhiện tại LLM yêu cầu
	deltaCh chan cocreateStreamItem
	doneCh chan cocreateDoneMsg
	convVP viewport.Model
	promptVP viewport.Model
	convFollow bool // true: nội dung luồng tự động cuộn xuống đáy; người dùng cuộn lên sau đặt false dừng theo dõi
	// focusPrompt quyết định ↑↓/PgUp/PgDn/Home/End cuộn cột nào: false=cột hội thoại bên trái(mặc định),
	// true=cột lệnh sáng tác bên phải. Trang chào đã tắt báo chuột(giữ nguyên sao chép gốc), cột bên phải tràn dựa Tab chuyển tiêu điểm sau cuộn bàn phím.
	focusPrompt bool
}

func newCoCreateState(initial string) *cocreateState {
	makeVP := func() viewport.Model {
		vp := viewport.New(0, 0)
		vp.MouseWheelEnabled = true
		vp.MouseWheelDelta = 3
		return vp
	}
	return &cocreateState{
		session: startup.NewCoCreateSession(strings.TrimSpace(initial)),
		awaiting: true,
		convVP: makeVP(),
		promptVP: makeVP(),
		convFollow: true,
	}
}

// stageCoCreateOpener là cụm từ mở đầu tổng hợp cùng sáng tạo, gửi cho LLM như vòng người dùng kickoff,
// để trợ thủ dựa "nên sự trạng thái hiện tại" chủ động mở cuộc, mà không phải hội thoại trống chờ người dùng nói trước.
const stageCoCreateOpener = "Tôi tạm dừng một chút, muốn cùng bạn quy hoạch hướng tiếp theo."

// stageCoCreateSystemLine là chuỗi mở đầu này trình bày trung tính trong UI: câu mở bản chất là do hệ thống tổng hợp,
// người dùng chưa thực sự gửi, nên không ngụy trang thành "bạn" phát ngôn, đổi sang dòng hệ thống giao phó ngữ cảnh (nó vẫn lấy stageCoCreateOpener
// gửi cho LLM, xem renderCoCreateConversationPanel i==0 phán đoán đặc biệt).
const stageCoCreateSystemLine = "đã tạm dừng sáng tác, vào phễu cùng sáng tạo -- AI sẽ kết hợp tiến độ hiện tại, cùng bạn quy hoạch hướng tiếp theo."

// newStageCoCreateState tạo trạng thái phễu cùng sáng tạo: seed câu mở và đánh dấu stage, khi runCoCreate đi
// StageCoCreateStream, Ctrl+S đi ResumeFromCoCreate.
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
	cocreate := renderStartupModePill(mode == startupModeCoCreate, "Cùng sáng tạo quy hoạch")
	title := lipgloss.NewStyle().
		Foreground(colorAccent).
		Bold(true).
		Render("khởi độngmô hình")
	divider := lipgloss.NewStyle().
		Foreground(colorDim).
		Render("·")
	line := title + " " + divider + " " + quick + " " + cocreate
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

// coCreateColumns cắt vùng nội dung modal thành hai cột trái phải theo chiều rộng.
// Cột trái chứa hội thoại với ô nhập (chồng lên xuống), cột phải chứa lệnh sáng tác nháp; tổng bằng chiều rộng nội dung modal.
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

	// Viền phải do leftCol container ngoài vẽ, xuyên suốt từ đỉnh đến đáy body; conversation / suggestions /
	// input đều không vẽ viền phải của mình. Input vẫn là khung góc tròn đầy đủ, trái phải mỗi bên 1 cột margin với
	// conversation padding căn, trông như với khoảng cách viền hai bên nhất quán.
	// Trong mô hình cùng sáng tạo, textarea cố định 1 dòng (xem model.refitTextareaHeight nhánh),
	// input chiều cao = 1 (textarea) + 2 (viền trên/dưới) = 3 dòng, vĩnh viễn không trôi dạt.
	innerW := leftW - 1 // dành 1 cột cho viền dọc phải của lớp ngoài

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

// extractReplyForDisplay từ nội dung lịch sử assistant cắt ra đoạn <reply>...</reply>.
// Các nhãn khác (<draft>/<ready>/<suggestions>) là giao ước trường cho model vòng sau xem, không nên bày trần cho người dùng.
// Khi model nửa tuân thủ (lộ tag mở <reply>), từ đầu đến </reply> hoặc tag mở tiếp theo đều tính là reply.
// Khi hoàn toàn không chứa bất kỳ nhãn nào (đường dẫn hạ cấp) thì trả về nguyên dạng.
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

// renderCoCreateSuggestions hiển thị dòng đề nghị AI phía trên ô nhập. Khi đang awaiting hoặc không có đề nghị
// trả về chuỗi rỗng, để layout tự động sụp đổ không để dòng trống. Số đề nghị nhiều nhất 3, nhấn phím số 1/2/3 để chọn trong đó.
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

	lines := []string{hintStyle.Render("AI đề nghị (nhấn phím số để điền vào ô nhập):")}
	for i, s := range sugs {
		lines = append(lines, digitStyle.Render(digits[i]+" ")+bodyStyle.Render(strings.TrimSpace(s)))
	}

	// với inputBox margin/padding trái phải căn: trái 2 cột (margin1+padding1), phải tương tự.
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

// coCreateInputWidth tính ra chiều rộng ký tự thực tế textarea có thể nhập.
// Trang trí cột trái: viền dọc phải lớp ngoài 1 + input margin trái phải 2 + viền 2 + padding 2 = 7 cột;
// riêng textarea prompt+cursor chiếm 2 cột; nên textareaW = leftW - 9.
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

	// title / subtitle / hint đặt ở ngoài modal (phía trên với phía dưới căn giữa), để nội bộ modal
	// hoàn toàn giao cho body -- viền dọc phải cột trái với cột phải từ đỉnh modal xuyên suốt đến đáy.
	// modal thực tế chiếm = boxH (nội dung) + 2 (padding 1*2) + 2 (viền) = boxH+4 dòng;
	// tổng thể stack = title(1) + subtitle(1) + trống(1) + modal(boxH+4) + trống(1) + hint(1) = boxH+9.
	// Nên trừ boxH 5 dòng ngân sách cho trang trí ngoài modal, tránh tràn terminal.
	contentH := boxH - 5
	if contentH < 10 {
		contentH = 10
	}

	titleText, subtitleText := "Quy hoạch cùng sáng tạo", "Trước làm rõ nhu cầu, rồi bắt đầu sáng tác"
	if state.stage {
		titleText, subtitleText = "Phễu cùng sáng tạo", "Quy hoạch hướng tiếp theo, rồi tiếp sáng tác"
	}
	headerStyle := lipgloss.NewStyle().Width(boxW).AlignHorizontal(lipgloss.Center)
	title := headerStyle.Foreground(colorMuted).Bold(true).Render(titleText)
	subtitle := headerStyle.Foreground(colorDim).Italic(true).Render(subtitleText)

	var hintLine string
	hintStyle := lipgloss.NewStyle().Width(boxW).AlignHorizontal(lipgloss.Center)
	if quitPending {
		// quitPending với inputHints() nhất quán; nếu không modal cùng sáng tạo sẽ che thanh đáy, người dùng cảm nhận không được "nhấn thêm Ctrl+C lần nữa".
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

// coCreateHint dựa theo trạng thái tạo gợi ý phím tắt ngắn, tránh lặp lại ngữ nghĩa với placeholder.
func coCreateHint(state *cocreateState) string {
	switch {
	case state == nil:
		return "Enter gửi · Esc thoát"
	case state.awaiting:
		return "AI đang trả lời · ↑↓ cuộn hội thoại · cuộn chuột cuộn lệnh · Esc thoát"
	case state.canStart():
		action := "Ctrl+S bắt đầusáng tác"
		if state.stage {
			action = "Ctrl+S áp dụng và tiếp"
		}
		return "Enter tiếp bổ sung · " + action + " · ↑↓ cuộn hội thoại · cuộn chuột cuộn lệnh · Esc thoát"
	default:
		return "Enter gửi · ↑↓ cuộn hội thoại · cuộn chuột cuộn lệnh · Esc thoát"
	}
}

func renderCoCreateConversationPanel(width, height int, state *cocreateState, errMsg string, spinnerFrame int) string {
	// không vẽ viền của mình -- viền dọc phải do leftCol container ngoài thống nhất vẽ.
	// Tổng chiều rộng cột = width; style.Width = contentW = width-2; Padding(0,1) sau vùng nội dung = contentW-2.
	// Trong dòng còn phải trừ tiền tố 2 cột như "▌ " / " ", nếu không wrap sau mỗi dòng + tiền tố sẽ tràn vùng nội dung 2 cột,
	// kích hoạt gãy dòng vật lý terminal -- lipgloss vẫn cho rằng chiều cao modal cố định, nhưng terminal thực tế vẽ chiều cao thêm,
	// khi luồng thinking liên tục kích hoạt thì biểu hiện là viền ngoài "chiều cao rung lắc". Nên wrapW = contentW - 4.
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
		// Phễu cùng sáng tạo tổng hợp mở đầu (luôn là tin nhắn user history[0]) hiển thị bằng dòng hệ thống trung tính,
		// không ngụy trang thành người dùng nhập; nó vẫn gửi cho LLM như vòng user kickoff.
		if isUser && state.stage && i == 0 {
			for j, line := range wrapStreamText(stageCoCreateSystemLine, wrapW) {
				prefix := "· "
				if j > 0 {
					prefix = " "
				}
				lines = append(lines, sysStyle.Render(prefix+line))
			}
			lines = append(lines, "")
			continue
		}
		if isUser {
			lines = append(lines, userRole)
			for _, line := range wrapStreamText(strings.TrimSpace(item.Content), wrapW) {
				// Cả dòng Render một lần, tránh tiền tố màu reset với nội dung chính màu nối chỗ ANSI control character bleed.
				lines = append(lines, userBody.Render("▌ "+line))
			}
		} else {
			lines = append(lines, aiRole)
			// Trong history assistant lưu đầy đủ bốn đoạn Raw (cho model ngữ cảnh dùng), UI chỉ hiển đoạn [REPLY].
			display := extractReplyForDisplay(item.Content)
			for _, line := range wrapStreamText(strings.TrimSpace(display), wrapW) {
				lines = append(lines, aiBody.Render(" "+line))
			}
		}
		lines = append(lines, "")
	}

	if state.awaiting {
		if t := state.session.StreamThinking(); t != "" {
			lines = append(lines, thinkingTag)
			for _, line := range wrapStreamText(t, wrapW) {
				lines = append(lines, thinkingStyle.Render(" "+line))
			}
			lines = append(lines, "")
		}
		if state.streamReply() != "" {
			lines = append(lines, aiRole)
			for _, line := range wrapStreamText(state.streamReply(), wrapW) {
				lines = append(lines, aiBody.Render(" "+line))
			}
			lines = append(lines, "")
		}
		// trang trí sparkle: để người dùng luôn thấy "AI đang làm việc"
		lines = append(lines, strings.TrimLeft(renderEventSparkle(spinnerFrame, contentW), " "))
	}
	if errMsg != "" {
		lines = append(lines, "")
		lines = append(lines, lipgloss.NewStyle().Foreground(colorError).Render("! "+errMsg))
	}

	// Dùng viewport thay cho truncate thủ công, để người dùng có thể cuộn trở lại xem.
	// vp chiều cao = chiều cao panel - 1 dòng tiêu đề. SetContent sau nếu người dùng ban đầu ở đáy,
	// tự động cuộn xuống mới nhất (theo luồng); người dùng cuộn lên sau convFollow tắt thì dừng theo dõi.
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
	return style.Render(panelTitleStyle.Render(":: hội thoại cùng sáng tạo") + "\n" + state.convVP.View())
}

func renderCoCreatePromptPanel(width, height int, state *cocreateState) string {
	readyLabel := "đã có thể bắt đầu sáng tác"
	if state.stage {
		readyLabel = "đã có thể áp dụng và tiếp"
	}
	status := lipgloss.NewStyle().Foreground(colorDim).Render("tiếphội thoạitrong")
	if state.ready() {
		status = lipgloss.NewStyle().Foreground(colorAccent).Render(readyLabel)
	}
	if state.awaiting {
		status = lipgloss.NewStyle().Foreground(colorMuted).Italic(true).Render("AI đang tổng hợp")
	}

	// Chiều rộng nội dung = tổng chiều rộng cột - 2 (padding 0,1 chiếm 2 cột, không có viền).
	contentW := width - 2
	if contentW < 8 {
		contentW = 8
	}

	emptyHint := "AI sẽ tại đây liên tục tổng hợp ra một đoạn lệnh có thể trực tiếp vào sáng tác cuối cùng."
	panelTitle := ":: lệnh sáng tác hiện tại"
	if state.stage {
		emptyHint = "AI sẽ tại đây liên tục tổng hợp ra hướng phễu tiếp theo brief."
		panelTitle = ":: hướng tiếp theo"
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
			hint = "Phía dưới vẫn còn nội dung, có thể cuộn chuột hoặc PgDn để xem"
		case state.promptVP.AtBottom():
			hint = "Phía trên vẫn còn nội dung, có thể cuộn chuột hoặc PgUp để xem"
		default:
			hint = "Co thể tiếp cuộn lên xuống để xem"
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
					out = append(out, " "+cardContentStyle.Render(item))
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
