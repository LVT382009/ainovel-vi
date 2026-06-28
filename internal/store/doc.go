// Package store cung cấp lưu trữ bền vững dựa trên hệ thống tệp.
//
// Kiến trúc: 1 nền tảng IO + nhiều sub-store + 1 gốc tổ hợp.
// Mỗi sub-store giữ một instance IO độc lập và một sync.RWMutex độc lập.
// Các lĩnh vực chính (Progress, Outline, Drafts, Summaries, v.v.) đọc ghi không chặn nhau;
// WorldStore gộp nhiều lĩnh vực nhỏ tần suất thấp chia sẻ một khóa.
//
// Gốc tổ hợp Store giữ tham chiếu đến tất cả sub-store, chịu trách nhiệm thao tác nguyên tử liên lĩnh vực
// (ExpandArc, AppendVolume, ClearHandledSteer).
//
// Phân chia sub-store:
//   - ProgressStore: trạng thái chính tiến độ (meta/progress.json)
//   - OutlineStore: tiền đề, đại cương (phẳng/phân tầng), la bàn
//   - DraftStore: ý tưởng chuong, bản nháp, bản cuối
//   - SummaryStore: tóm tắt chuong/chuoi/tap
//   - RunMetaStore: siêu dữ liệu chạy (mô hình, lịch sử can thiệp)
//   - SignalStore: tệp tín hiệu dùng một lần (khôi phục PendingCommit)
//   - CheckpointStore: checkpoint cấp step (meta/checkpoints.jsonl)
//   - RuntimeStore: hàng đợi sự kiện runtime (meta/runtime/*.jsonl)
//   - CharacterStore: hồ sơ nhan vat, ảnh chụp trạng thái
//   - WorldStore: dòng thời gian, tiềm ẩn, quan hệ, thay đổi trạng thái, quy tắc thế giới, quy tắc phong cách, xem xet
package store
