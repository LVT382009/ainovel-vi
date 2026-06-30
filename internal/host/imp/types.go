// Package imp thực hiện bên ngoài tiểu thuyết chương nhập với suy ngược.
//
// Ý chính: dùng LLM suy ngược foundation + sự thực mỗi chương, tái sử dụng hiện có save_foundation /
// commit_chapter công cụ nguyên tử bộ ba ghi xuống. Nhập hoàn thành sau store trạng thái tương đương "viết xong N chương
// sausập"，调用方调 host.Resume() 即可không có缝tiếp viết.
//
// không走 Coordinator:nhập vào是确定性回放，không属于 LLM quyết định范畴;让 Coordinator
// 介入只会引入không确定性.本包trực tiếp调 LLM máy khách + 调công cụ.
package imp

import "time"

// Chapter 是切分sau单个chương.
type Chapter struct {
	Title string
	Content string
}

// Options 控制nhập vào行为.
type Options struct {
	// SourcePath 必填.单个 txt/md tệpđường dẫn.
	SourcePath string

	// ResumeFrom tùy chọn.từ第 N 章bắt đầunhập vào;0 / 1 表示từ头.
	// 若 > 1，会bỏ qua Foundation 反推(认为đãghi xuống).
	ResumeFrom int
}

// Stage 表示nhập vàoquy trìnhhiện tạiphễu.
type Stage string

const (
	StageSplitting Stage = "splitting"
	StageFoundation Stage = "foundation"
	StageChapter Stage = "chapter"
	StageDone Stage = "done"
	StageError Stage = "error"
)

// Event 是nhập vàoquy trình对外发出tiến độsự kiện.
type Event struct {
	Time time.Time
	Stage Stage
	Current int // chapter phễuhiện tại章号;其它phễu为 0
	Total int // 总章数
	Message string // 人类可读mô tả
	Err error // StageError 时携带
}
