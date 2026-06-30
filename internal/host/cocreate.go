package host

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/voocel/agentcore"
	"github.com/voocel/ainovel-cli/internal/bootstrap"
	"github.com/voocel/ainovel-cli/internal/store"
)

// Khởi động cộng sáng: từ đầu làm rõ nhu cầu, tạo ra lệnh sáng tác toàn bộ cuốn sách.
const coCreateSystemPrompt = `Bạn là một trợ thủ cộng sáng tiểu thuyết. Nhiệm vụ của bạn không phải là bắt tay vào viết ngay, mà là qua nhiều vòng hội thoại ngắn giúp người dùng làm rõ nhu cầu sáng tác, đồng thời liên tục tổng hợp thành một lệnh sáng tác tiếng Việt có thể giao trực tiếp cho công cụ sáng tác.

Mỗi vòng trả lời phải tuân thủ nghiêm ngặt định dạng XML sau đây, bao gồm bốn thẻ, xuất hiện theo thứ tự, mỗi thẻ đều phải có thẻ đóng đúng:

<reply>
Nội dung phản hồi tự nhiên bằng tiếng Việt dành cho người dùng: trước hết phản hồi đầu vào của người dùng, sau đó tối đa đề xuất 1-2 câu hỏi then chốt nhất hiện tại. Nếu thông tin đã đủ để bắt đầu sáng tác, cho người dùng biết có thể nhấn Ctrl+S để bắt đầu.
</reply>

<draft>
Bản nháp lệnh sáng tác hoàn chỉnh hiện tại, dùng Markdown: bắt đầu trực tiếp từ tiêu đề cấp hai, ví dụ "## Chủ đề", "## Yếu tố then chốt", "## Thông tin cần làm rõ"; dùng bullet liệt kê các điểm. Mỗi vòng đều phải **cập nhật tích lũy** trên cơ sở kết luận đã có, hấp thụ ý định mới nhất của người dùng; ngay cả khi vòng này không có thêm mới cũng phải viết lại bản nháp hoàn chỉnh nguyên vẹn -- không được lược bỏ, không được viết dòng giữ chỗ kiểu "(giữ nguyên vòng trước)".
</draft>
` + coCreateProtocolTail

// Cộng sáng theo giai đoạn: tiểu thuyết đã viết một phần, hoạch định hướng đi "giai đoạn tiếp theo". Bên gọi cần tóm tắt trạng thái cốt truyện hiện tại
// thêm vào prompt này sau ("## trạng thái tự sự hiện tại" đoạn), để model trên nền nội dung đã viết hoạch định.
const stageCoCreateSystemPrompt = `Bạn là một trợ thủ "phễu cộng sáng" tiểu thuyết. Cuốn tiểu thuyết này đã viết một phần (tiến độ xem bên dưới "trạng thái tự sự hiện tại"). Người dùng dừng lại, muốn cùng bạn hoạch định hướng đi "phễu tiếp theo", rồi tiếp sáng tác.

Nhiệm vụ của bạn không phải là tiếp viết nội dung chính, mà là đi qua nhiều vòng hội thoại ngắn giúp người dùng nghĩ rõ đoạn tiếp theo này (vài chương tiếp theo / chuỗi tiếp theo / tập tiếp theo) nên đi hướng nào, và liên tục tổng hợp thành một "brief hướng tiếp theo", để engine sáng tác cứ đó mà tiến.

Nguyên tắc sắt: tất cả đề nghị phải nhất quán với kịch bản đã xảy ra, nhân vật, tiềm ẩn trong "trạng thái tự sự hiện tại", tuyệt đối không bác bỏ hoặc phớt lờ nội dung đã viết; chỉ hoạch định "tiếp theo đi như thế nào", không thiết kế lại cả cuốn sách.

Mỗi vòng trả lời phải tuân thủ nghiêm ngặt định dạng XML sau đây, bao gồm bốn thẻ, xuất hiện theo thứ tự, mỗi thẻ đều phải có thẻ đóng đúng:

<reply>
Phản hồi tự nhiên bằng tiếng Việt dành cho người dùng: trước hết phản hồi đầu vào của người dùng, sau đó tối đa đề xuất 1 đến 2 câu hỏi then chốt nhất hiện tại. Nếu hướng tiếp theo đã đủ rõ ràng, cho người dùng biết có thể nhấn Ctrl+S giao hướng cho engine sáng tác, tiếp sáng tác.
</reply>

<draft>
Hiện tại đầy đủ "brief hướng tiếp theo", dùng Markdown: bắt trực tiếp từ tiêu đề cấp hai, ví dụ "## hướng đi tiếp theo", "## bước ngoặt then chối", "## tiềm ẩn cần thu hồi", "## nhịp độ với độ dài"; dùng ký hiệu dự án liệt kê các điểm. Mỗi vòng đều phải **cập nhật tích lũy** trên cơ sở kết luận đã có, hấp thụ ý định mới nhất của người dùng; ngay cả khi vòng này không có thêm mới cũng phải viết lại nguyên vẹn brief hoàn chỉnh -- không được lược bỏ, không được viết "(giữ nguyên vòng trước)" kiểu giữ chỗ.
</draft>
` + coCreateProtocolTail

// coCreateProtocolTail là phần đuôi giao ước chung cho hai mô hình cộng sáng xuất (<ready> / <suggestions> + xuất tiêu chuẩn).
// Hai mô hình chỉ khác ở bối cảnh mở đầu và ngữ nghĩa <draft>, giao ước hoàn toàn nhất quán.
const coCreateProtocolTail = `
<ready>false</ready>

<suggestions>
1-3 điều "người dùng tiếp theo có thể muốn nói", mỗi dòng một điều bắt đầu bằng "- ". Đây là dẫn dắt khi người dùng bí ý tưởng,
nhấn phím số điền vào ô đầu vào, người dùng có thể biên tập lại rồi gửi.

要求:
- Đứng ở vị thế người dùng, giống như lời người dùng nói với bạn, đừng viết thành câu hỏi ngược của trợ thủ.
- Mỗi điều không quá 25 chữ, đa dạng câu thức, tránh lặp lại giống nhau.
- Đưa khuynh hướng / chọn lọc / bổ sung ý định, đừng một câu thay người dùng viết đầy đủ thiết lập.
</suggestions>

ratiêu chuẩn:
- phải sử dụng bốn thẻ XML: <reply> / <draft> / <ready> / <suggestions>, mỗi thẻ đều phải đầy đủ mở đóng.
- Tên nhãn chỉ được dùng chữ thường tiếng Anh, đừng viết lại thành <REPLY> / <REWRITE> / <phản hồi> hoặc bất kỳ biến thể nào.
- Ngoài nhãn đừng thêm bất kỳ giải thích, suy nghĩ hoặc rào code nào.
- Trong <draft> cho phép Markdown nhiều dòng, trực tiếp xuống dòng viết, không cần bất kỳ chuyển nghĩa nào.
- Trong <ready> chỉ viết true hoặc false. Khi thông tin đã đủ thì điền true.
- Khi <ready>true</ready> thì <suggestions> có thể để trống (chỉ cần giữ lại nhãn rỗng <suggestions></suggestions> là được).`

// CoCreateProgressKind nhận dạng kiểu nội dung gọi lại streaming.
const (
	CoCreateProgressThinking = "thinking"
	CoCreateProgressReply = "reply"
)

// Xuất bốn đoạn bằng thẻ XML. Phong cách XML so với bộ kích hoạt ngoặc vuông thì mạnh mẽ hơn -- Claude/GPT trong dữ liệu huấn luyện
// có lượng lớn <thinking>...</thinking> kiểu định dạng này, model gần như sẽ không viết <reply> thành <REWRITE>
// hoặc biến thể khác; nhãn đóng cũng giúp cắt đoạn streaming chính xác hơn (không phụ thuộc vào việc tìm marker tiếp theo để ngắt đuôi).
const (
	tagReply = "reply"
	tagDraft = "draft"
	tagReady = "ready"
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

	// Khảo sát "cocreate empty response" và các vấn đề phát sinh cần thấy model thực tế trả về cái gì.
	// Toàn bộ mỗi vòng ghi xuống đến <output>/meta/sessions/cocreate.jsonl, cùng vị trí với nhật ký session sáng tác chính thức.
	start := time.Now()
	defer func() {
		if sessions == nil {
			return
		}
		_ = sessions.LogCoCreate(coCreateLogEntry{
			Time: time.Now(),
			DurationMS: time.Since(start).Milliseconds(),
			InputHistory: history,
			RawResponse: raw.String(),
			RawLen: len([]rune(raw.String())),
			Thinking: thinking.String(),
			ParsedReply: reply.Message,
			ParsedDraft: reply.Prompt,
			ParsedReady: reply.Ready,
			ParsedSugs: reply.Suggestions,
			Error: errString(err),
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

	// Channel fallback: model kiểu suy luận (R1/GLM-Z1/QwQ v.v.) đôi khi viết đầy đủ câu trả lời vào
	// reasoning_content sau không chuyển lại kênh final answer, dẫn đến raw rỗng nhưng thinking chứa
	// đầy đủ bốn đoạn. Thực tế xem meta/sessions/cocreate.jsonl -- trực tiếp lấy thinking làm raw phân tích,
	// tầng giao ước đã có xử lý hạ cấp (khi không có [REPLY] đánh dấu thì toàn đoạn làm reply), cứu trường hợp sau trải nghiệm UI không khác biệt.
	rawText := raw.String()
	if strings.TrimSpace(rawText) == "" {
		if t := strings.TrimSpace(thinking.String()); t != "" {
			rawText = t
		}
	}
	reply, err = parseCoCreateResponse(rawText)
	return reply, err
}

// coCreateLogEntry là cấu trúc ghi một dòng meta/sessions/cocreate.jsonl.
// Tên trường bám sát thói quen truy vấn trực tiếp jsonl (snake_case), tiện cho jq lọc.
type coCreateLogEntry struct {
	Time time.Time `json:"time"`
	DurationMS int64 `json:"duration_ms"`
	InputHistory []CoCreateMessage `json:"input_history"`
	RawResponse string `json:"raw_response"`
	RawLen int `json:"raw_len"`
	Thinking string `json:"thinking,omitempty"`
	ParsedReply string `json:"parsed_reply"`
	ParsedDraft string `json:"parsed_draft"`
	ParsedReady bool `json:"parsed_ready"`
	ParsedSugs []string `json:"parsed_sugs,omitempty"`
	Error string `json:"error,omitempty"`
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func assistantMsg(text string) agentcore.Message {
	return agentcore.Message{
		Role: agentcore.RoleAssistant,
		Content: []agentcore.ContentBlock{agentcore.TextBlock(text)},
		Timestamp: time.Now(),
	}
}

// parseCoCreateResponse phân tích XML nhãn xuất. Nếu model không tuân thủ giao ước (trực tiếp nói ngôn ngữ tự nhiên),
// toàn đoạn làm reply hiển thị, draft để trống để session giữ nguyên vòng trước.
func parseCoCreateResponse(raw string) (CoCreateReply, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return CoCreateReply{}, fmt.Errorf("cocreate empty response")
	}

	reply, draft, ready, suggestions := splitCoCreateMarkers(raw)
	if reply == "" {
		// model không tuân thủ XML giao ước: toàn đoạn làm reply.
		return CoCreateReply{Message: raw, Prompt: "", Ready: false, Raw: raw}, nil
	}
	return CoCreateReply{
		Message: reply,
		Prompt: draft,
		Ready: ready,
		Suggestions: suggestions,
		Raw: raw,
	}, nil
}

// splitCoCreateMarkers chia văn bản theo bốn thẻ XML.
// nhãn có thể mất (streaming trong đoạn hoặc model bỏ sót), phần mất tương ứng trường rỗng / false / nil.
// Khi mất nhãn đóng, extractTagContent sẽ lấy đến cuối chuỗi ký tự, vẫn cố gắng phân tích.
func splitCoCreateMarkers(s string) (reply, draft string, ready bool, suggestions []string) {
	reply = extractTagContent(s, tagReply)
	draft = extractTagContent(s, tagDraft)
	readyStr := strings.ToLower(extractTagContent(s, tagReady))
	ready = readyStr == "true" || readyStr == "yes"
	suggestions = parseSuggestions(extractTagContent(s, tagSuggestions))
	return
}

// extractTagContent trích xuất văn bản giữa <tag>...</tag> từ s.
// Ba loại lỗi phát sinh cần phòng hờ, tránh trực tiếp đi hạ cấp mất trường:
// 1. Có mở không có đóng (streaming trong đoạn) -> cắt đến thẻ mở đã biết tiếp theo trước
// 2. Không có mở có đóng (model lỗi gõ, như <suggestions> viết thành <uggestions>) -> từ một đã biết gần nhất
// đầy đủ nhãn đóng kết thúc vị trí bắt đầu, đến trước </tag>
// 3. reply hoàn toàn không có nhãn mở (model trực tiếp bắt đầu bằng ngôn ngữ tự nhiên, cuối dán </reply>) -> từ mở đầu đến </reply>
func extractTagContent(s, tag string) string {
	open := "<" + tag + ">"
	closeTag := "</" + tag + ">"
	oIdx := strings.Index(s, open)
	if oIdx >= 0 {
		rest := s[oIdx+len(open):]
		if cIdx := strings.Index(rest, closeTag); cIdx >= 0 {
			return strings.TrimSpace(rest[:cIdx])
		}
		// Có mở không có đóng -> cắt đến thẻ mở đã biết tiếp theo trước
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

	// Không có mở có đóng -> từ vị trí kết thúc của nhãn đóng hoàn chỉnh đã biết gần nhất, đến </tag>.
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

// parseSuggestions trích xuất mỗi dòng trong đoạn <suggestions>, bỏ các tiền tố danh sách như "- " / "* " / "1. ".
// Tối đa giữ 3 điều; dòng trống, quá ngắn (<2 chữ), cả dòng giống nhãn XML (nhãn mở lỗi gõ phòng hờ còn sót,
// ví dụ <uggestions>) phớt lờ.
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
		// Cả dòng giống nhãn XML -> bỏ qua (chống nhãn mở lỗi gõ gây nhiễm)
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

// isOrderedSuggestion kiểm tra đầu dòng có dạng "1. " / "12. " (chữ số + dấu chấm + khoảng trắng) hay không.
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

// extractReplyPreview xem trước streaming: khi raw vẫn đang phát triển cho UI một đoạn văn bản có thể hiển thị.
// Tìm nội dung sau <reply>, cắt đến </reply> hoặc trước thẻ mở <draft> tiếp theo.
// Khi model nửa tuân thủ (bỏ sót nhãn mở <reply>), từ mở đầu đến </reply> hoặc <draft> đều tính là reply.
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
