// Package store 提供基于tệp系统bền化lưu trữ.
//
// kiến trúc:1 个 IO 基座 + 多个子lưu trữ + 1 个tổ hợp根.
// 每个子lưu trữ持有độc lập IO thể hiện和độc lập sync.RWMutex.
// chínhlĩnh vực(Progress,Outline,Drafts,Summaries 等)读写互khôngchặn;
// WorldStore sẽ多个低频小lĩnh vựchợp nhất共享一把锁.
//
// tổ hợp根 Store 持有所有子lưu trữtham chiếu，并负责liên miềnnguyên tử操作
// (ExpandArc,AppendVolume,ClearHandledSteer).
//
// 子lưu trữ划分:
// - ProgressStore: tiến độ主trạng thái(meta/progress.json)
// - OutlineStore: trước提,đại cương(扁平/分层),hướng dẫn针
// - DraftStore: chươngxây dựng,nháp,bản cuối
// - SummaryStore: 章/chuỗi/tậptóm tắt
// - RunMetaStore: đang chạy元dữ liệu(model,干预lịch sử)
// - SignalStore: 一次性tín hiệutệp(PendingCommit khôi phục)
// - CheckpointStore: step 级 checkpoint(meta/checkpoints.jsonl)
// - RuntimeStore: đang chạy时sự kiệnhàng đợi(meta/runtime/*.jsonl)
// - CharacterStore: nhân vật档案,trạng tháiảnh chụp nhanh
// - WorldStore: dòng thời gian,tiềm ẩn,quan hệ,trạng tháithay đổi,世界quy tắc,风格quy tắc,xem xét
package store
