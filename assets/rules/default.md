---
# Quy tắc mặc định tích hợp dự án (Phiên bản an toàn Giai đoạn 1)
#
# Chỉ đặt các ràng buộc mặc định "có thể kiểm tra cơ giới + ít tranh cãi".
# Các sở thích thẩm mỹ phi cơ giới (như xu hướng phong cách)
# hiện vẫn do writer.md / editor.md đảm nhận, đợi Giai đoạn 1.5
# (sau khi kiểm chứng F1 thủ công xác nhận hiệu lực ràng buộc
# working_memory) mới quyết định có chuyển vào file này không.
#
# Người dùng có thể ghi đè trường thường tại thư mục ./.ainovel/rules/
# hoặc ~/.ainovel/rules/ (bất kỳ file .md nào bên trong);
# fatigue_words hợp nhất theo từ, cùng từ do nguồn gần hơn ghi đè ngưỡng.
# Xem chi tiết ngữ nghĩa trường tại rules.md.example gốc dự án.

# Phạm vi số chữ mỗi chương: sai lệch <20% cảnh báo; >=20% lỗi.
chapter_words: 3000-6000

# Danh sách đen cụm từ: xuất hiện >=1 lần tức error.
# Checker khớp chuỗi con bề mặt, không có ký tự đại diện,
# nên chỉ đặt các câu sáo AI "chuỗi cố định chiều dài cố định" (ít tranh cãi);
# mẫu có biến (như "không phải X mà là Y")
# khớp bề mặt không bắt được, thuộc lớp ngữ nghĩa anti-ai-tone.md.
# Gạch ngang dài "——" hợp pháp khi đối thoại bị ngắt, có tranh cãi,
# không vào mặc định tích hợp, dành cho ./.ainovel/rules/ tự cấu hình.
forbidden_phrases:
  - "ở một mức độ nào đó"
  - "đáng chú ý là"
  - "không hiểu vì sao"
  - "cảm xúc lẫn lộn"

# Giới hạn mềm từ mệt mỏi: commit_chapter sẽ kiểm tra số lần xuất hiện
# mỗi chương, vượt ngưỡng báo warning.
# Đây là các từ quá mức thường gặp trong tiểu thuyết/văn mạng,
# anti-ai-tone.md có gợi ý ngữ nghĩa cùng hướng — tín hiệu hai nguồn nhất quán.
# Sáu mục sau (như một/im lặng/không nói gì/X hơi) đến từ thực chứng
# sản phẩm chạy dài 196 chương: sáo ngữ truyền thống đã bị
# bảng tiêu diệt, nhưng mô hình chuyển dùng các "từ nhịp" này
# trung bình 5-7 lần mỗi chương; ngưỡng nới rộng dung tú sử dụng bình thường.
fatigue_words:
  không khỏi: 1
  thế mà: 1
  như thể: 2
  ngoài ra: 1
  tuy nhiên: 2
  một tia: 2
  một vệt: 2
  một luồng: 2
  tựa như: 1
  không tự chủ: 1
  như một: 3
  im lặng: 2
  không nói gì: 2
  vài hơi: 3
  một hơi: 3
  mấy hơi: 2
---
