// Package exp triển khaiđãhoàn thànhchươngxuất能力.
//
// với imp/ 对称:纯cục bộ IO，khôngphụ thuộc LLM，không改 store trạng thái.xuất可以với
// Coordinator đồng thờiđang chạy(只读 Progress + chươngbản cuối)，属于横向能力.
//
// 第一版只ủng hộ TXT;EPUB 留待下一轮.
package exp

import "github.com/voocel/ainovel-cli/internal/store"

// Format nhận dạngxuấtđịnh dạng.
type Format string

const (
	// FormatTXT 纯văn bảnxuất.
	FormatTXT Format = "txt"
	// FormatEPUB chuẩn mực EPUB 3 container(zip + xhtml).
	FormatEPUB Format = "epub"
)

// Options 控制xuất行为.zero-value tương đương于"xuất全本到mặc địnhđường dẫn，tệp存在时报错".
//
// 版式:书名 → tập分隔 → chươngnội dung chính.两类nội bộdữ liệukhông进xuất:premise(sáng tác蓝图，
// 含mục tiêuđộc giả / lõi消费点 / 写作禁区等sau台元信息，给tác giảvới引擎看，không是độc giả序);
// chuỗi分隔(độc giảgóc nhìn下chuỗi是过细nội bộcấu trúc).书名vớitập分隔始终保留.
type Options struct {
	// Format 空chuỗi ký tự时由 OutPath sau缀suy luận(.txt → TXT，.epub → EPUB);
	// OutPath 也为空时quay lại FormatTXT.SDK 调用方可rõ指定以bỏ quasuy luận.
	Format Format

	// OutPath xuấttệpđường dẫn;空表示 {novelDir}/{NovelName}.{ext}，
	// ext 由 Format 决定(NovelName 为空则用thư mục名).
	OutPath string

	// From / To chươngphạm vi，闭khoảng.0 表示từ第 1 章 / 到最sau一章.
	// phạm vi内chưahoàn thànhchương会đượcbỏ qua并ghi Result.Skipped，không视为lỗi.
	From, To int

	// Overwrite tệp存在时是否覆盖;mặc địnhtừ chối.
	Overwrite bool
}

// Deps 是 Run 所需phụ thuộc.仅 store;xuấtkhông có需 LLM,prompt,bundle.
type Deps struct {
	Store *store.Store
}

// Result 是一次thành côngxuất产物tóm tắt.
type Result struct {
	// Path 实际ghitệpđường dẫn(绝对或调用方传入相对).
	Path string
	// Chapters 实际ghichương数.
	Chapters int
	// Bytes tệpbyte数(UTF-8).
	Bytes int
	// Skipped 落在yêu cầuphạm vi内但chưahoàn thànhchương号.
	Skipped []int
}
