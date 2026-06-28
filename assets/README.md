# assets Sơ đồ nội dung

Trước khi thêm "một đoạn văn / một tài liệu / một quy tắc" vào hệ thống, hãy tra bảng dưới đây xác định nơi thuộc về, rồi xem cách kết nối.

| Thư mục | Chứa gì | Ai tiêu thụ | Cách kết nối |
|---|---|---|---|
| `prompts/` | System prompt thường trú cho các vai (coordinator / writer / editor / architect×2) và prompt tác vụ dùng một lần (import×2 / simulation×2) | `agents/build.go` lắp ráp; imp / sim runner | Trường `Prompts` trong `load.go`. Lưu ý: simulation_guidance được `load.go` chèn vào lúc tải, trong tệp md không nhìn thấy |
| `references/` | Tài liệu kiến thức viết không phụ thuộc đề tài. Không vào system prompt, do novel_context cắt theo vai / chương rồi chèn vào `reference_pack` | writer / editor / architect | **Ba chỗ kết nối**: `tools.References` thêm trường + `load.go` loadReferences đọc + `novel_context.go` writerReferences / architectReferences chèn. Đưa vào thư mục không tự động tải |
| `references/genres/<style>/` | Kiến thức đặc thù đề tài (style-references / arc-templates) | Cùng trên, tải khi `style != default` | `load.go` loadReferences |
| `rules/` | Giá trị mặc định quy tắc cơ học (số chữ / từ cấm / từ mệt mỏi), khi commit do mã kiểm tra cưỡng bức | rules loader hợp nhất ba tầng: nội tại → `~/.ainovel/rules/` → dự án `./.ainovel/rules/` | `rules/default.md`; định dạng tầng người dùng xem `rules.md.example` ở thư mục gốc. Chỉ đặt chuỗi cố định độ dài xác định, mẫu có biến giao editor phán đoán ngữ nghĩa |
| `styles/<style>.md` | Chỉ thị phong cách viết đề tài | Ghép vào **writer** system prompt (`agents/build.go`) | Tên tệp tức giá trị `config.style`. Với `references/genres/<style>/` là hai dạng của cùng một khái niệm đề tài: trước là chỉ thị phong cách, sau là tài liệu kiến thức |

## Phán đoán nơi thuộc về của nội dung mới (năm câu hỏi)

1. Quy trình này bắt buộc phải được **bảo đảm**? → Không viết prompt, viết ràng buộc mã (StopAfterTools / thủ vệ công cụ / Flow Router)
2. Đây là dữ liệu phán đoán phân công (khi nào cử ai)? → `prompts/coordinator.md`
3. Đây là tiêu chuẩn thẩm mỹ / thực thi cho một vai nào đó? → `prompts/<role>.md`
4. Đây là quy tắc cơ học liệt kê được (từ cấm / số chữ / ngưỡng)? → `rules/` (mã cưỡng bức, chi phí LLM bằng không)
5. Đây là tài liệu kiến thức viết? → `references/` (nhớ ba chỗ kết nối)

## Bảo đảm nhất quán

Đường dẫn tín phong mà prompt trích dẫn (`working_memory.*` v.v.) và tài liệu tham số commit_chapter của writer.md
do `prompts_consistency_test.go` cơ kiểm — hai loại trôi dạt này không báo lỗi, chỉ khiến mô hình lặng lẽ hóa ngốc, dựa vào đèn đỏ kiểm thử để phơi bày.
Đoạn quy trình trong prompt là "sổ tay người dùng", chân lý quy trình nằm ở tầng mã; khi hai bên thất thoát thì lấy mã làm chuẩn và quay lại sửa prompt.
