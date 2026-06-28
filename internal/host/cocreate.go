package host

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/voocel/agentcore"
	"github.com/ainovel-vi/ainovel-cli/internal/bootstrap"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// Cùng sáng tạo khởi động lạnh: làm rõ nhu cầu từ con số không, tạo ra chỉ dẫn sáng tác cho cả cuốn sách.
const coCreateSystemPrompt = `Bạn là một trợ thủ cùng sáng tác tiểu thuyết. Nhiệm vụ của bạn không phải là bắt đầu viết tiểu thuyết ngay, mà là thông qua nhiều vòng hội thoại ngắn giúp người dùng làm rõ nhu cầu sáng tác, và liên tục chỉnh lý thành một đoạn chỉ dẫn sáng tác tiếng Việt có thể giao trực tiếp cho công cụ sáng tác.

Mỗi vòng trả lời phải tuân thủ nghiêm ngặt định dạng XML sau, gồm bốn thẻ, xuất hiện lần lượt, mỗi thẻ đều phải có thẻ đóng mở đúng:

<reply>
Phản hồi tự nhiên tiếng Việt cho người dùng: trước tiên phản hồi đầu vào của người dùng, sau đó đưa ra tối đa 1-2 câu hỏi quan trọng nhất hiện tại. Nếu thông tin đã đủ để bắt đầu sáng tác, báo người dùng có thể nhấn Ctrl+S để bắt đầu.
</reply>

<draft>
Bản nháp chỉ dẫn sáng tác hoàn chỉnh hiện tại, dùng Markdown: bắt đầu trực tiếp từ tiêu đề cấp hai, ví dụ "## Chủ đề", "## Yếu tố then chốt", "## Thông tin cần làm rõ"; dùng bullet liệt kê các điểm. Mỗi vòng phải **cập nhật tích lũy** trên cơ sở kết luận đã có, hấp thụ ý định mới nhất của người dùng; ngay cả khi vòng này không có bổ sung mới cũng phải viết lại bản nháp hoàn chỉnh nguyên văn — không được lược bỏ, không được viết "(giữ nguyên vòng trước)" hay chỗ giữ tương tự.
</draft>
` + coCreateProtocolTail

// Cùng sáng tác theo giai đoạn: tiểu thuyết đã viết một phần, lên kế hoạch hướng đi "giai đoạn tiếp theo". Bên gọi cần tóm tắt trạng thái câu chuyện hiện tại
// thêm vào sau prompt này(phần "## Trạng thái câu chuyện hiện tại"), để mô hình lên kế hoạch trên cơ sở nội dung đã viết.
const stageCoCreateSystemPrompt = `Bạn là một trợ thủ "cùng sáng tác theo giai đoạn" tiểu thuyết. Cuốn tiểu thuyết này đã viết được một phần(tiến độ xem "Trạng thái câu chuyện hiện tại" bên dưới). Người dùng tạm dừng, muốn cùng bạn lên kế hoạch hướng đi "giai đoạn tiếp theo", rồi tiếp tục sáng tác.

Nhiệm vụ của bạn không phải là tiếp viết chính văn, mà là thông qua nhiều vòng hội thoại ngắn giúp người dùng suy rõ đoạn tiếp theo(vài chương tiếp theo / chuỗi tiếp theo / tập tiếp theo)đi về hướng nào, và liên tục chỉnh lý thành một "brief hướng tiếp theo", cung cấp cho công cụ sáng tác để thúc đẩy.

Quy luật bất di bất dịch: mọi đề xuất phải nhất quán với cốt truyện, nhân vật, tiềm ẩn đã xảy ra trong "Trạng thái câu chuyện hiện tại", tuyệt đối không lật đổ hay bỏ qua nội dung đã viết; chỉ lên kế hoạch "tiếp theo đi về đâu", không thiết kế lại cả cuốn sách.

Mỗi vòng trả lời phải tuân thủ nghiêm ngặt định dạng XML sau, gồm bốn thẻ, xuất hiện lần lượt, mỗi thẻ đều phải có thẻ đóng mở đúng:

<reply>
Phản hồi tự nhiên tiếng Việt cho người dùng: trước tiên phản hồi đầu vào của người dùng, sau đó đưa ra tối đa 1-2 câu hỏi quan trọng nhất hiện tại. Nếu hướng tiếp theo đã đủ rõ ràng, báo người dùng có thể nhấn Ctrl+S để giao hướng cho công cụ sáng tác, tiếp tục sáng tác.
</reply>

<draft>
Brief "hướng tiếp theo" hoàn chỉnh hiện tại, dùng Markdown: bắt đầu trực tiếp từ tiêu đề cấp hai, ví dụ "## Hướng đi tiếp", "## Bước ngoặt then chốt", "## Tiềm ẩn cần thu hồi", "## Nhịp điệu và phân lượng"; dùng bullet liệt kê các điểm. Mỗi vòng phải **cập nhật tích lũy** trên cơ sở kết luận đã có, hấp thụ ý định mới nhất của người dùng; ngay cả khi vòng này không có bổ sung mới cũng phải viết lại brief hoàn chỉnh nguyên văn — không được lược bỏ, không được viết "(giữ nguyên vòng trước)" hay chỗ giữ tương tự.
</draft>
` + coCreateProtocolTail

// coCreateProtocolTail là phần đuôi giao thức đầu ra chung cho hai chế độ cùng sáng tác(<ready> / <suggestions> + quy cách đầu ra).
// Hai chế độ chỉ khác nhau ở ngữ cảnh mở đầu và ngữ nghĩa <draft>, giao thức hoàn toàn nhất quán.
const coCreateProtocolTail = `
<ready>false</ready>

<suggestions>
1-3 gợi ý "người dùng có thể muốn nói tiếp theo", mỗi dòng một gợi ý bắt đầu bằng "- ". Đây là dẫn dắt khi người dùng bí ý tưởng,
nhấn phím số để điền vào ô nhập, người dùng có thể chỉnh sửa rồi gửi.

Yêu cầu:
- Đứng ở góc độ người dùng, như lời người dùng nói với bạn, đừng viết thành câu hỏi ngược của trợ thủ.
- Mỗi gợi ý không quá 25 chữ, đa dạng hóa câu thức, tránh rập khuôn.
- Đưa xu hướng / lựa chọn / bổ sung ý định, đừng một câu thay người dùng viết xong toàn bộ thiết định.
</suggestions>

Quy cách đầu ra:
- Phải dùng bốn thẻ XML: <reply> / <draft> / <ready> / <suggestions>, mỗi thẻ đều phải đóng mở hoàn chỉnh.
- Tên thẻ chỉ được dùng tiếng Anh viết thường, đừng viết lại thành <REPLY> / <REWRITE> / <phản hồi> hay bất kỳ biến thể nào.
- Ngoài thẻ đừng thêm bất kỳ giải thích, suy nghĩ hay code fence nào.
- Bên trong <draft> cho phép Markdown nhiều dòng, viết trực tiếp xuống dòng, không cần escape gì.
- <ready> chỉ viết true hoặc false. Khi thông tin đã đủ thì điền true.
- Khi <ready>true</ready> thì <suggestions> có thể để trống(chỉ cần giữ thẻ rỗng <suggestions></suggestions>).`

// CoCreateProgressKind nhận diện loại nội dung của callback luồng.
const (
	CoCreateProgressThinking = "thinking"
	CoCreateProgressReply    = "reply"
)

// Xuất ra bằng bốn thẻ XML định dạng. Phong cách XML robust hơn so với marker ngoặc vuông — trong dữ liệu huấn luyện Claude/GPT
// có lượng lớn định dạng <thinking>...</thinking>, mô hình gần như không bao giờ viết lại <reply> thành <REWRITE>
// hay biến thể khác; thẻ đóng cũng giúp cắt đoạn giữa luồng chính xác hơn(không phụ thuộc tìm marker tiếp theo để cắt đuôi).
const (
	tagReply       = "reply"
	tagDraft       = "draft"
	tagReady       = "ready"
	tagSuggestions = "suggestions"
)

func coCreateStream(ctx context.Context, models *bootstrap.ModelSet, sessions *store.SessionStore, sysPrompt string, history []CoCreateMessage, onProgress func(kind, text string)) (reply CoCreateReply, err error) {
	if len(history) == 0 {
		return CoCreateReply{}, fmt.Errorf("cocreate history is empty")
	}

	model := models.ForRole("thinking")
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()

	msgs := []agentcore.Message{agentcore.SystemMsg(sysPrompt)}
	for _, item := range history {
		content := strings.TrimSpace(item.Content)
		if content == "" {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(item.Role)) {
		case "assistant":
			msgs = append(msgs, assistantMsg(content))
		default:
			msgs = append(msgs, agentcore.UserMsg(content))
		}
	}

	var raw, thinking strings.Builder

	// Để xử lý sự cố gián đoạn như "cocreate empty response" cần thấy mô hình thực sự trả về gì.
	// Toàn bộ mỗi vòng được ghi xuống đĩa tại <output>/meta/sessions/cocreate.jsonl, cùng vị trí với log session sáng tác chính thức.
	start := time.Now()
	defer func() {
		if sessions == nil {
			return
		}
		_ = sessions.LogCoCreate(coCreateLogEntry{
			Time:         time.Now(),
			DurationMS:   time.Since(start).Milliseconds(),
			InputHistory: history,
			RawResponse:  raw.String(),
			RawLen:       len([]rune(raw.String())),
			Thinking:     thinking.String(),
			ParsedReply:  reply.Message,
			ParsedDraft:  reply.Prompt,
			ParsedReady:  reply.Ready,
			ParsedSugs:   reply.Suggestions,
			Error:        errString(err),
		})
	}()

	streamCh, err := model.GenerateStream(ctx, msgs, nil, agentcore.WithMaxTokens(2048))
	if err != nil {
		return CoCreateReply{}, fmt.Errorf("cocreate generate: %w", err)
	}

	var streamed bool
	for ev := range streamCh {
		switch ev.Type {
		case agentcore.StreamEventThinkingDelta:
			thinking.WriteString(ev.Delta)
			if onProgress != nil {
				onProgress(CoCreateProgressThinking, thinking.String())
			}
		case agentcore.StreamEventTextDelta:
			streamed = true
			raw.WriteString(ev.Delta)
			if onProgress != nil {
				onProgress(CoCreateProgressReply, extractReplyPreview(raw.String()))
			}
		case agentcore.StreamEventDone:
			if !streamed {
				raw.WriteString(ev.Message.TextContent())
			}
		case agentcore.StreamEventError:
			if ev.Err != nil {
				return CoCreateReply{}, fmt.Errorf("cocreate generate: %w", ev.Err)
			}
			return CoCreateReply{}, fmt.Errorf("cocreate generate failed")
		}
	}

	// Fallback kênh: mô hình tư duy(R1/GLM-Z1/QwQ v.v.)thỉnh thoảng viết câu trả lời hoàn chỉnh vào
	// reasoning_content rồi không chuyển về kênh final answer, dẫn đến raw rỗng nhưng thinking chứa
	// cả bốn đoạn hoàn chỉnh. Thực tế xem meta/sessions/cocreate.jsonl — trực tiếp lấy thinking làm raw để phân tích,
	// tầng giao thức đã có xử lý hạ cấp(không có đánh dấu [REPLY] thì toàn đoạn làm reply), sau khi xử lý khẩn cấp trải nghiệm UI không khác biệt.
	rawText := raw.String()
	if strings.TrimSpace(rawText) == "" {
		if t := strings.TrimSpace(thinking.String()); t != "" {
			rawText = t
		}
	}
	reply, err = parseCoCreateResponse(rawText)
	return reply, err
}

// coCreateLogEntry là cấu trúc một dòng ghi vào meta/sessions/cocreate.jsonl.
// Tên trường bám theo thói quen truy vấn trực tiếp jsonl(snake_case), thuận tiện cho jq lọc.
type coCreateLogEntry struct {
	Time         time.Time         `json:"time"`
	DurationMS   int64             `json:"duration_ms"`
	InputHistory []CoCreateMessage `json:"input_history"`
	RawResponse  string            `json:"raw_response"`
	RawLen       int               `json:"raw_len"`
	Thinking     string            `json:"thinking,omitempty"`
	ParsedReply  string            `json:"parsed_reply"`
	ParsedDraft  string            `json:"parsed_draft"`
	ParsedReady  bool              `json:"parsed_ready"`
	ParsedSugs   []string          `json:"parsed_sugs,omitempty"`
	Error        string            `json:"error,omitempty"`
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func assistantMsg(text string) agentcore.Message {
	return agentcore.Message{
		Role:      agentcore.RoleAssistant,
		Content:   []agentcore.ContentBlock{agentcore.TextBlock(text)},
		Timestamp: time.Now(),
	}
}

// parseCoCreateResponse phân tích đầu ra thẻ XML. Nếu mô hình không tuân thủ giao thức(nói trực tiếp ngôn ngữ tự nhiên),
// toàn đoạn hiển thị như reply, draft để trống để session giữ lại vòng trước.
func parseCoCreateResponse(raw string) (CoCreateReply, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return CoCreateReply{}, fmt.Errorf("cocreate empty response")
	}

	reply, draft, ready, suggestions := splitCoCreateMarkers(raw)
	if reply == "" {
		// Mô hình không tuân thủ giao thức XML: toàn đoạn làm reply.
		return CoCreateReply{Message: raw, Prompt: "", Ready: false, Raw: raw}, nil
	}
	return CoCreateReply{
		Message:     reply,
		Prompt:      draft,
		Ready:       ready,
		Suggestions: suggestions,
		Raw:         raw,
	}, nil
}

// splitCoCreateMarkers cắt text theo bốn thẻ XML.
// Thẻ có thể thiếu(luồng cắt giữa đoạn hoặc mô hình bỏ sót), phần thiếu tương ứng trường rỗng / false / nil.
// Khi thiếu thẻ đóng, extractTagContent sẽ lấy đến cuối chuỗi, vẫn cố gắng phân tích.
func splitCoCreateMarkers(s string) (reply, draft string, ready bool, suggestions []string) {
	reply = extractTagContent(s, tagReply)
	draft = extractTagContent(s, tagDraft)
	readyStr := strings.ToLower(extractTagContent(s, tagReady))
	ready = readyStr == "true" || readyStr == "yes"
	suggestions = parseSuggestions(extractTagContent(s, tagSuggestions))
	return
}

// extractTagContent trích xuất text giữa <tag>...</tag> từ s.
// Ba trường hợp lỗi gián đoạn cần bù đắp, tránh đi thẳng vào hạ cấp mất trường:
//  1. Có mở không đóng(luồng cắt giữa đoạn)→ cắt đến trước thẻ mở đã biết tiếp theo
//  2. Không mở có đóng(mô hình gõ nhầm, ví dụ <suggestions> viết thành <uggestions>)→ từ vị trí kết thúc
//     của thẻ đóng hoàn chỉnh gần nhất, đến trước </tag>
//  3. reply hoàn toàn không có thẻ mở(mô hình mở đầu bằng ngôn ngữ tự nhiên, cuối dán </reply>)→ từ đầu đến </reply>
func extractTagContent(s, tag string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	oIdx := strings.Index(s, open)
	if oIdx >= 0 {
		rest := s[oIdx+len(open):]
		if cIdx := strings.Index(rest, closeTag); cIdx >= 0 {
			return strings.TrimSpace(rest[:cIdx])
		}
		// Có mở không đóng → cắt đến trước thẻ mở đã biết tiếp theo
		for _, other := range []string{"<reply>", "<draft>", "<ready>", "<suggestions>"} {
			if other == open {
				continue
			}
			if idx := strings.Index(rest, other); idx >= 0 {
				rest = rest[:idx]
			}
		}
		return strings.TrimSpace(rest)
	}

	// Không mở có đóng → từ vị trí kết thúc thẻ đóng hoàn chỉnh đã biết gần nhất, đến </tag>.
	if cIdx := strings.Index(s, closeTag); cIdx >= 0 {
		prefix := s[:cIdx]
		start := 0
		for _, t := range []string{"</reply>", "</draft>", "</ready>", "</suggestions>"} {
			if t == closeTag {
				continue
			}
			if i := strings.LastIndex(prefix, t); i >= 0 {
				if end := i + len(t); end > start {
					start = end
				}
			}
		}
		return strings.TrimSpace(prefix[start:])
	}
	return ""
}

// parseSuggestions trích từng dòng trong đoạn <suggestions>, bỏ tiền tố danh sách như "- " / "* " / "1. ".
// Giữ tối đa 3 gợi ý; dòng trống, quá ngắn(<2 chữ), toàn dòng giống thẻ XML(tồn dư bù đắp thẻ mở gõ nhầm,
// ví dụ <uggestions>)bỏ qua.
func parseSuggestions(text string) []string {
	if text == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// Cả dòng giống thẻ XML → bỏ qua(ngăn nhiễm thẻ mở gõ nhầm)
		if strings.HasPrefix(line, "<") && strings.HasSuffix(line, ">") {
			continue
		}
		// Bỏ tiền tố danh sách
		switch {
		case strings.HasPrefix(line, "- "):
			line = strings.TrimSpace(line[2:])
		case strings.HasPrefix(line, "* "):
			line = strings.TrimSpace(line[2:])
		case isOrderedSuggestion(line):
			line = stripOrderedPrefix(line)
		}
		if len([]rune(line)) < 2 {
			continue
		}
		out = append(out, line)
		if len(out) >= 3 {
			break
		}
	}
	return out
}

// isOrderedSuggestion kiểm tra đầu dòng có dạng "1. " / "12. "(số+dấu chấm+dấu cách)hay không.
func isOrderedSuggestion(line string) bool {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && i+1 < len(line) && line[i] == '.' && line[i+1] == ' '
}

func stripOrderedPrefix(line string) string {
	i := 0
	for i < len(line) && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(line) {
		return line
	}
	return strings.TrimSpace(line[i+2:])
}

// extractReplyPreview xem trước luồng: khi raw vẫn đang phát triển, cung cấp cho UI một đoạn text hiển thị được.
// Tìm nội dung sau <reply>, cắt đến </reply> hoặc trước thẻ mở <draft> tiếp theo.
// Khi mô hình tuân thủ một nửa(thiếu thẻ mở <reply>), từ đầu đến </reply> hoặc <draft> đều tính là reply.
func extractReplyPreview(raw string) string {
	trimmed := strings.TrimSpace(raw)
	open := "<" + tagReply + ">"
	closeTag := "</" + tagReply + ">"
	draftOpen := "<" + tagDraft + ">"

	rest := trimmed
	if rIdx := strings.Index(trimmed, open); rIdx >= 0 {
		rest = trimmed[rIdx+len(open):]
	}
	if cIdx := strings.Index(rest, closeTag); cIdx >= 0 {
		return strings.TrimSpace(rest[:cIdx])
	}
	if dIdx := strings.Index(rest, draftOpen); dIdx >= 0 {
		rest = rest[:dIdx]
	}
	return strings.TrimSpace(rest)
}
