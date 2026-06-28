// Package imp 实现bên ngoài小说chương导入với反推.
//
// 核心思路:用 LLM 反推 foundation + 每章事实，复用现有 save_foundation /
// commit_chapter công cụnguyên tử三件套ghi xuống.导入hoàn thànhsau store trạng thái等同于"写完 N 章
// sau崩溃"，调用方调 host.Resume() 即可không có缝续写.
//
// không走 Coordinator:导入是确定性回放，không属于 LLM 决策范畴;让 Coordinator
// 介入只会引入không确定性.本包直接调 LLM 客户端 + 调công cụ.
package imp

import "time"

// Chapter 是切分sau单个chương.
type Chapter struct {
	Title   string
	Content string
}

// Options 控制导入行为.
type Options struct {
	// SourcePath 必填.单个 txt/md tệpđường dẫn.
	SourcePath string

	// ResumeFrom 可选.từ第 N 章bắt đầu导入;0 / 1 表示từ头.
	// 若 > 1，会跳过 Foundation 反推（认为đãghi xuống）.
	ResumeFrom int
}

// Stage 表示导入流程hiện tại阶段.
type Stage string

const (
	StageSplitting  Stage = "splitting"
	StageFoundation Stage = "foundation"
	StageChapter    Stage = "chapter"
	StageDone       Stage = "done"
	StageError      Stage = "error"
)

// Event 是导入流程对外发出进度sự kiện.
type Event struct {
	Time    time.Time
	Stage   Stage
	Current int    // chapter 阶段hiện tại章号;其它阶段为 0
	Total   int    // 总章数
	Message string // 人类可读mô tả
	Err     error  // StageError 时携带
}
