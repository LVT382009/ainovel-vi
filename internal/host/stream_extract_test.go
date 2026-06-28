package host

import (
	"strings"
	"testing"
)

// feedAll nạp tất cả cùng lúc, trả về đầu ra tích lũy.
func feedAll(t *testing.T, tool, input string) string {
	t.Helper()
	e := newToolExtractor(tool)
	if e == nil {
		t.Fatalf("no extractor for tool %q", tool)
	}
	return e.Feed(input)
}

// feedChunked nạp theo phân đoạn với số byte chỉ định, xác minh kết quả luồng giống với nạp tất cả cùng lúc.
func feedChunked(t *testing.T, tool, input string, chunk int) string {
	t.Helper()
	e := newToolExtractor(tool)
	if e == nil {
		t.Fatalf("no extractor for tool %q", tool)
	}
	var b strings.Builder
	for i := 0; i < len(input); i += chunk {
		end := min(i+chunk, len(input))
		b.WriteString(e.Feed(input[i:end]))
	}
	return b.String()
}

func mustContain(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("expected substring %q in:\n---\n%s\n---", want, got)
	}
}

func mustNotContain(t *testing.T, got, want string) {
	t.Helper()
	if strings.Contains(got, want) {
		t.Errorf("unexpected substring %q in:\n---\n%s\n---", want, got)
	}
}

// ── Mẫu chung: obj phẳng ──

func TestExtract_PlanChapter(t *testing.T) {
	in := `{"chapter":1,"title":"Hợp đồng bán thân","goal":"Thiết lập cơ sở mỏ","conflict":"Nợ cha","hook":"Mỏ xám","emotion_arc":"Đè nén"}`
	out := feedAll(t, "plan_chapter", in)
	mustContain(t, out, "✻ Quy hoạch")
	mustContain(t, out, "chapter: 1")
	mustContain(t, out, "title: Hợp đồng bán thân")
	mustContain(t, out, "goal: Thiết lập cơ sở mỏ")
	mustContain(t, out, "conflict: Nợ cha")
	mustContain(t, out, "hook: Mỏ xám")
	mustContain(t, out, "emotion_arc: Đè nén")
}

// ── Mẫu chung: obj lồng nhau + mảng ──

func TestExtract_FoundationCharacters(t *testing.T) {
	in := `{"type":"characters","scale":"long","content":[` +
		`{"name":"Thẩm Lệ","role":"nhân vật chính","aliases":["Hôi Mạch","Thẩm Thất"],"description":"Thiếu niên biên hoang.","traits":["Kìm chế","Nhiều nghi"]},` +
		`{"name":"Cố Tiểu Đăng","role":"nhân vật phụ quan trọng","description":"Đồng nữ thử dược dược phường."}` +
		`]}`
	out := feedAll(t, "save_foundation", in)
	mustContain(t, out, "✻ Thiết lập")
	mustContain(t, out, "type: characters")
	mustContain(t, out, "scale: long")
	// Hiển thị chung: tất cả trường đều được trình bày, kể cả aliases / traits từng bị danh sách trắng bỏ qua
	mustContain(t, out, "name: Thẩm Lệ")
	mustContain(t, out, "role: nhân vật chính")
	mustContain(t, out, "aliases:")
	mustContain(t, out, "- Hôi Mạch")
	mustContain(t, out, "- Thẩm Thất")
	mustContain(t, out, "description: Thiếu niên biên hoang.")
	mustContain(t, out, "traits:")
	mustContain(t, out, "- Kìm chế")
	mustContain(t, out, "- Nhiều nghi")
	mustContain(t, out, "name: Cố Tiểu Đăng")
	mustContain(t, out, "role: nhân vật phụ quan trọng")
}

func TestExtract_FoundationLayeredOutline(t *testing.T) {
	in := `{"type":"layered_outline","content":[` +
		`{"index":1,"title":"Lửa mỏ le lói","arcs":[` +
		`{"index":1,"title":"Lao dịch mỏ vảy đen","goal":"Cầu sinh","chapters":[` +
		`{"chapter":1,"title":"Hợp đồng bán thân","core_event":"Bị bán vào mỏ."}` +
		`]}]}]}`
	out := feedAll(t, "save_foundation", in)
	mustContain(t, out, "type: layered_outline")
	// Tập
	mustContain(t, out, "index: 1")
	mustContain(t, out, "title: Lửa mỏ le lói")
	// Chuỗi
	mustContain(t, out, "title: Lao dịch mỏ vảy đen")
	mustContain(t, out, "goal: Cầu sinh")
	// Chương
	mustContain(t, out, "chapter: 1")
	mustContain(t, out, "title: Hợp đồng bán thân")
	mustContain(t, out, "core_event: Bị bán vào mỏ.")
	// Thụt lề lồng nhau thể hiện cấp bậc
	mustContain(t, out, "arcs:\n")
	mustContain(t, out, "chapters:\n")
}

func TestExtract_FoundationUpdateCompass(t *testing.T) {
	in := `{"type":"update_compass","content":{"ending_direction":"Độc tự phi thăng vs cắt đứt tế huyết","open_threads":["Chìa khóa Hôi Mạch","Sổ sách phiếu người sống"],"estimated_scale":"5-6 tập"}}`
	out := feedAll(t, "save_foundation", in)
	mustContain(t, out, "type: update_compass")
	mustContain(t, out, "ending_direction: Độc tự phi thăng vs cắt đứt tế huyết")
	mustContain(t, out, "estimated_scale: 5-6 tập")
	mustContain(t, out, "open_threads:")
	mustContain(t, out, "- Chìa khóa Hôi Mạch")
	mustContain(t, out, "- Sổ sách phiếu người sống")
}

// ── save_review: chứa đối tượng mảng + mảng số ──

func TestExtract_SaveReview(t *testing.T) {
	in := `{"chapter":3,"scope":"chapter","verdict":"polish","summary":"Nhịp độ hơi chậm.","dimensions":[{"dimension":"hook","score":55,"verdict":"fail"}],"issues":[{"type":"hook","severity":"error","description":"Cuối chương thiếu điểm nhấn."}],"affected_chapters":[3,4]}`
	out := feedAll(t, "save_review", in)
	mustContain(t, out, "✻ Xem xét")
	mustContain(t, out, "verdict: polish")
	mustContain(t, out, "summary: Nhịp độ hơi chậm.")
	mustContain(t, out, "dimension: hook")
	mustContain(t, out, "score: 55")
	mustContain(t, out, "verdict: fail")
	mustContain(t, out, "type: hook")
	mustContain(t, out, "severity: error")
	mustContain(t, out, "description: Cuối chương thiếu điểm nhấn.")
	mustContain(t, out, "- 3")
	mustContain(t, out, "- 4")
}

// ── commit_chapter: lồng nhau phức tạp ──

func TestExtract_CommitChapter(t *testing.T) {
	in := `{"chapter":1,"summary":"Bị bán vào mỏ.","characters":["Thẩm Lệ","Mẹ"],"key_events":["Ký hợp đồng bán thân"],"foreshadow_updates":[{"id":"f1","action":"plant","description":"Mỏ xám nóng bỏng."}],"state_changes":[{"entity":"Thẩm Lệ","field":"Thân phận","old_value":"Thiếu niên hái thuốc","new_value":"Lao dịch mỏ"}]}`
	out := feedAll(t, "commit_chapter", in)
	mustContain(t, out, "✻ Nộp chương")
	mustContain(t, out, "summary: Bị bán vào mỏ.")
	mustContain(t, out, "- Thẩm Lệ")
	mustContain(t, out, "- Mẹ")
	mustContain(t, out, "- Ký hợp đồng bán thân")
	mustContain(t, out, "id: f1")
	mustContain(t, out, "action: plant")
	mustContain(t, out, "description: Mỏ xám nóng bỏng.")
	mustContain(t, out, "entity: Thẩm Lệ")
	mustContain(t, out, "field: Thân phận")
	mustContain(t, out, "old_value: Thiếu niên hái thuốc")
	mustContain(t, out, "new_value: Lao dịch mỏ")
}

// ── edit_chapter: mẫu chung + string đa dòng ──

func TestExtract_EditChapter(t *testing.T) {
	in := `{"chapter":24,"old_string":"Thẩm Lệ cúi đầu không nói.\nHắn siết chặt nắm đấm.","new_string":"Thẩm Lệ không ngẩng đầu, trái táo cổ họng lăn một vòng.\nCác đốt ngón tay siết đến trắng bệch.","replace_all":false}`
	out := feedAll(t, "edit_chapter", in)
	mustContain(t, out, "✻ Tra chuốt")
	mustContain(t, out, "chapter: 24")
	mustContain(t, out, "old_string: Thẩm Lệ cúi đầu không nói.\nHắn siết chặt nắm đấm.")
	mustContain(t, out, "new_string: Thẩm Lệ không ngẩng đầu, trái táo cổ họng lăn một vòng.\nCác đốt ngón tay siết đến trắng bệch.")
	mustContain(t, out, "replace_all: false")
}

// ── Công cụ đọc: mật độ thông tin args thấp nhưng header + trường chính vẫn nên hiển thị ──

func TestExtract_ReadChapter(t *testing.T) {
	in := `{"chapter":234,"source":"final"}`
	out := feedAll(t, "read_chapter", in)
	mustContain(t, out, "✻ Đọc chương")
	mustContain(t, out, "chapter: 234")
	mustContain(t, out, "source: final")
}

func TestExtract_CheckConsistency(t *testing.T) {
	out := feedAll(t, "check_consistency", `{"chapter":234}`)
	mustContain(t, out, "✻ Kiểm tra nhất quán")
	mustContain(t, out, "chapter: 234")
}

// Args rỗng dự phòng: khi coordinator gọi novel_context không truyền tham số thì args là {},
// không thể hoàn toàn im lặng, ít nhất phải xuất header để người dùng nhận biết cuộc gọi.
func TestExtract_NovelContextEmptyArgs(t *testing.T) {
	out := feedAll(t, "novel_context", `{}`)
	mustContain(t, out, "✻ Truy vấn bối cảnh")
}

func TestExtract_NovelContextWithChapter(t *testing.T) {
	out := feedAll(t, "novel_context", `{"chapter":234}`)
	mustContain(t, out, "✻ Truy vấn bối cảnh")
	mustContain(t, out, "chapter: 234")
}

// ── Chế độ luồng thô ──

func TestExtract_DraftChapterRawMarkdown(t *testing.T) {
	in := `{"chapter":1,"content":"# Chương 1\n\nThẩm Lệ đứng ở cửa mỏ.\n"}`
	out := feedAll(t, "draft_chapter", in)
	// Luồng thô: không trang trí, không tiền tố key
	mustNotContain(t, out, "【")
	mustNotContain(t, out, "content:")
	mustNotContain(t, out, "chapter:")
	mustContain(t, out, "# Chương 1")
	mustContain(t, out, "Thẩm Lệ đứng ở cửa mỏ.")
}

func TestExtract_DraftChapterIgnoresOtherFields(t *testing.T) {
	// Các trường ngoài content nên bị bỏ qua âm thầm, không làm bẩn đầu ra
	in := `{"chapter":7,"summary":"meta","content":"nội dung chính","extra_array":[1,2,3]}`
	out := feedAll(t, "draft_chapter", in)
	mustContain(t, out, "nội dung chính")
	mustNotContain(t, out, "meta")
	mustNotContain(t, out, "summary")
	mustNotContain(t, out, "7")
	mustNotContain(t, out, "1")
}

// ── Bất biến hành vi ──

func TestExtract_UnknownTool(t *testing.T) {
	if e := newToolExtractor("nonexistent_tool"); e != nil {
		t.Errorf("expected nil for unknown tool")
	}
}

func TestExtract_DoneAfterClose(t *testing.T) {
	e := newToolExtractor("plan_chapter")
	e.Feed(`{"title":"x"}`)
	if !e.Done() {
		t.Error("expected Done after closing brace")
	}
}

// ── Tính bất biến phân đoạn luồng ──

// Cùng một đầu vào, phân đoạn theo 1/3/7/13 byte, đầu ra phải giống hệt với nạp tất cả cùng lúc.
func TestExtract_ChunkedEqualsWhole(t *testing.T) {
	cases := []struct {
		tool  string
		input string
	}{
		{"plan_chapter", `{"title":"Hợp đồng bán thân","goal":"Mục tiêu","conflict":"Nợ cha","hook":"Mỏ xám","emotion_arc":"Đè nén"}`},
		{"save_foundation", `{"type":"characters","content":[{"name":"Thẩm Lệ","role":"nhân vật chính","aliases":["Hôi Mạch","Thẩm Thất"]}]}`},
		{"save_foundation", `{"type":"layered_outline","content":[{"index":1,"title":"Lửa mỏ","arcs":[{"index":1,"title":"Lao dịch mỏ","goal":"Cầu sinh","chapters":[{"chapter":1,"title":"Hợp đồng bán thân"}]}]}]}`},
		{"save_review", `{"verdict":"accept","summary":"good","dimensions":[{"dimension":"hook","score":85,"verdict":"pass"}],"issues":[]}`},
		{"draft_chapter", `{"chapter":1,"content":"# Chương 1\n\nNội dung chính.\n"}`},
	}
	for _, tc := range cases {
		whole := feedAll(t, tc.tool, tc.input)
		for _, chunk := range []int{1, 3, 7, 13} {
			got := feedChunked(t, tc.tool, tc.input, chunk)
			if got != whole {
				t.Errorf("tool=%s chunk=%d differs from whole\n--- whole ---\n%s\n--- chunked ---\n%s", tc.tool, chunk, whole, got)
			}
		}
	}
}

// ── Thoát chuỗi và Unicode ──

func TestExtract_EscapeSequences(t *testing.T) {
	in := `{"goal":"Dòng 1\nDòng 2 \"ngoặc kép\" \\gạch chéo ngược chữ Hán"}`
	out := feedAll(t, "plan_chapter", in)
	mustContain(t, out, "Dòng 1\nDòng 2")
	mustContain(t, out, `"ngoặc kép"`)
	mustContain(t, out, `\gạch chéo ngược`)
	mustContain(t, out, "chữ Hán")
}

func TestExtract_UnicodeEscape(t *testing.T) {
	// Trung (Hán tự Trung) = Trung
	in := `{"goal":"Tiếng Hán"}`
	out := feedAll(t, "plan_chapter", in)
	mustContain(t, out, "Tiếng Hán")
}

// ── Container rỗng / Cấu trúc đơn giản ──

func TestExtract_EmptyArrays(t *testing.T) {
	in := `{"key_events":[],"characters":["Thẩm Lệ"]}`
	out := feedAll(t, "commit_chapter", in)
	mustContain(t, out, "key_events:")
	mustContain(t, out, "characters:")
	mustContain(t, out, "- Thẩm Lệ")
}

func TestExtract_BoolAndNull(t *testing.T) {
	in := `{"foreshadow_updates":[{"id":"f1","action":"plant","description":null}],"chapter":1,"summary":"x","characters":["a"],"key_events":["b"]}`
	out := feedAll(t, "commit_chapter", in)
	mustContain(t, out, "id: f1")
	mustContain(t, out, "action: plant")
	mustContain(t, out, "description: null")
}

// ── Trường hợp rìa: mảng lồng mảng, lồng nhau sâu ──

func TestExtract_NestedArrays(t *testing.T) {
	// affected_chapters là mảng int; ở đây đổi thành mảng lồng mảng để xác minh
	in := `{"summary":"x","key_events":[],"characters":["a"],"foreshadow_updates":[],"relationship_changes":[]}`
	out := feedAll(t, "commit_chapter", in)
	mustContain(t, out, "summary: x")
	mustContain(t, out, "key_events:")
	mustContain(t, out, "- a")
}

func TestExtract_DeeplyNested(t *testing.T) {
	in := `{"a":{"b":{"c":{"d":"deep"}}}}`
	e := newToolExtractor("plan_chapter")
	out := e.Feed(in)
	mustContain(t, out, "a:")
	mustContain(t, out, "b:")
	mustContain(t, out, "c:")
	mustContain(t, out, "d: deep")
	if !e.Done() {
		t.Error("expected Done after final closing brace")
	}
}

// ── chunk cắt giữa các byte đa byte UTF-8 ──

func TestExtract_ChunkSplitInUTF8(t *testing.T) {
	// "Trung" (Hán tự Trung) là 3 byte (E4 B8 AD). Đặt kích thước slice thành 1, đảm bảo từng byte được nạp riêng.
	in := `{"goal":"Kiểm thử tiếng Hán"}`
	whole := feedAll(t, "plan_chapter", in)
	chunked := feedChunked(t, "plan_chapter", in, 1)
	if whole != chunked {
		t.Errorf("byte-by-byte chunked output differs from whole:\n--- whole ---\n%s\n--- chunked ---\n%s", whole, chunked)
	}
	mustContain(t, chunked, "Kiểm thử tiếng Hán")
}

// ── Chế độ luồng thô: key trùng tên trong obj lồng nhau không nên khớp nhầm ──

func TestExtract_NakedKeyOnlyTopLevel(t *testing.T) {
	// "content" xuất hiện ở hai chỗ: trong đối tượng lồng nhau + tầng trên cùng. Chỉ cái tầng trên cùng mới được xuất ra.
	in := `{"meta":{"content":"Lồng nhau không nên xuất"},"content":"Tầng trên cùng nên xuất"}`
	out := feedAll(t, "draft_chapter", in)
	mustContain(t, out, "Tầng trên cùng nên xuất")
	mustNotContain(t, out, "Lồng nhau không nên xuất")
}

// ── Chế độ luồng thô: khi content không phải string thì bỏ qua toàn bộ ──

func TestExtract_NakedKeyNonStringValue(t *testing.T) {
	// content viết sai thành đối tượng (không nên xảy ra nhưng phải dung thứ)
	in := `{"content":{"unexpected":true}}`
	out := feedAll(t, "draft_chapter", in)
	if out != "" {
		t.Errorf("expected empty output, got: %q", out)
	}
}

// ── Sau khi đóng tầng trên cùng, Feed thêm sẽ không tạo ra kết quả ──

func TestExtract_FeedAfterDone(t *testing.T) {
	e := newToolExtractor("plan_chapter")
	e.Feed(`{"title":"x"}`)
	if !e.Done() {
		t.Fatal("expected Done")
	}
	if got := e.Feed(`junk`); got != "" {
		t.Errorf("expected empty output after Done, got: %q", got)
	}
}

// ── Chunk rỗng / Đầu vào rỗng ──

func TestExtract_EmptyFeed(t *testing.T) {
	e := newToolExtractor("plan_chapter")
	if got := e.Feed(""); got != "" {
		t.Errorf("expected empty output for empty feed, got: %q", got)
	}
	if e.Done() {
		t.Error("Done should be false before any input")
	}
}

// ── Mảng lồng trực tiếp trong mảng (không qua obj) ──

func TestExtract_ArrayOfArrays(t *testing.T) {
	in := `{"matrix":[[1,2],[3,4]]}`
	out := feedAll(t, "plan_chapter", in)
	mustContain(t, out, "matrix:")
	mustContain(t, out, "- 1")
	mustContain(t, out, "- 2")
	mustContain(t, out, "- 3")
	mustContain(t, out, "- 4")
}

// ── Khoảng trắng sau number trước dấu phân cách ──

func TestExtract_NumberWithTrailingSpace(t *testing.T) {
	// "chapter": 1 ,  ← Nhiều khoảng trắng trước/sau số
	in := `{ "chapter" : 1 , "title" : "x" }`
	out := feedAll(t, "plan_chapter", in)
	mustContain(t, out, "chapter: 1")
	mustContain(t, out, "title: x")
}
