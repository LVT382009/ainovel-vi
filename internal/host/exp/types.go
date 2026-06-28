// Package exp 实现đãhoàn thànhchương导出能力.
//
// với imp/ 对称:纯本地 IO，không依赖 LLM，không改 store trạng thái.导出可以với
// Coordinator đồng thời运行（只读 Progress + chương终稿），属于横向能力.
//
// 第一版只支持 TXT;EPUB 留待下一轮.
package exp

import "github.com/voocel/ainovel-cli/internal/store"

// Format 标识导出格式.
type Format string

const (
	// FormatTXT 纯văn bảnxuất.
	FormatTXT Format = "txt"
	// FormatEPUB 标准 EPUB 3 容器（zip + xhtml）.
	FormatEPUB Format = "epub"
)

// Options 控制导出行为.zero-value 等价于"导出全本到mặc địnhđường dẫn，tệp存在时报错".
//
// 版式:书名 → 卷分隔 → chương正文.两类nội bộdữ liệukhông进导出:premise（创作蓝图，
// 含目标读者 / 核心消费点 / 写作禁区等sau台元信息，给作者với引擎看，không是读者序）;
// 弧分隔（读者视角下弧是过细nội bộcấu trúc）.书名với卷分隔始终保留.
type Options struct {
	// Format 空字符串时由 OutPath sau缀推断（.txt → TXT，.epub → EPUB）;
	// OutPath 也为空时quay lại FormatTXT.SDK 调用方可显式指定以跳过推断.
	Format Format

	// OutPath xuấttệpđường dẫn;空表示 {novelDir}/{NovelName}.{ext}，
	// ext 由 Format 决定（NovelName 为空则用thư mục名）.
	OutPath string

	// From / To chương范围，闭区间.0 表示từ第 1 章 / 到最sau一章.
	// 范围内chưahoàn thànhchương会được跳过并ghi Result.Skipped，không视为lỗi.
	From, To int

	// Overwrite tệp存在时是否覆盖;mặc định拒绝.
	Overwrite bool
}

// Deps 是 Run 所需依赖.仅 store;导出không có需 LLM,prompt,bundle.
type Deps struct {
	Store *store.Store
}

// Result 是一次成功导出产物tóm tắt.
type Result struct {
	// Path 实际ghitệpđường dẫn（绝对或调用方传入相对）.
	Path string
	// Chapters 实际ghichương数.
	Chapters int
	// Bytes tệp字节数（UTF-8）.
	Bytes int
	// Skipped 落在请求范围内但chưahoàn thànhchương号.
	Skipped []int
}
