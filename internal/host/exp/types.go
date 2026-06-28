// Package exp thực hiện khả năng xuất các chương đã hoàn thành.
//
// Đối xứng với imp/: IO thuần nội bộ, không phụ thuộc LLM, không thay đổi trạng thái store. Xuất có thể
// chạy đồng thời với Coordinator (chỉ đọc Progress + bản thảo cuối chương), thuộc năng lực ngang.
//
// Phiên bản đầu chỉ hỗ trợ TXT; EPUB để vòng sau.
package exp

import "github.com/ainovel-vi/ainovel-cli/internal/store"

// Format xác định định dạng xuất.
type Format string

const (
	// FormatTXT xuất văn bản thuần.
	FormatTXT Format = "txt"
	// FormatEPUB container EPUB 3 chuẩn (zip + xhtml).
	FormatEPUB Format = "epub"
)

// Options điều khiển hành vi xuất. Zero-value tương đương "xuất toàn bộ ra đường dẫn mặc định, báo lỗi khi file đã tồn tại".
//
// Bố cục: 《Tên sách》 → Dấu phân tập → Nội dung chương. Hai loại dữ liệu nội bộ không đưa vào xuất: premise (bản vẽ sáng tác,
// chứa độc giả mục tiêu / điểm tiêu dùng cốt lõi / vùng cấm viết v.v. meta thông tin hậu trường, dành cho tác giả và engine, không phải lời tựa cho độc giả);
// dấu phân chuỗi (dưới góc nhìn độc giả, chuỗi là cấu trúc nội bộ quá chi tiết). Tên sách và dấu phân tập luôn giữ lại.
type Options struct {
	// Format khi chuỗi rỗng thì suy luận từ hậu tố OutPath (.txt → TXT, .epub → EPUB);
	// khi OutPath cũng rỗng thì trở về FormatTXT. Bên gọi SDK có thể chỉ định rõ để bỏ qua suy luận.
	Format Format

	// OutPath đường dẫn file xuất; rỗng nghĩa là {novelDir}/{NovelName}.{ext},
	// ext do Format quyết định (NovelName rỗng thì dùng tên thư mục).
	OutPath string

	// From / To phạm vi chương, khoảng đóng. 0 nghĩa là từ chương 1 / đến chương cuối cùng.
	// Chương chưa hoàn thành trong phạm vi sẽ bị bỏ qua và ghi vào Result.Skipped, không xem là lỗi.
	From, To int

	// Overwrite có ghi đè khi file tồn tại không; mặc định từ chối.
	Overwrite bool
}

// Deps là các phụ thuộc cần cho Run. Chỉ store; xuất không cần LLM, prompt, bundle.
type Deps struct {
	Store *store.Store
}

// Result là tóm tắt sản phẩm của một lần xuất thành công.
type Result struct {
	// Path đường dẫn file thực tế đã ghi (tuyệt đối hoặc tương đối do bên gọi truyền vào).
	Path string
	// Chapters số chương thực tế đã ghi.
	Chapters int
	// Bytes số byte file (UTF-8).
	Bytes int
	// Skipped số chương nằm trong phạm vi yêu cầu nhưng chưa hoàn thành.
	Skipped []int
}
