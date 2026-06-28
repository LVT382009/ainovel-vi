// Package store 提供基于tệp系统持久化lưu trữ.
//
// 架构:1 个 IO 基座 + 多个子lưu trữ + 1 个组合根.
// 每个子lưu trữ持有独立 IO 实例和独立 sync.RWMutex.
// 主要领域（Progress,Outline,Drafts,Summaries 等）读写互khôngchặn;
// WorldStore sẽ多个低频小领域合并共享一把锁.
//
// 组合根 Store 持有所有子lưu trữ引用，并负责liên miềnnguyên tử操作
// （ExpandArc,AppendVolume,ClearHandledSteer）.
//
// 子lưu trữ划分:
//   - ProgressStore: 进度主trạng thái（meta/progress.json）
//   - OutlineStore: trước提,đại cương（扁平/分层）,指南针
//   - DraftStore: chương构思,草稿,终稿
//   - SummaryStore: 章/弧/卷tóm tắt
//   - RunMetaStore: 运行元dữ liệu（model,干预历史）
//   - SignalStore: 一次性tín hiệutệp（PendingCommit khôi phục）
//   - CheckpointStore: step 级 checkpoint（meta/checkpoints.jsonl）
//   - RuntimeStore: 运行时sự kiệnhàng đợi（meta/runtime/*.jsonl）
//   - CharacterStore: nhân vật档案,trạng thái快照
//   - WorldStore: 时间线,tiềm ẩn,quan hệ,trạng thái变化,世界规则,风格规则,xem xét
package store
