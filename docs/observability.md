# Sổ tay Quan sát

Khi chạy tiểu thuyết dài, làm sao biết các cơ chế có thực sự hoạt động không?

Tài liệu này không phải là sao chép lại các quy tắc diag, mà hướng tới **thực tế vận hành**: khi bạn chạy đến chương N, nên mở file nào, xem trường nào, đánh giá khỏe hay bất thường.

---

## 1. Quy trình khắc phục tổng quát

```
1. /diag                       # Tự động chẩn đoán, xem vùng Findings
2. cd output/{novel}/meta/     # Trực tiếp cat các artifact quan trọng
3. cat meta/sessions/coordinator.jsonl | tail  # Xem vài vòng hành vi LLM gần nhất
```

Những việc `/diag` không bao phủ được (bao gồm các mục "chờ bổ sung chẩn đoán" liệt kê trong tài liệu này), cần bước 2-3 kiểm tra thủ công.

### Báo issue: Xuất chẩn đoán đã ẩn danh

Mỗi lần `/diag` đều viết thêm `output/{novel}/meta/diag-export.md`—một bản chẩn đoán **đã loại bỏ dữ liệu nhạy cảm** (nội dung tiểu thuyết / prompt / suy nghĩ đã bị xóa, chỉ giữ lại bộ xương hành vi: tên công cụ, chuỗi lỗi, số lần lặp lại, phase/flow, step bị kẹt, phân loại lỗi log). Gặp vấn đề vòng lặp vô hạn / gián đoạn, chỉ cần dán file này vào GitHub issue, người bảo trì sẽ căn cứ vào đó để định vị, không cần dữ liệu `output/` của người dùng.

---

## 2. Bảng tra nhanh artifact quan trọng

Sắp xếp theo "đường khắc phục sự cố phổ biến nhất khi có vấn đề":

| Artifact | Đường dẫn | Xem gì | Khỏe | Bất thường |
|---|---|---|---|---|
| Tiến độ | `meta/progress.json` | `phase` / `flow` / `completed_chapters` | phase tiến đơn điệu, flow nằm trong tập hợp hợp lệ | phase lùi / flow kẹt ở trạng thái nào đó |
| La bàn | `meta/compass.json` | `last_updated` chênh lệch với chương gần nhất | gap < 15 chương | gap > 15 chương (CompassDrift trúng) |
| Danh sách nhân vật phụ | `meta/cast_ledger.json` | Số mục / tỷ lệ điền brief_role / tính nhất quán tên | Xem §4 | Xem §4 |
| Sổ foreshadow | `meta/foreshadow.json` | Số chương đình trệ dài nhất trong `status="planted"` | < số_chương/3 | > số_chương/3 (StaleForeshadow trúng) |
| Đại cương | `meta/layered_outline.json` | Số chương chưa viết còn lại trongtập hiện tại | Đã triển khai trước 1-2 chương | Viết đến chương hiện tại nhưng chương tiếp không có outline (OutlineExhausted) |
| Hồ sơ nhân vật | `meta/characters.json` | Có tìm được vai trò core/important trong tóm tắt N chương gần nhất không | Đều tìm được | Vắng mặt (GhostCharacter trúng) |
| Checkpoint | `meta/checkpoints.jsonl` | `step` của dòng gần nhất có tương ứng với progress không | Nhất quán | Không nhất quán (khôi phục sự cố chưa tự phục hồi) |
| Phiên Coordinator | `meta/sessions/coordinator.jsonl` | Mẫu tool_call trong 5-10 vòng gần nhất | Đẩy nhanh trong một vòng | Cùng một công cụ gọi lặp nhiều lần rỗng (kẹt vòng lặp) |

---

## 3. Quan sát la bàn (compass)

**Thời điểm sửa**: 2026-05-08 (commit `fix: update_compass công cụ tự điền last_updated`)

### Xem gì

```bash
cat output/{novel}/meta/compass.json
```

Ý nghĩa các trường:
- `ending_direction`: Hướng kết cục (nên nhất quán với đoạn "hướng kết cục" trong `premise.md`)
- `open_threads`: Luồng dài hoạt động (mỗi ranh giới tập do architect thêm/xóa)
- `estimated_scale`: Quy mô ước tính (như "4-6 tập", cập nhật tại ranh giới mỗi tập)
- `last_updated`: **Công cụ tự điền** là số chương hoàn thành lớn nhất tại thời điểm cập nhật (không phụ thuộc LLM tự điền nữa)

### Đánh giá mức độ khỏe

| Tín hiệu | Đánh giá |
|---|---|
| `last_updated` nằm trong phạm vi `[latest-15, latest]` | Khỏe |
| `last_updated` tụt hậu latest quá 15 chương | Architect không cập nhật tại ranh giới chuỗi/tập — kiểm tra prompt architect-long.md |
| `last_updated == 0` | **Dữ liệu bẩn trước lần sửa này**, lần update_compass tiếp theo sẽ tự phục hồi |
| `ending_direction` không khớp với đoạn "hướng kết cục" trong premise.md | Architect đã âm thầm thay đổi ý định người dùng——ghi lại, quyết định có đóng băng trường hay không (vấn đề thiết kế, xem todo.md) |

### Cách xác minh sửa chữa có hiệu quả

So sánh trước và sau khi chạy dài:
- **Trước khi sửa**: Chạy 30+ chương thì `compass.last_updated` đa phần là `0` hoặc một số chương sớm
- **Sau khi sửa**: Mỗi lần architect gọi `update_compass`, `last_updated` đều bị lớp công cụ ghi đè thành latest hiện tại

---

## 4. Quan sát danh sách nhân vật phụ (cast_ledger)

**Tính năng triển khai**: 2026-05-08 (commit `feat: thêm tự động theo dõi nhân vật phụ trong danh sách`)

### Xem gì

```bash
cat output/{novel}/meta/cast_ledger.json | jq 'length'                     # Tổng số mục
cat output/{novel}/meta/cast_ledger.json | jq '[.[] | select(.brief_role == "" or .brief_role == null)] | length'  # Số lượng thiếu brief_role
cat output/{novel}/meta/cast_ledger.json | jq '[.[] | select(.appearance_count >= 3)] | length'   # Xuất hiện thường xuyên (≥3 lần) số lượng
cat output/{novel}/meta/cast_ledger.json | jq 'sort_by(-.appearance_count) | .[:10]'  # 10 nhân vật xuất hiện nhiều nhất
```

### Đánh giá mức độ khỏe

| Chiều | Khỏe | Bất thường | Cách xử lý |
|---|---|---|---|
| **Số mục vs số chương đã hoàn thành** | Số mục ledger ≈ số chương đã hoàn thành × 0.3-0.6 | > số chương × 0.8 (nhân vật qua đường bị nhập sổ nhầm) | Kiểm tra đoạn `cast_intros` trong writer.md có đủ rõ ràng không |
| **Tỷ lệ điền brief_role** | Thiếu < 30% | Thiếu > 50% | Writer bỏ điền nghiêm trọng——prompt hướng dẫn không đủ |
| **Độ tương đồng tên giống nhau** | Không có trường hợp cùng người nhiều tên | Đồng thời xuất hiện "Lý X" / "Lão Lý" / "X chủ tiệm" | Trôi dạt tên LLM——thêm ràng buộc prompt "dùng tên nhất quán" hoặc thêm công cụ merge steer người dùng |
| **Nhân vật xuất hiện thường xuyên** | Mục có `appearance_count >= 5` rất ít | Nhiều mục xuất hiện tần suất cao xuyên chuỗi | Nên cân nhắc nâng cấp vào hồ sơ cốt lõi (kênh nâng giai đoạn 3) |
| **Recall có được tiêu thụ không** | Khi Writer viết nhân vật cũ, trường characters trong commit_chapter chứa tên đã có ở ledger | Writer phát minh lại cùng một tên (xuất hiện "Lão Chu A" và "Lão Chu B") | recent_cast recall chưa được tiêu thụ——kiểm tra đoạn "nhân vật phụ tiếp tục" trong writer.md |

### Xác minh luồng dữ liệu (đầu-đến-cuối)

Chạy 5 chương sau:
1. `cat meta/cast_ledger.json` không nên trống (trừ khi mỗi chương đều chỉ dùng nhân vật cốt lõi)
2. Nếu Writer ở chương 1 giới thiệu "Lão Chu":
   - Trong `cast_ledger`nên có mục `Lão Chu`, `appearance_count=1`
3. Nếu chương 5 lại viết Lão Chu:
   - `Lão Chu.appearance_count=2`, `last_seen_chapter=5`
4. Trong `meta/sessions/agents/writer-*.jsonl` chương 5, giá trị trả về của novel_context,nên thấy Lão Chu trong `episodic_memory.recent_cast`
5. Nếu bước trên đã thấy nhưng Writer không tiêu thụ (Lão Chu viết ra không khớp chương 1)——đây là vấn đề prompt

### Hiện chưa có chẩn đoán tự động (nhưng snapshot đã tải)

`diag.Snapshot.CastLedger` đã đọc trong `Load()`, có thể bị quy tắc tiêu thụ trực tiếp——nhưng hiện chưa viết quy tắc nào. Xác minh vẫn dựa vào lệnh `jq` thủ công phía trên.

Sau này nếu cần bổ sung quy tắc chẩn đoán (ứng viên):
- `CastBriefRoleMissing`: Cảnh báo khi tỷ lệ thiếu > 50%
- `CastBloat`: Cảnh báo khi số mục > số chương × 0.8
- `CastPromotionCandidate`: appearance_count ≥ 5và xuyên chuỗi → gợi ý nâng cấp

Đừng xác định ngưỡng lúc này——đợi dữ liệu chạy dài ra, xem phân phối thực tế rồi mới định. Mã quy tắc bản thân chỉ cần 30-50 dòng.

---

## 5. Writer có đang hoạt động đúng kỳ vọng không

Khi chạy dài thiên, điều quan tâm nhất là **Writer có thực sự hành xử theo prompt không**. Quan sát trực tiếp nhất là session log:

```bash
ls output/{novel}/meta/sessions/agents/    # Mỗi tiểu agent một jsonl
tail -50 output/{novel}/meta/sessions/agents/writer-*.jsonl
```

Xem vài hành vi cụ thể:

| Hành vi kỳ vọng | Thể hiện trong jsonl |
|---|---|
| Writer đã xem recent_cast | Trường `episodic_memory.recent_cast` trong giá trị trả về novel_context không rỗng |
| Writer đã điền cast_intros trong commit_chapter | Mảng tham số `cast_intros` trong tool_call không rỗng (chỉ ở chương giới thiệu nhân vật mới) |
| Writer đã dùng chương gợi ý liên quan | Số lần gọi `read_chapter` > 1 (mặc định 1 lần, vượt quágiải thích đã quay lại kiểm tra) |
| Writer không vi phạm thứ tự công cụ | Chuỗi tool_call nghiêm ngặt `novel_context → read_chapter → plan_chapter → draft_chapter → check_consistency → commit_chapter` |

Nếu trong jsonl thấy Writer gọi novel_context nhiều lần rỗng, hoặc sau commit_chapter lại gọi công cụ khác——đó là prompt chưa khống chế được.

---

## 6. Đường đỏ khi chạy dài 100+ chương

Khi chạy tiểu thuyết 100+ chương, bất kỳ điều kiện nào dưới đây trúng thì nên dừng lại khắc phục sự cố:

- [ ] CompassDrift trúng và kéo dài 2 chuỗi chưa loại bỏ
- [ ] Số mục cast_ledger > số chương đã hoàn thành × 0.8
- [ ] Tỷ lệ điền brief_role trong cast_ledger < 30%
- [ ] Cùng một nhân vật xuất hiệncó vẻ nhiều tên ("Lão Lý" / "Lý chủ tiệm" cùng tồn tại)
- [ ] Khi Writer viết chương mới không đọc nhân vật cũ đã có ở recent_cast (phát minh lặp)
- [ ] Trong phiên Coordinator xuất hiện liên tiếp ≥ 5 lần gọi novel_context rỗng
- [ ] Sau khi commit bất kỳ chương nào, `meta/checkpoints.jsonl` không có step `commit_chapter` tương ứng

4 điều đầu là mức độ khỏe của cơ chế mới lần này; 3 điều sau là tính ổn định của cơ chế đã có.

---

## 7. Quy phạm bảo trì tài liệu

**Khimới thêm artifact tầng sự kiện (tạo mới một `meta/*.json` / `meta/*.jsonl`), đồng bộ:**

1. Thêm một dòng tra nhanh trong §2 tài liệu này
2. Nếu artifact cần quan sát chuyên mục (không phải đánh giá đơn giản "có/không"), thêm đoạn chuyên đề §X
3. Nếu muốn chẩn đoán tự động, tải trong `internal/diag/snapshot.go::Load`, và thêm quy tắc trong `internal/diag/rules_*.go`

**Không nên:**
- Không nên sao chép toàn bộ quy tắc trong `internal/diag/` vào tài liệu này (đó là tài liệu tham khảo quy tắc, không phải sổ tay quan sát)
- Không nên viết quy tắc chẩn đoán cho mỗi cơ chế——ngưỡng dựa vào cảm giác sẽ sai, quan sát trước rồi mới bổ sung
