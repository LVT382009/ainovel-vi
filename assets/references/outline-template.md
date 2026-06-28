# Mẫu lập dàn ý

Vai trò của mẫu này không phải là ép tất cả các tác phẩm vào một độ dài cố định, mà giúp đánh giá cấp độ tác phẩm trước, rồi mới chọn mức chi tiết của dàn ý.

## Bước 1: Đánh giá cấp độ độ dài tác phẩm

### Truyện ngắn / Truyện đơn quyển

- Phù hợp: xung đột đơn, mục tiêu đơn, ít nhân vật, kết cục tập trung
- Độ dài tham khảo: 8-25 chương
- Định dạng gợi ý: phẳng `outline`

### Truyện trung bình / Truyện nhiều giai đoạn

- Phù hợp: có thăng cấp theo giai đoạn, vài tuyến phụ, quan hệ nhân vật có thay đổi
- Độ dài tham khảo: 25-60 chương
- Định dạng gợi ý: phẳng `outline` hoặc phân tầng nhẹ

### Truyện dài kỳ / Truyện kiểu web

- Phù hợp: thể loại tự nhiên có không gian thăng cấp liên tục, sức căng quan hệ dài hạn, nhiều mục tiêu giai đoạn, thế giới mở rộng được, mystery dài hạn hoặc tuyến trưởng thành dài hạn
- Độ dài tham khảo: 80-200+ chương
- Định dạng gợi ý: phân tầng `layered_outline`

## Bước 2: Xác định có bắt buộc dùng dàn ý phân tầng hay không

Chỉ cần thoả mãn bất kỳ 2 điều kiện dưới đây, hãy ưu tiên dùng `layered_outline`:

- Thế giới quan cần mở rộng từng bước, chứ không phải kể hết một lần
- Sự trưởng thành của nhân vật chính không phải một bước nhảy, mà là thăng cấp nhiều giai đoạn
- Quan hệ nhân vật sẽ thay đổi liên tục qua nhiều giai đoạn
- Giữa kỳ và hậu kỳ tồn tại mâu thuẫn chính thuộc các kiểu khác nhau
- Cần nhiều lần chuyển đổi bản đồ/thế lực/nhân thân/mục tiêu
- Thể loại rõ ràng giống tiểu thuyết thương mại dài kỳ hơn là truyện đơn quyển

## Bước 3: Truyện dài tuyệt đối không nên trực tiếp làm "liệt kê chương cả cuốn sách theo dạng sổ sách"

Thứ tự lập dàn ý truyện dài nên là:

1. Điểm bán hàng và sự khác biệt hóa của tác phẩm
2. Động cơ câu chuyện dài hạn
3. Chủ đề và thăng cấp cấp quyển
4. Mục tiêu cấp cung và bước ngoặt giai đoạn
5. Sự kiện cấp chương và lưỡi câu

Cách làm sai:

- Viết tóm tắt 20 chương trước, rồi cố gắng kéo dài ra
- Mỗi quyển đều lặp lại "gặp địch-mạnh lên-đổi bản đồ"
- Chỉ có thăng cấp tuyến chính, không có thăng cấp quan hệ
- Giai đoạn đầu tiêu hết tất cả bí mật lớn, giữa và hậu kỳ chỉ có thể lặp lại khuôn mẫu

## Mẫu dàn ý phẳng (Truyện ngắn/trung bình)

```json
[
  {
    "chapter": 1,
    "title": "Tiêu đề chương",
    "core_event": "Sự kiện cốt lõi của chương",
    "hook": "Lưỡi câu cuối chương",
    "scenes": ["Cảnh 1", "Cảnh 2", "Cảnh 3"]
  }
]
```

## Mẫu dàn ý phân tầng (Truyện dài - Mở rộng quyển-cung đôi lớp)

Lập dàn ý ban đầu áp dụng quyển-cung đôi lớp: 2 quyển đầu có khung cung, các quyển còn lại là quyển khung; cung đầu tiên có chương chi tiết.

```json
[
  {
    "index": 1,
    "title": "Tiêu đề quyển thứ nhất",
    "theme": "Mâu thuẫn cốt lõi/chủ đề mới thêm của quyển này",
    "arcs": [
      {
        "index": 1,
        "title": "Cung thứ nhất（đã mở rộng）",
        "goal": "Mục tiêu cục bộ, sức cản và bước ngoặt",
        "chapters": [
          {"chapter": 1, "title": "Tiêu đề chương", "core_event": "Sự kiện cốt lõi", "hook": "Lưỡi câu cuối chương", "scenes": ["Cảnh 1", "Cảnh 2"]}
        ]
      },
      {
        "index": 2,
        "title": "Cung thứ hai（cung khung）",
        "goal": "Tổng quan mục tiêu của cung này",
        "estimated_chapters": 12,
        "chapters": []
      }
    ]
  },
  {
    "index": 2,
    "title": "Tiêu đề quyển thứ hai",
    "theme": "Chủ đề quyển thứ hai",
    "arcs": [
      {"index": 1, "title": "Tiêu đề cung", "goal": "Mục tiêu cung", "estimated_chapters": 15, "chapters": []},
      {"index": 2, "title": "Tiêu đề cung", "goal": "Mục tiêu cung", "estimated_chapters": 10, "chapters": []}
    ]
  },
  {
    "index": 3,
    "title": "Tiêu đề quyển thứ ba（quyển khung）",
    "theme": "Phương hướng chủ đề quyển thứ ba",
    "estimated_chapters": 60,
    "arcs": []
  }
]
```

- Mở rộng cấp cung: khi việc viết tiến tới cung khung, Architect mở rộng các chương chi tiết của cung đó
- Mở rộng cấp quyển: khi việc viết tiến tới quyển khung, Architect mở rộng cấu trúc cung của quyển đó + các chương của cung đầu tiên

## Danh sách kiểm tra cấp quyển cho truyện dài

Mỗi quyển đều phải trả lời:

- Quyển này bổ sung thông tin thế giới nào?
- Quyển này nâng cấp mâu thuẫn cốt lõi nào?
- Quyển này cho nhân vật chính được gì, đồng thời mất gì?
- Quyển này làm thay đổi quan hệ nhân vật chính ra sao?
- Sau khi quyển này kết thúc, tại sao câu chuyện bắt buộc phải đi vào quyển tiếp theo?

## Danh sách kiểm tra cấp cung cho truyện dài

Mỗi cung đều phải trả lời:

- Mục tiêu rõ ràng của cung này là gì?
- Sức cản đến từ ai, quy tắc nào, cái giá nào?
- Điểm ngoặt là gì?
- Sau khi cung này kết thúc, những trạng thái nào đã thay đổi không thể đảo ngược?

## Danh sách kiểm tra cấp chương

- Mỗi chương phải phục vụ mục tiêu của cung mà nó thuộc về
- Mỗi chương phải chứa một sự kiện thúc đẩy tiến trình không thể xóa bỏ
- Lưỡi câu phải đa dạng hoá, đừng chỉ dựa vào một kiểu "phát hiện bí mật"
- Các chương đầu không thể chỉ "giới thiệu thế giới", phải đồng thời thúc đẩy nhân vật và xung đột
