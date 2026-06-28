// Package imp thực hiện import và suy luận ngược các chuong tiểu thuyết bên ngoài.
//
// Ý chính: dùng LLM suy luận ngược foundation + sự thật mỗi chuong, tái sử dụng
// save_foundation / commit_chapter với bộ ba nguyên tử để ghi đĩa. Sau khi import
// xong, trạng thái store tương đương "đã viết xong N chuong rồi rơi", bên gọi chỉ
// cần gọi host.Resume() để tiếp tục viết liền mạch.
//
// Không dùng Coordinator: import là phát lại xác định, không thuộc phạm vi quyết
// định của LLM; để Coordinator can thiệp chỉ thêm không xác định. Package này gọi
// trực tiếp client LLM + gọi công cụ.
package imp

import "time"

// Chapter là một chuong sau khi chia cắt.
type Chapter struct {
	Title   string
	Content string
}

// Options điều khiển hành vi import.
type Options struct {
	// SourcePath bắt buộc. Đường dẫn file txt/md đơn.
	SourcePath string

	// ResumeFrom tùy chọn. Bắt đầu import từ chuong thứ N; 0 / 1 nghĩa là từ đầu.
	// Nếu > 1, sẽ bỏ qua suy luận ngược Foundation (coi như đã ghi đĩa).
	ResumeFrom int
}

// Stage biểu diễn giai đoạn hiện tại của quy trình import.
type Stage string

const (
	StageSplitting  Stage = "splitting"
	StageFoundation Stage = "foundation"
	StageChapter    Stage = "chapter"
	StageDone       Stage = "done"
	StageError      Stage = "error"
)

// Event là sự kiện tiến độ gửi ra ngoài từ quy trình import.
type Event struct {
	Time    time.Time
	Stage   Stage
	Current int    // so chuong hien tai cua giai doan chapter; giai doan khac la 0
	Total   int    // tong so chuong
	Message string // mo ta kha doc con nguoi
	Err     error  // kem theo khi StageError
}
