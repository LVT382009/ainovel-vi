# Tài liệu Quản lý Ngữ cảnh

Tài liệu này giải thích hệ thống quản lý ngữ cảnh hiện tại của `ainovel-cli`, bao gồm:

- Tại sao cần quản lý ngữ cảnh
- Ngữ cảnh đến từ đâu
- Cách nén, khôi phục, bàn giao tại thời điểm chạy
- Giá trị, điều kiện kích hoạt và trường hợp áp dụng của từng chiến lược
- Nên xem đâu trước khi có vấn đề

Mục tiêu không phải là giới thiệu khái niệm trừu tượng, mà là để người bảo trì tiếp theo chỉ cần mở tài liệu này là có thể nhanh chóng hiểu được triển khai hiện tại và điểm vào để khắc phục sự cố.

## 1. Mục tiêu Thiết kế

Quản lý ngữ cảnh của dự án này không phải là kịch bản trò chuyện chung, mà hướng đến kịch bản sáng tác tiểu thuyết. Nó cần giải quyết đồng thời nhiều loại vấn đề:

1. Cuộc hội thoại dài sẽ vượt quá cửa sổ ngữ cảnh của mô hình.
2. Sáng tác tiểu thuyết cần giữ lại không phải "lịch sử trò chuyện bản thân", mà là ký ức kể chuyện có cấu trúc.
3. Writer sau khi nén không được mất trạng thái nhân vật, điểm móc nối, kế hoạch chương, ràng buộc phong cách, mục cần sửa từ biên duyệt.
4. Khi khôi phục việc viết, không thể giả sử mô hình còn "nhớ đã nói gì trước đó", phải ưu tiên phụ thuộc vào thành phần lưu trữ lâu dài.

Vì vậy chúng ta sử dụng một giải pháp "ký ức phân lớp":

- Ký ức ngắn hạn: phần đuôi tin nhắn được giữ lại gần nhất
- Ký ức trung hạn: `ContextSummary` được tạo từ nén
- Ký ức dài hạn: thành phần có cấu trúc trong project store
- Ký ức khôi phục: handoff / restore pack / novel_context

## 2. Kiến trúc Tổng thể

### 2.1 Phân lớp Chính

Quản lý ngữ cảnh hiện tại được chia thành bốn lớp:

1. `agentcore/context`
   Chịu trách nhiệm về ngân sách ngữ cảnh chung, đường ống chiến lược, framework nén/khôi phục.

2. `internal/tools/novel_context`
   Chịu trách nhiệm lắp ráp dữ liệu có cấu trúc trong dự án tiểu thuyết thành ngữ cảnh có thể dùng cho vòng hiện tại.

3. `internal/orchestrator/store_summary_*`
   Chịu trách nhiệm nén nhanh dựa trên store chuyên dụng cho Writer.

4. `internal/orchestrator/writer_restore.go`
   Chịu trách nhiệm thêm một gói khôi phục đã nén sau `FullSummary`, đảm bảo Writer có thể tiếp tục viết.

### 2.2 Luồng Dữ liệu

Tại thời điểm chạy chủ yếu có hai đường dẫn ngữ cảnh:

1. Đường dẫn làm việc bình thường
   - Agent gọi `novel_context`
   - `novel_context` đọc tóm tắt chương, kế hoạch, nhân vật, dòng thời gian v.v. từ store
   - Các dữ liệu này đi vào prompt của vòng hiện tại

2. Đường dẫn ngữ cảnh quá dài
   - `ContextManager` phát hiện áp lực token
   - Nén theo thứ tự chiến lược
   - Ưu tiên thử nén nhẹ và nén dựa trên store
   - Chỉ khi vẫn chưa đủ mới đi qua LLM `FullSummary`
   - Sau `FullSummary` thì tiêm restore pack

## 3. Tệp Quan trọng

### 3.1 Engine Ngữ cảnh Chung

- `../agentcore/context/strategy.go`
- `../agentcore/context/engine.go`
- `../agentcore/context/strategy_tool.go`
- `../agentcore/context/strategy_trim.go`
- `../agentcore/context/strategy_summary.go`
- `../agentcore/context/message.go`
- `../agentcore/context/summary_run.go`

Vai trò:

- Định nghĩa `Strategy` / `ForceCompactionStrategy`
- Chịu trách nhiệm thực thi chuỗi chiến lược dựa trên ngân sách
- Chịu trách nhiệm biểu diễn và chuyển đổi LLM của `ContextSummary`
- Chịu trách nhiệm nén tóm tắt LLM của `FullSummary`

### 3.2 Kết nối Phía Dự án

- `internal/orchestrator/agents.go`

Vai trò:

- Lắp ráp `ContextManager` cho Writer / Coordinator
- Tiêm thêm `StoreSummaryCompact` cho Writer
- Cấu hình prompt `FullSummary` tùy chỉnh tiểu thuyết cho Writer
- Cấu hình `writerRestorePack` cho Writer

### 3.3 Nén và Khôi phục Phía Dự án

- `internal/orchestrator/store_summary_strategy.go`
- `internal/orchestrator/store_summary_builder.go`
- `internal/orchestrator/writer_restore.go`

Vai trò:

- Trước khi tóm tắt LLM, ưu tiên sử dụng dữ liệu store để nén nhanh
- Xây dựng thống nhất ngữ cảnh có cấu trúc cần cho nén và khôi phục của Writer
- Thêm một restore message thuần bộ nhớ sau `FullSummary`

### 3.4 Lắp ráp Ngữ cảnh Có cấu trúc

- `internal/tools/novel_context.go`
- `internal/tools/novel_context_builders.go`
- `internal/domain/runtime.go`

Vai trò:

- Định nghĩa `ContextProfile` / `MemoryPolicy`
- Quyết định tải bao nhiêu tóm tắt chương, bao nhiêu dòng thời gian, có bật tóm tắt phân lớp hay không
- Lắp ráp các chương, nhân vật, điểm móc nối, dòng thời gian, kinh nghiệm biên duyệt v.v. từ store

### 3.5 Bàn giao và Khôi phục

- `internal/orchestrator/handoff_policy.go`
- `internal/orchestrator/recovery_engine.go`

Vai trò:

- Ưu tiên phụ thuộc handoff trong giai đoạn tiểu thuyết dài/tái công/duyệt
- Khi khôi phục, lắp gói bàn giao có cấu trúc vào prompt

### 3.6 Khả năng Quan sát

- `internal/orchestrator/run.go`
- `internal/orchestrator/runtime.go`
- `internal/entry/tui/panels.go`

Vai trò:

- Ghi log sự kiện viết lại ngữ cảnh
- Xuất tên chiến lược, thay đổi token, lượng tin nhắn giữ lại
- Cho phép TUI thấy ngữ cảnh hiện tại là `projected` hay `compacted`

## 4. ContextManager được lắp ráp thế nào

Cả Writer và Coordinator đều đi qua `newContextManager`, nhưng cấu hình khác nhau.

Các tham số quan trọng hiện tại của `contextManagerConfig`:

- `ContextWindow`
  Tổng cửa sổ ngữ cảnh của mô hình.

- `ReserveTokens`
  Token dự trữ cho đầu ra mô hình.

- `KeepRecentTokens`
  Ngân sách phần đuôi tin nhắn gần nhất được cố gắng giữ lại khi nén.

- `ToolMicrocompact`
  Cấu hình nén vi mô kết quả công cụ.

- `ExtraStrategies`
  Chiến lược nén thêm phía dự án. Hiện tại Writer dùng để gắn `StoreSummaryCompact`.

- `Summary`
  Cấu hình `FullSummary`, bao gồm prompt tùy chỉnh và post-summary hook.

Giá trị cấu hình thực tế hiện tại:

| Tham số | Writer | Coordinator |
|------|--------|-------------|
| ReserveTokens | 16,384 | 32,000 |
| KeepRecentTokens | 20,000 | 30,000 |
| CommitOnProject | false | true |
| IdleThreshold | 5min | Không |
| ExtraStrategies | StoreSummaryCompact | Không |
| Summary Prompt tùy chỉnh | Bản kể chuyện tiểu thuyết | Mặc định (bản trợ lý mã) |

Ngưỡng kích hoạt nén = `ContextWindow - ReserveTokens`. Ví dụ khi cửa sổ 128K, Writer kích hoạt ở ~112K, Coordinator ở ~96K.

Thứ tự đường ống chiến lược hiện tại của Writer là:

1. `ToolResultMicrocompact`
2. `LightTrim`
3. `StoreSummaryCompact`
4. `FullSummary`

Thứ tự này có ý nghĩa rõ ràng:

- Dùng phương pháp rẻ nhất để dọn rác công cụ trước
- Cắt bớt khối văn bản quá dài tiếp theo
- Nếu dữ liệu store đủ, làm nén có cấu trúc không cần LLM ngay
- Cuối cùng mới lùi về tóm tắt LLM

## 5. Vai trò của từng Chiến lược

### 5.1 ToolResultMicrocompact

Vị trí triển khai:

- `../agentcore/context/strategy_tool.go`

Vai trò:

- Dọn dẹp `tool_result` lịch sử
- Thay thế kết quả công cụ cũ bằng văn bản giữ chỗ ngắn

Giá trị:

- Nội dung trả về công cụ thường có thể tích lớn, mật độ thông tin thấp
- Nhiều kết quả công cụ cũ chỉ là "tiếng ồn quy trình", không phải ký ức tiểu thuyết

Đặc điểm cấu hình hiện tại của Writer:

- Đã thiết lập `IdleThreshold = 5m`

Điều này có nghĩa:

- Nếu tin nhắn assistant gần nhất đã nhàn rỗi vượt ngưỡng
- Sẽ giảm số lượng kết quả công cụ cũ được giữ lại một cách tích cực hơn

Trường hợp áp dụng:

- Nhiều vòng `novel_context`
- Sau nhiều vòng công cụ read / check / draft

### 5.2 LightTrim

Vị trí triển khai:

- `../agentcore/context/strategy_trim.go`

Vai trò:

- Cắt bỏ khối văn bản rất dài
- Giữ phần đầu và phần đuôi, phần giữa thay bằng giữ chỗ

Giá trị:

- Giữ nguyên cấu trúc tin nhắn
- Chi phí thấp
- Rất phù hợp xử lý văn bản chương gốc quá dài hoặc đầu ra lớn

Trường hợp áp dụng:

- Một tin nhắn đơn quá dài, nhưng chưa cần tóm tắt toàn bộ lịch sử

### 5.3 StoreSummaryCompact

Vị trí triển khai:

- `internal/orchestrator/store_summary_strategy.go`
- `internal/orchestrator/store_summary_builder.go`

Vai trò:

- Khi ngữ cảnh của Writer quá dài
- Ưu tiên sử dụng ký ức có cấu trúc trong store lưu trữ lâu dài để thay thế tin nhắn cũ
- Không gọi LLM

Nó không phải là tóm tắt hội thoại, mà là "thay thế ký ức có cấu trúc".

Dữ liệu cốt lõi hiện được giữ lại bao gồm:

- Tiến độ hiện tại
- Tóm tắt chương gần nhất
- Kế hoạch chương hiện tại
- Đại cương chương hiện tại
- Tóm tắt cung hiện tại
- Tóm tắt quyển hiện tại
- Ảnh chụp nhân vật
- Điểm móc nối đang hoạt động
- Vấn đề biên duyệt cần sửa
- Dòng thời gian gần nhất
- Quy tắc phong cách

Điều kiện kích hoạt trước:

- Chương hiện tại lớn hơn 1
- Store đã có đủ tóm tắt lịch sử
- Và chương hiện tại ít nhất có dữ liệu trạng thái làm việc
  - `chapter_plan` hoặc `current_outline`

Giá trị:

- Giảm số lần nén LLM
- Tránh thông tin quan trọng tiểu thuyết bị trôi đi khi tóm tắt
- Để ký ức dài hạn ưu tiên phụ thuộc vào sự thật đã lưu, chứ không phải lịch sử trò chuyện

Tại sao chỉ dùng cho Writer:

- Đây là chiến lược nghiệp vụ tiểu thuyết, không phải chiến lược framework chung
- Chế độ ngữ cảnh của Coordinator / Editor khác nhau
- Kiểm chứng trên Writer nơi cần ký ức sáng tác liên tục nhất là hợp lý nhất trước

### 5.4 FullSummary

Vị trí triển khai:

- `../agentcore/context/strategy_summary.go`
- `../agentcore/context/summary_run.go`

Vai trò:

- Khi các lớp trên vẫn chưa đủ, sử dụng mô hình để tạo `ContextSummary`
- Giữ lại phần đuôi tin nhắn gần nhất
- Biến ngữ cảnh sớm hơn thành checkpoint có cấu trúc

Điểm khác biệt của Writer so với trợ lý mã mặc định:

- Writer sử dụng summary prompt tùy chỉnh
- Nội dung tóm tắt yêu cầu rõ ràng giữ lại:
  - Tiến độ hiện tại
  - Trạng thái tức thời nhân vật
  - Điểm móc nối và manh mối đang hoạt động
  - Phản hồi biên duyệt và vấn đề cần sửa
  - Phong cách và nhịp độ
  - Quyết định quan trọng
  - Bước tiếp theo
  - Ngữ cảnh quan trọng

Giá trị:

- Là chiến lược dự phòng cuối cùng
- Ngay cả khi dữ liệu store không đủ, vẫn có thể duy trì tính liên tục qua LLM

### 5.5 Bộ ngắt Mạch (Circuit Breaker)

Vị trí triển khai:

- `../agentcore/context/engine.go`

Vai trò:

- Khi nén liên tiếp thất bại đạt ngưỡng (mặc định 3 lần), bỏ qua nén vòng hiện tại
- Khi bỏ qua vẫn phát `RewriteEvent` (`Reason = "circuit_breaker"`)
- TUI sẽ hiển thị scope là "Ngắt mạch bỏ qua"
- Sử dụng chế độ bán mở: bỏ qua một vòng rồi lần sau thử lại, thành công thì thiết lập lại, thất bại lại bỏ qua

Tại sao cần:

- Tóm tắt LLM có thể thất bại liên tiếp do mạng, mô hình từ chối v.v.
- Không có ngắt mạch, mỗi vòng Project đều sẽ thử và thất bại, lãng phí gọi API
- Trong phiên viết tiểu thuyết dài sự lãng phí này sẽ tích lũy

Khắc phục sự cố:

- Nếu TUI liên tục hiển thị "Ngắt mạch bỏ qua", nghĩa là đường dẫn tóm tắt LLM có vấn đề
- Kiểm tra sự kiện viết lại ngữ cảnh có `reason=circuit_breaker` trong slog
- Ngắt mạch không ảnh hưởng `StoreSummaryCompact` (nó không gọi LLM)

### 5.6 Ước tính Token (Nhận thức CJK)

Vị trí triển khai:

- `../agentcore/context/usage.go`

Vai trò:

- Tất cả kiểm soát ngân sách, thời điểm kích hoạt nén đều phụ thuộc ước tính token
- `estimateTextTokens` tự động phát hiện văn bản có chủ yếu là ký tự CJK hay không
- Văn bản chủ yếu CJK: `runes × 1.5`
- Văn bản chủ yếu ASCII: `bytes / 4`

Tại sao không thể dùng `bytes/4` chuẩn:

- UTF-8 tiếng Trung một chữ = 3 bytes
- `bytes/4` sẽ ước tính một chữ Trung Quốc thành 0.75 token, thực tế khoảng 1.5 token
- Ướp thấp gấp 2 lần sẽ khiến kích hoạt nén bị trễ nghiêm trọng

Phạm vi ảnh hưởng:

- `EstimateTokens` (tin nhắn đơn)
- `EstimateTotal` (danh sách tin nhắn)
- `EstimateContextTokens` (ước tính hỗn hợp: Usage báo cáo LLM + ước tính tin nhắn đuôi)
- Cắt ngân sách trong `store_summary_builder.go`

Lưu ý: args của ToolCall là JSON (chủ yếu ASCII), vẫn sử dụng `bytes/4`, không bị điều chỉnh CJK ảnh hưởng.

## 6. Tại sao Writer có hai bộ "ký ức sau nén"

Hiện tại Writer có hai đường dẫn trông tương đồng nhưng trách nhiệm khác nhau:

### 6.1 StoreSummaryCompact

Trách nhiệm:

- Thay thế trực tiếp tin nhắn cũ trong quá trình nén

Đặc điểm:

- Xảy ra trước `FullSummary`
- Không LLM
- Dùng store thay thế lịch sử sớm hơn

### 6.2 writerRestorePack

Vị trí triển khai:

- `internal/orchestrator/writer_restore.go`

Trách nhiệm:

- Thêm một restore message sau `FullSummary`

Đặc điểm:

- Xảy ra sau khi nén LLM
- Được tiêm qua `PostSummaryHook`
- Dùng để bổ sung thông tin có cấu trúc mà Writer phải thấy khi khôi phục tiếp tục sáng tác

Tại sao cả hai đều cần:

- `StoreSummaryCompact` không phải lúc nào cũng trúng
  - Ví dụ chương đầu tiên hoặc dữ liệu store không đủ
- `FullSummary` dù làm tốt đến đâu cũng có thể bỏ sót thông tin chính xác trong store
- Vì vậy restore pack làm lớp bảo hiểm cuối cùng

Hiện tại cả hai đã dùng chung `store_summary_builder.go`, tránh sai lệch tiêu chuẩn.

## 7. Vai trò của novel_context

Vị trí triển khai:

- `internal/tools/novel_context.go`
- `internal/tools/novel_context_builders.go`

`novel_context` không phải là chiến lược nén, nó là "bộ lắp ráp ngữ cảnh có cấu trúc" tại thời điểm chạy.

Nó chia dữ liệu trong store thành vài loại:

- `working_memory`
  - Kế hoạch chương hiện tại
  - Đại cương chương hiện tại
  - Tóm tắt chương gần nhất
  - Dòng thời gian
  - checkpoint
  - previous tail

- `episodic_memory`
  - Trạng thái nhân vật
  - Trạng thái quan hệ
  - Thay đổi trạng thái gần nhất
  - Điểm móc nối

- `reference_pack`
  - Thiết lập và dữ liệu tham khảo ổn định hơn

- `selected_memory`
  - Ít ký ức quan trọng được chọn theo nhiệm vụ hiện tại

Giá trị:

- Nó quyết định ngữ cảnh tiểu thuyết có cấu trúc thực sự "đưa cho mô hình" mỗi vòng
- `StoreSummaryCompact` không gọi nó, nhưng dùng chung loại nguồn dữ liệu và tư duy lắp ráp với nó

## 8. ContextProfile và MemoryPolicy

Vị trí triển khai:

- `internal/domain/runtime.go`

### 8.1 ContextProfile

Vai trò:

- Quyết định kích thước cửa sổ tải theo tổng số chương

Quy tắc hiện tại:

- `<= 15` chương
  - `10` tóm tắt chương gần nhất
  - `10` dòng thời gian chương gần nhất

- `<= 50` chương
  - `5` tóm tắt chương gần nhất
  - `8` dòng thời gian chương gần nhất

- `> 50` chương
  - `3` tóm tắt chương gần nhất
  - `5` dòng thời gian chương gần nhất
  - Bật tóm tắt phân lớp

Giá trị:

- Kiểm soát quy mô ngữ cảnh
- Tránh việc đẩy toàn bộ lịch sử vào prompt khi tiểu thuyết dài

### 8.2 MemoryPolicy

Vai trò:

- Viết ra tường minh chiến lược sử dụng ngữ cảnh hiện tại
- Cung cấp cho đầu ra `novel_context`
- Dùng cho handoff / reminder / logic chẩn đoán

Trường quan trọng:

- `SummaryWindow`
- `TimelineWindow`
- `LayeredSummaries`
- `SummaryStrategy`
- `HandoffPreferred`
- `ReadOnlyThreshold`

Giá trị:

- Biến "hệ thống hiện tại nên sử dụng ký ức như thế nào" từ logic ẩn thành chiến lược thời điểm chạy tường minh

## 9. Vai trò của handoff

Vị trí triển khai:

- `internal/orchestrator/handoff_policy.go`

Khi tác phẩm bước vào giai đoạn dài hơn, phức tạp hơn, phụ thuộc nhiều hơn vào thành phần có cấu trúc, hệ thống sẽ thiên về handoff.

Gói handoff sẽ ghi lại:

- Giai đoạn và flow hiện tại
- Vị trí chương tiếp theo
- Cam kết gần nhất
- Duyệt gần nhất
- Tóm tắt gần nhất
- memory policy hiện tại
- Hướng dẫn khôi phục

Giá trị:

- Khi khôi phục sau gián đoạn không phụ thuộc vào lịch sử trò chuyện
- Ưu tiên phụ thuộc thành phần có cấu trúc trong kịch bản tái công, duyệt, tiểu thuyết dài

## 10. Khả năng Quan sát và Khắc phục Sự cố

### 10.1 Sự kiện Viết lại Ngữ cảnh

Vị trí triển khai:

- `internal/orchestrator/run.go`

Mỗi lần viết lại ngữ cảnh sẽ xuất qua `contextRewriteCallback`:

- `reason`
- `strategy`
- `committed`
- `tokens_before`
- `tokens_after`
- `messages_before`
- `messages_after`
- `compacted_count`
- `kept_count`
- `split_turn`
- `incremental`
- `summary_runes`
- `duration_ms`

Điều này sẽ đồng thời đi vào:

- `slog`
- Hàng đợi runtime boundary
- Sự kiện TUI `COMPACT`

### 10.2 Có thể thấy gì trong TUI

TUI sẽ hiển thị:

- Token ngữ cảnh hiện tại (với màu gradient theo sức khỏe)
- context window
- Scope ngữ cảnh hiện tại (bao gồm "Ngắt mạch bỏ qua")
- Tên chiến lược cuối cùng hiện tại
- Số lượng summary

Ý nghĩa màu sắc phần trăm ngữ cảnh (triển khai trong `internal/entry/tui/layout.go`):

| Màu sắc | Điều kiện | Ý nghĩa |
|------|------|------|
| Xanh lá | < 70% | Dư dả, xa ngưỡng nén |
| Vàng | 70-85% | Gần ngưỡng nén |
| Đỏ | > 85% | Sắp hoặc đang nén |

Nhãn tiếng Việt của Scope:

| Scope | Hiển thị | Ý nghĩa |
|-------|------|------|
| baseline | Cơ sở | Trạng thái bình thường |
| projected | Phép chiếu | Xem trước nén tạm thời |
| compacted | Đã cam kết | Nén đã có hiệu lực |
| recovered | Khôi phục | Khôi phục sau tràn |
| skipped | Ngắt mạch bỏ qua | Nén bị bộ ngắt mạch bỏ qua |

Giá trị:

- Có thể nhanh chóng đánh giá sức khỏe ngữ cảnh hiện tại
| Khi vàng/đỏ có thể dự đoán sắp xảy ra nén
- Thấy "Ngắt mạch bỏ qua" nghĩa là đường dẫn tóm tắt LLM có vấn đề

### 10.3 Khi có vấn đề nên xem đâu trước

#### Kịch bản 1: Writer mất kế hoạch chương sau khi nén

Xem trước:

- `novel_context` có tiêm `chapter_plan` ổn định không
- `store_summary_builder.go` có lấy được `chapterPlan` không
- `writerRestorePack` có được làm mới không

Tệp trọng điểm:

- `internal/tools/novel_context_builders.go`
- `internal/orchestrator/store_summary_builder.go`
- `internal/orchestrator/session.go`

#### Kịch bản 2: Mất trạng thái nhân vật/điểm móc nối sau khi nén

Xem trước:

- `LoadLatestSnapshots`
- `LoadActiveForeshadow`
- `store_summary_builder.go`
- Writer summary prompt có bị ghi đè không

#### Kịch bản 3: Nén thường xuyên nhưng store_summary luôn không trúng

Xem trước:

- Chương hiện tại có phải `<= 1` không
- Đã có recent summaries / arc / volume summary chưa
- Có tồn tại `chapter_plan` hoặc `current_outline` không
- `writer.Context.Strategy` ghi lại cuối cùng có phải `full_summary` không

#### Kịch bản 4: Ngữ cảnh không đủ sau khi khôi phục

Xem trước:

- handoff có được tạo không
- restore pack có được làm mới không
- recovery prompt có tiêm handoff không

#### Kịch bản 5: Kết quả công cụ quá nhiều gây phình ngữ cảnh

Xem trước:

- `ToolResultMicrocompact` có trúng không
- `IdleThreshold` có có hiệu lực không

## 11. Đánh đổi trong Triển khai Hiện tại

### Hướng đã kiên quyết giữ

1. Không nhét logic nghiệp vụ tiểu thuyết vào `agentcore`
2. Ưu tiên phụ thuộc vào store có cấu trúc, chứ không phải lịch sử trò chuyện
3. Writer sử dụng prompt tóm tắt tiểu thuyết chuyên dụng
4. Nén và khôi phục cố gắng dùng chung builder, tránh sai lệch tiêu chuẩn

### Giới hạn hiện tại vẫn cố ý giữ

1. `StoreSummaryCompact` chỉ dùng cho Writer
2. Chương đầu tiên sẽ không trúng store-based compact
3. Khi dữ liệu store không đủ vẫn lùi về `FullSummary`
4. `writerRestorePack` là bù đắp bổ sung, không thay thế `FullSummary`

Các giới hạn này không phải là khiếm khuyết, mà là ranh giới để kiểm soát độ phức tạp ở giai đoạn hiện tại.

## 12. Tóm tắt Một câu

Quản lý ngữ cảnh của dự án này không đơn giản là "nén cuộc hội thoại dài cho ngắn", mà là:

`Ưu tiên dùng ký ức tiểu thuyết có cấu trúc để duy trì tính liên tục, chỉ khi cần thiết mới để LLM tóm tắt hội thoại; và ở ba khâu nén, khôi phục, bàn giao đều cố gắng phụ thuộc vào cùng một bộ thành phần lưu trữ lâu dài.`

Nếu sau này bạn muốn sửa hệ thống này, ưu tiên giữ ba điều sau:

1. Đừng để ký ức quan trọng của Writer lại chỉ phụ thuộc vào lịch sử trò chuyện.
2. Đừng để `store_summary` và `writer_restore` sai lệch tiêu chuẩn.
3. Khi có vấn đề liên tục, kiểm tra thành phần có cấu trúc đã vào ngữ cảnh chưa trước, rồi mới quyết định có sửa prompt không.
