# ainovel-cli

Động cơ sáng tác tiểu thuyết dài kỳ bằng AI hoàn toàn tự động. Coordinator điều khiển ba tác nhân con Architect / Writer / Editor trong cùng một Prompt để hoàn thành sáng tác cả cuốn sách, Host chỉ đảm nhiệm khởi động, khôi phục và quan sát. Từ một câu yêu cầu đến tiểu thuyết hoàn chỉnh, toàn trình không cần can thiệp thủ công.

<p align="center">
  <img src="scripts/sample.gif" alt="ainovel-cli demo" width="800">
  <img src="scripts/novel.png" alt="ainovel-cli bg" width="800">
</p>

## Tính năng

- **Hợp tác đa tác nhân** — Coordinator điều phối ba tác nhân con Architect / Writer / Editor trong một chu trình dài, tự chủ ra quyết định về quy trình sáng tác
- **Vòng lặp dài do LLM lái** — Viết trọn cuốn sách trong một Prompt, Host không can thiệp vào điều phối. Càng đơn giản càng ổn định, từ chối điều phối phức tạp
- **Khôi phục breakpoint cấp Step** — Ghi checkpoint sau mỗi công cụ thực thi thành công, khi sập có thể khôi phục chính xác đến mức plan/draft/check/commit
- **Quy hoạch cuộn hai tầng Cung–Cuốn** — Tiểu thuyết dài không còn quy hoạch toàn bộ chương một lần. Ban đầu chỉ quy hoạch khung sườn 2 cuốn + chương chi tiết cung 1, các cung/cuốn sau được Architect triển khai khi viết tiến đến, mỗi lần triển khai đều tham khảo tóm tắt trước và trạng thái nhân vật, quy hoạch xa không trống rỗng
- **Gợi ý thông minh chương liên quan** — Khi viết mỗi chương, tự động gợi ý các chương lịch sử liên quan từ bốn phương diện: mồi nhử, xuất hiện nhân vật, biến đổi trạng thái, quan hệ, kết hợp xem trước chương tiếp theo, đảm bảo tính liên tục cho tiểu thuyết dài 500+ chương
- **Chiến lược ngữ cảnh tự thích ứng** — Tự động chuyển đổi toàn bộ / sliding window / tóm tắt phân tầng theo tổng số chương, hỗ trợ tiểu thuyết dài 500+ chương
- **Đánh giá chất lượng bảy chiều** — Editor đánh giá từ bảy phương diện: nhất quán cài đặt, hành vi nhân vật, nhịp độ, mạch kể, mồi nhử, điểm neo, phẩm chất thẩm mỹ; chiều thẩm mỹ chia nhỏ năm hạng mục: chất miêu tả / thủ pháp kể / phân biệt thoại / chất từ / sức cảm động, mỗi hạng phải trích dẫn nguyên văn làm bằng chứng
- **Can thiệp thời gian thực của người dùng** — Trong quá trình viết, bất kỳ lúc nào cũng có thể đưa ý kiến sửa đổi qua ô nhập (không cần tạm dừng), hệ thống tự động đánh giá phạm vi ảnh hưởng và viết lại các chương bị ảnh hưởng
- **Đầu vào TUI thống nhất** — Giao diện tương tác quan sát tiến độ thời gian thực, cũng hỗ trợ khởi động trực tiếp bằng một câu yêu cầu
- **Hỗ trợ đa LLM** — Chuyển đổi tự do giữa OpenRouter / Anthropic / Gemini / OpenAI v.v.

## Kiến trúc

Thiết kế cốt lõi: **LLM lái, Host phục vụ**. Coordinator tự chủ ra quyết định quy trình sáng tác cả cuốn sách trong một Run, Host chỉ đảm nhiệm khởi động, khôi phục và quan sát sự kiện.

```
┌─────────────────────────────────────────────────┐
│                Host（Lớp vỏ mỏng）               │
│          Khởi động / Khôi phục / Quan sát / Tiêm can thiệp │
└──────────────────────┬──────────────────────────┘
                       │ Một Prompt
┌──────────────────────▼──────────────────────────┐
│              Coordinator（Vòng lặp dài LLM）       │
│    Đọc novel_context → Gọi tác nhân con → Đọc kết quả → Tiếp tục │
└────┬──────────┬──────────┬──────────────────────┘
     │          │          │
 ┌───▼────┐ ┌───▼───┐ ┌────▼────┐
 │Architect│ │Writer │ │ Editor  │
 └───┬────┘ └───┬───┘ └────┬────┘
     └──────────┼──────────┘
                │ Lời gọi công cụ（IO + checkpoint）
┌───────────────▼─────────────────────────────────┐
│                   Store                         │
│  Progress / Checkpoint / Outline / Drafts / ... │
└─────────────────────────────────────────────────┘
```

- **Host** — Khởi động Coordinator, khôi phục sau sập, chiếu sự kiện cho TUI. Không ra quyết định điều phối nào
- **Coordinator** — Người ra quyết định duy nhất, điều khiển quy trình hoàn chỉnh quy hoạch→viết→đánh giá→tóm tắt trong một Run
- **SubAgents** — Architect / Writer / Editor mỗi cái có context riêng, hợp tác qua artifact trong Store
- **Tools** — IO nguyên tử + ghi checkpoint, chỉ trả về JSON fact, không kèm lệnh

### Trách nhiệm tác nhân

| Tác nhân | Trách nhiệm | Công cụ |
|----------|-------------|---------|
| **Coordinator** | Điều phối toàn cục, xử lý phán quyết đánh giá và can thiệp người dùng | `subagent` `novel_context` |
| **Architect** | Sinh tiền đề, đại cương, hồ sơ nhân vật, quy tắc thế giới | `novel_context` `save_foundation` |
| **Writer** | Tự chủ hoàn thành lập ý→viết→tự kiểm→nộp một chương | `novel_context` `read_chapter` `plan_chapter` `draft_chapter` `check_consistency` `commit_chapter` |
| **Editor** | Đọc nguyên văn, xem xét từ hai phương diện cấu trúc và thẩm mỹ | `novel_context` `read_chapter` `save_review` `save_arc_summary` `save_volume_summary` |

### Quy trình viết

```
Yêu cầu người dùng → Architect quy hoạch khung + chương cung đầu → Writer viết từng chương → Editor đánh giá cấp cung
                                                  ↑                   │
                                                  ├── Viết lại/trau chuốt ◄──────┘
                                                  │
                                           Architect triển khai cung/cuốn tiếp theo
                                          （Tham khảo tóm tắt trước + snapshot nhân vật）
```

Writer hoàn thành mỗi chương theo thứ tự cố định（nội dung viết hoàn toàn tự chủ, thứ tự gọi công cụ nghiêm ngặt）：

1. `novel_context` — Tải ngữ cảnh（tóm tắt trước, mồi nhử, trạng thái nhân vật, quy tắc phong cách, gợi ý chương liên quan）
2. `read_chapter` — Đọc lại văn trước lấy lại giọng điệu và nhịp độ
3. `plan_chapter` — Lập ý mục tiêu, xung đột, đường cảm xúc của chương này
4. `draft_chapter` — Viết toàn bộ nội dung chương
5. `check_consistency` — Kiểm tra nhất quán đối chiếu dữ liệu trạng thái（phải sau draft）
6. `commit_chapter` — Nộp bản cuối, trả về trường fact（`arc_end_reached` / `next_chapter` v.v.), bước tiếp theo do Reminder lái

### Quy tắc chuyển trạng thái

Hệ thống nội bộ tách trạng thái chạy thành hai tầng：

- **Phase** — Giai đoạn lớn, biểu thị tác phẩm hiện ở giai đoạn cài đặt, viết hay đã hoàn thành
- **Flow** — Quy trình đang hoạt động, biểu thị hệ thống lúc này đang viết bình thường, đánh giá, viết lại, trau chuốt hay xử lý can thiệp người dùng

#### Phase

`Phase` áp dụng quy tắc "chỉ tiến không lùi"：

```text
init -> premise -> outline -> writing -> complete
  \-------> outline ------^
  \--------------> writing
```

Ý nghĩa：

- `init` — Nhiệm vụ đã tạo, chưa hình thành cài đặt ổn định
- `premise` — Đã lưu tiền đề truyện
- `outline` — Đã lưu đại cương, có thể vào giai đoạn viết chính thức
- `writing` — Đã vào giai đoạn sáng tác chương
- `complete` — Toàn bộ quy trình cuốn sách kết thúc

Diễn giải quy tắc：

- Cho phép cập nhật đồng thái, ví dụ `writing -> writing`
- Cho phép tiến, ví dụ `outline -> writing`
- Không cho phép lùi, ví dụ `writing -> premise`, `complete -> writing`

#### Flow

`Flow` chỉ mô tả quy trình hoạt động trong giai đoạn viết, cho phép chuyển đổi giữa các workflow：

```text
writing   -> reviewing / rewriting / polishing / steering / writing
reviewing -> writing / rewriting / polishing / steering / reviewing
rewriting -> writing / steering / rewriting
polishing -> writing / steering / polishing
steering  -> writing / reviewing / rewriting / polishing / steering
```

Ý nghĩa：

- `writing` — Tiếp tục viết chương tiếp theo
- `reviewing` — Editor đang đánh giá
- `rewriting` — Xử lý chương cần viết lại
- `polishing` — Xử lý chương chỉ cần trau chuốt
- `steering` — Đang đánh giá và xử lý can thiệp người dùng

Diễn giải quy tắc：

- Cho phép `writing -> reviewing`, ví dụ sau khi nộp chương kích hoạt đánh giá
- Cho phép `reviewing -> rewriting/polishing/writing`, do kết quả đánh giá quyết định
- Cho phép `steering -> writing/reviewing/rewriting/polishing`, do phạm vi ảnh hưởng can thiệp quyết định
- Không cho phép nhảy bất thường rõ ràng, ví dụ `rewriting -> reviewing`

Các quy tắc này hiện được thống nhất ràng buộc bởi kiểm chứng nhẹ trong code, tránh trạng thái lùi hoặc nhảy đến nhánh quy trình không hợp lý.

### Quy hoạch cuộn dài kỳ

Phương án truyền thống một lần quy hoạch tất cả chương, khi 300+ chương thì đại cương trống rỗng, nhịp độ như chạy tiến độ. Hệ thống này áp dụng **La bàn + quy hoạch cuộn tầm nhìn**, mô phỏng quy trình sáng tác thực tế của tác giả mạng：

```
Quy hoạch ban đầu                Khi cung kết thúc              Khi cuốn kết thúc
┌────────────────────┐    ┌─────────────────────┐    ┌─────────────────────┐
│ Hướng kết（La bàn） │    │ Đánh giá cấp cung Editor ││ Đánh giá cấp cuốn Editor │
│ Khởi động 2 cuốn,     │    │ Tóm tắt cung + snapshot    │    │ Tóm tắt cuốn          │
│   sau theo nhu cầu   │    │   nhân vật                │    │                      │
│ Chương chi tiết cung 1│ →  │ Architect triển khai     │ →  │ Architect tự chủ tạo  │
│ Nhân vật + thế giới quan│    │   cung tiếp theo          │    │   cuốn tiếp + cập nhật │
│                       │    │ Writer tiếp tục viết    │    │   la bàn              │
└────────────────────┘    └─────────────────────┘    └─────────────────────┘
```

- **La bàn（Compass）** — Hướng kết + dây dài hoạt động + ước tính quy mô, mỗi lần ranh giới cuốn do Architect cập nhật, phương hướng truyện có thể tiến hóa theo sáng tác
- **Sinh theo nhu cầu** — Sau khi cuốn hiện tại viết xong, Architect tự chủ tạo cuốn tiếp theo. Quy hoạch ban đầu sinh 2 cuốn làm khởi động, các cuốn sau sinh theo nhu cầu
- **Cung khung** — Chỉ có goal + ước tính số chương, khi đến mới triển khai chương chi tiết
- **Tinh hóa dần** — Mỗi lần triển khai đều tham khảo tóm tắt trước, snapshot nhân vật, quy tắc phong cách, càng viết xa càng chính xác
- **Mẫu nhịp độ thông dụng** — Cung đột phá trưởng thành / Cung đối kháng thi đấu / Cung khám phá phát hiện / Cung ân oán xung đột / Cung chuyển cảnh thường nhật, mỗi loại cung có mật độ tham khảo và ánh xạ đề tài phù hợp

### Quản lý ngữ cảnh dài kỳ

Tiểu thuyết 500+ chương áp dụng tóm tắt ba tầng + pipeline nén bốn tầng + gợi ý thông minh：

```
Cuốn（Volume）→ Tóm tắt cuốn
└── Cung（Arc）→ Tóm tắt cung + Snapshot nhân vật + Quy tắc phong cách
    └── Chương（Chapter）→ Tóm tắt chương（sliding window gần 3 chương）
```

- **Tóm tắt phân tầng** — Gần dùng tóm tắt chương, trung khoảng dùng tóm tắt cung, xa dùng tóm tắt cuốn, nén từng tầng không mất thông tin
- **Gợi ý chương liên quan** — Khi viết mỗi chương, tra ngược chương lịch sử từ bốn phương diện mồi nhử, xuất hiện nhân vật, biến đổi trạng thái, quan hệ, gợi ý Writer đọc lại theo nhu cầu
- **Xem trước chương tiếp** — Tải đại cương chương tiếp, giúp Writer thiết kế neo cuối chương và nối tiếp mồi nhử
- **Phát hiện ranh giới cung** — Tự động nhận diện kết thúc cung/cuốn, kích hoạt đánh giá, sinh tóm tắt và triển khai cung/cuốn tiếp

#### Pipeline nén ngữ cảnh

Khi hội thoại vượt ra ngoài cửa sổ ngữ cảnh của model, nén dần từ thấp đến cao theo chi phí：

```
ToolResultMicrocompact → LightTrim → StoreSummaryCompact → FullSummary
     Dọn kết quả công cụ cũ    Cắt văn bản dài    Nén store không LLM    Tóm tắt LLM dự phòng
```

- **StoreSummaryCompact** — Dành riêng Writer, dùng tóm tắt chương, snapshot nhân vật, sổ mồi nhử đã có trong store thay thế trực tiếp tin nhắn cũ, không tốn LLM
- **FullSummary tùy chỉnh tiểu thuyết** — Writer dùng prompt tóm tắt hướng tính liên tục kể, yêu cầu rõ ràng giữ trạng thái nhân vật, manh mối mồi nhử, mục sửa chờ đánh giá, neo phong cách
- **Gói khôi phục sau nén** — Sau FullSummary tự động tiêm kế hoạch chương hiện tại, đại cương và snapshot nhân vật, tránh Writer "mất trí nhớ" sau nén
- **Bộ chập** — Khi nén liên tục thất bại tự động bỏ qua và cảnh báo rõ ràng, áp dụng chế độ nửa mở, vòng sau tự thử lại
- **Ước tính token CJK** — `runes × 1.5`, sẽ không vì `bytes/4` đánh giá thấp mà dẫn đến kích hoạt nén trễ
- **Gradient sức khỏe TUI** — Chiếm dụng ngữ cảnh xanh(<70%)→vàng(70-85%)→đỏ(>85%) hiển thị thời gian thực

## Bắt đầu nhanh

```bash
# Cài đặt một lệnh（macOS / Linux, không cần Go）
curl -fsSL https://raw.githubusercontent.com/voocel/ainovel-cli/main/scripts/install.sh | sh

# Cài đặt phiên bản chỉ định
curl -fsSL https://raw.githubusercontent.com/voocel/ainovel-cli/main/scripts/install.sh | sh -s -- v1.2.3

# Hoặc cài qua Go
go install github.com/voocel/ainovel-cli/cmd/ainovel-cli@latest

# Xem phiên bản / Cập nhật lên phiên bản mới nhất
ainovel-cli --version
ainovel-cli update

# Chạy lần đầu, tự động vào quy trình hướng dẫn（Chọn Provider → Nhập API Key → Base URL → Tên model）
ainovel-cli
```

> Windows hoặc cài thủ công: truy cập [Releases](https://github.com/voocel/ainovel-cli/releases/latest) tải gói tương ứng nền tảng.

### Docker

Docker image phù hợp chạy task dài headless trên server/NAS, cũng có thể dùng `-it` vào TUI. Thư mục cấu hình và tác phẩm nên mount sang máy chủ：

```bash
mkdir -p config workspace

# TUI
docker run --rm -it \
  -v "$PWD/config:/root/.ainovel" \
  -v "$PWD/workspace:/workspace" \
  ghcr.io/voocel/ainovel-cli:latest

# Headless
docker run --rm \
  -v "$PWD/config:/root/.ainovel" \
  -v "$PWD/workspace:/workspace" \
  ghcr.io/voocel/ainovel-cli:latest \
  --headless --prompt "Viết một tiểu thuyết tiên hiệp phương Đông, nhân vật chính xuất phát từ biên ấp nhỏ"
```

Cũng có thể dùng Compose：

```bash
docker compose run --rm ainovel
docker compose run --rm ainovel --headless --prompt "Viết truyện ngắn trinh thám"
```

Sau khi vào TUI, giai đoạn khởi động hỗ trợ hai kiểu tương tác trước：

- `Bắt đầu nhanh`: Một câu trực tiếp vào sáng tác
- `Quy hoạch cùng sáng tạo`: Nhiều vòng đối thoại với AI để làm rõ yêu cầu, **bên phải đồng bộ thời gian thực bản nháp lệnh sáng tác đã sắp xếp**; AI mỗi vòng chủ động cung cấp 1-3 gợi ý hướng dẫn, nhấn phím số một chìa điền vào ô nhập, nhấn `Ctrl+S` vào sáng tác chính thức

Cả hai chế độ đều hội tụ về cùng một lệnh sáng tác, rồi vào cùng một động cơ sáng tác.

### Quản lý nhiều tiểu thuyết

Mỗi tiểu thuyết gắn với thư mục khởi động, sản phẩm nằm trong `{cwd}/output/novel/`. Chuyển thư mục khởi động = chuyển tiểu thuyết, `cd` về khởi động = tự động khôi phục từ checkpoint gần nhất. Cấu hình `~/.ainovel/config.json` chia sẻ toàn cục, không cần sao chép.

### Tệp cấu hình

Khi chạy lần đầu tự động hướng dẫn sinh tệp cấu hình `~/.ainovel/config.json`, sau đó có thể trực tiếp chỉnh sửa tệp đó để điều chỉnh cài đặt. Xóa tệp cấu hình rồi chạy lại sẽ vào lại quy trình hướng dẫn.

Cũng có thể thủ công tạo tệp cấu hình, tham khảo `~/.ainovel/config.example.jsonc`（tự động sinh khi hướng dẫn）。

```jsonc
{
  "provider": "openrouter",
  "model": "google/gemini-2.5-flash",
  "providers": {
    "openrouter": {
      "api_key": "sk-or-v1-xxx",
      "base_url": "https://openrouter.ai/api/v1",
      "models": ["google/gemini-2.5-flash", "google/gemini-2.5-pro"],
      "extra": {
        "user_agent": "my-client/1.0",
        "headers": { "X-Custom-Client": "my-client" }
      }
    }
  },
  "style": "default"
}
```

#### Thứ tự tìm tệp cấu hình（Cái sau ghi đè cái trước）

1. `~/.ainovel/config.json` — Cấu hình toàn cục
2. `./.ainovel/config.json` — Ghi đè cấp dự án（tùy chọn）
3. `--config path/to/config.json` — Chỉ định bằng command line

> Cấp dự án `.ainovel/` là hình ảnh của toàn cục `~/.ainovel/`: cùng cấu trúc, chỉ thay thư mục gốc từ thư mục nhà sang dự án hiện tại. Cấu hình đặt tại `./.ainovel/config.json`, quy tắc viết đặt tại `./.ainovel/rules/*.md`（xem phần "Khử vị AI và quy tắc tùy chỉnh" dưới đây）. Thư mục này chứa khóa bí mật, đã mặc định thêm vào `.gitignore`.

Diễn giải quy tắc ghi đè：

- Trường vô hướng ghi đè theo cái sau, ví dụ `provider`, `model`, `style`
- `providers` và `roles` gộp theo key, mục cùng tên ghi đè nội bộ theo trường
- Trường chưa điền sẽ kế thừa cấu hình tầng trên, ví dụ cấu hình cấp dự án chỉ điền `base_url` thì sẽ giữ `api_key` trong cấu hình toàn cục
- Hiện không hỗ trợ dùng chuỗi rỗng để xóa trắng giá trị tầng trên đã có; nếu cần xóa, hãy chỉnh trực tiếp tệp cấu hình ưu tiên cao hơn

> ⚠️ Giá trị `provider`（và `roles.*.provider`) là **tên key** trong `providers` — một con trỏ, không phải tên giao thức. Nếu cấp dự án chuyển `provider` sang một tài khoản không tồn tại trong `providers` toàn cục, phải bổ sung chứng chỉ tài khoản đó（`api_key` / `base_url`) đồng thời ở cấp dự án, nếu không khi khởi động sẽ báo "chưa cấu hình chứng chỉ".

`providers.<name>.models` là trường tùy chọn, dùng để khai báo danh sách model cho phép chuyển trong panel TUI `/model` dưới provider đó; nếu chưa cấu hình, hệ thống sẽ fallback về model provider đã xuất hiện trong tệp cấu hình hiện tại.

`providers.<name>.extra` là cấu hình cấp provider, sẽ truyền cho HTTP client tầng dưới, phù hợp cấu hình `user_agent`, `headers`, `anthropic_beta` v.v. các trường nhận dạng proxy; `providers.<name>.extra_body` mới là tham số mở rộng thân yêu cầu, hai cái đừng nhầm lẫn.

## Báo cáo chuẩn đoán

Trong TUI nhập `/diag` có thể chuẩn đoán sản phẩm output của tiểu thuyết hiện tại, tạo ra phát hiện khả thi và đề nghị cải thiện.

Chuẩn đoán bao phủ bốn phương diện：

- **Quy trình** — Vòng lặp viết lại kẹt, lệnh steering chưa tiêu thụ, trạng thái Phase/Flow bất thường, chương nhảy số
- **Chất lượng** — Chiều đánh giá liên tục điểm thấp, tỷ lệ thực hiện hợp đồng, tỷ lệ viết lại, số từ chương bất thường
- **Quy hoạch** — Mồi nhử đình trệ, la bàn lỗi thời, đại cương cạn kiệt, tóm tắt thiếu hụt
- **Ngữ cảnh** — Nhân vật biến mất, khoảng trống timeline, dữ liệu quan hệ đình trệ

Mỗi phát hiện bao gồm: mô tả vấn đề, bằng chứng dữ liệu, đề nghị cải thiện（chỉ đến prompt/flow/config cụ thể）.

`/diag` đồng thời sẽ viết ra một tệp `meta/diag-export.md` **đã ẩn danh**（loại bỏ nội dung tiểu thuyết, chỉ giữ lại khung hành vi như lời gọi công cụ, chuỗi lỗi, số lần lặp lại v.v.). Khi gặp vấn đề vòng lặp chết / gián đoạn, dán nó vào GitHub issue là được, tiện cho người bảo trì định vị mà không cần dữ liệu cục bộ.

## Hồ sơ mô phỏng viết

Đặt bài tham khảo vào thư mục `simulate/` của thư mục khởi động hiện tại, sau đó nhập `/simulate` trong TUI. Hệ thống sẽ đọc đệ quy các tệp `.txt`, `.md`, `.markdown`, phân tích ngữ liệu bằng model architect, và ghi vào：

```text
output/novel/meta/simulation_profile.json
```

Khi chạy `/simulate` lần nữa, sẽ bỏ qua tệp không đổi theo `relative_path + sha256`; nếu không có nội dung mới hay thay đổi, sẽ nhắc "hồ sơ đã lên mới nhất" và không gọi LLM. Nếu đã có hồ sơ mà trong `simulate/` xuất hiện bài mới hoặc chỉnh sửa, hệ thống sẽ tiếp tục tổng hợp trên cơ sở hồ sơ cũ.

Cũng có thể nhập hồ sơ đã sinh trước, tránh phân tích lại cùng một mẻ bài：

```text
/simulate
/importsim ./profile.json
```

`/importsim` chỉ chấp nhận JSON `simulation_profile.v1` do chức năng này sinh ra, và gộp theo vân ngón ngữ liệu, nguồn trùng sẽ bỏ qua. Chỉ nhập hồ sơ từ nguồn đáng tin; nội dung nhập sẽ trở thành tham chiếu ngữ cảnh cho Agent sau. Hồ sơ được tiêm dạng compact vào `novel_context`, Coordinator, Architect, Writer, Editor đều có thể đọc; các Agent chỉ tham khảo cấu trúc, nhịp độ, neo và thủ pháp thu hút độc giả, không sao chép biểu đạt nguyên văn hay cài đặt riêng có.

## Nhập

Trong TUI nhập `/import <đường dẫn tệp>` có thể nhập ngược một tiểu thuyết đã có: trước cắt theo chương, rồi dùng LLM suy ngược tiền đề / nhân vật / thế giới quan / đại cương phân tầng / la bàn, lưu từng chương. Nguyên văn thành cuốn 1 có thể tiếp viết liên tải, sau khi nhập hoàn tất sẽ **tự động nối tiếp viết** — Coordinator đánh giá/tóm tắt ở cuối cuốn 1, thêm cuốn mới, tiếp tục từ chương tiếp.

```
/import ~/TiểuThuyếtCủaTôi.txt              # Nhập từ đầu và suy ngược foundation
/import ~/TiểuThuyếtCủaTôi.txt from=50      # Tiếp nhập từ chương 50（bỏ qua suy ngược）
```

**Quy tắc cắt chương**: Tự động nhận dạng định dạng tiêu đề sau（đầu dòng, có thể kèm tiền tố `#`/`##` Markdown, bọc `【】`/`〖〗`, khoảng cách full-width, tương thích mã hóa GBK/BOM）：

- Số Trung văn: `第一章` `第3回` `第十话` `第二卷` `第五节` `第二幕`, độc lập `卷一`, số hỗ trợ chữ hoa（`第壹章`）, có thể kèm phụ đề（`第三章：决战`）
- Đơn vị đặc biệt Trung văn: `序章` `楔子` `引子` `前言` `尾声` `终章` `后记` `番外` `外传`
- Tiếng Anh: `Chapter 1` `Chapter II`, `Prologue` `Epilogue`, có thể kèm phụ đề（`Chapter 1: The Beginning`）

Nếu nhắc **"Chưa nhận dạng được chương nào"**, hãy xác nhận tệp đúng là văn bản tiểu thuyết phân chương（tiêu đề chương chiếm riêng một dòng, ở đầu dòng）.

> Nhập là phát lại xác định, không qua Coordinator; nguyên văn sẽ lưu từng chữ thành chương đã hoàn thành, nên phù hợp "tiếp viết cùng một cuốn". Nếu chỉ muốn tham khảo cài đặt để sáng tác mới, hãy dùng cách bình thường khởi tiểu thuyết mới, mô tả phong cách cài đặt mong muốn trong yêu cầu.

## Xuất

Trong TUI nhập `/export` có thể gộp xuất các chương đã hoàn thành, mặc định TXT, ghi vào `{novelDir}/{NovelName}.txt`. Xuất là thao tác chỉ đọc, giữa chừng viết cũng có thể lấy "thành phẩm giai đoạn hiện tại" bất cứ lúc nào, không ảnh hưởng đến Coordinator đang chạy.

Định dạng do **hậu tố đường dẫn xuất** quyết định（`.txt` / `.epub`）：

```text
/export                            # Mặc định TXT, {novelDir}/{NovelName}.txt
/export ~/QuangBan.txt              # Hậu tố .txt → TXT
/export ~/QuangBan.epub             # Hậu tố .epub → EPUB（Apple Books / WeChat Reading / Kindle converter đọc được）
/export from=10 to=30 --overwrite  # Khoảng chương + ghi đè
/export from=10 ~/x.epub --overwrite
```

- **TXT** — `《Tên sách》` → Ngăn cách cuốn → Nội dung chương（chế độ phân tầng dài tự động thêm ngăn cách cuốn）. Hai loại dữ liệu nội bộ **không vào xuất**: premise（bản đồ sáng tác, chứa độc giả mục tiêu / vùng cấm viết v.v. thông tin hậu trường, viết cho tác giả và động cơ đọc）, ngăn cách cung（dưới góc nhìn độc giả cung là cấu trúc nội bộ quá chi tiết）. Bộ xuất thống nhất sinh "Chương N Tiêu đề", tiêu đề trùng lặp do writer tự mang（`# 第N章…` hoặc `# Tên chương`）sẽ bị loại bỏ.
- **EPUB** — Vessel chuẩn EPUB 3, chứa trang bìa, mục lục, XHTML chia theo chương, định danh sinh ổn định dựa trên nội dung（xuất lại cùng sách bộ đọc nhận diện là phiên bản cập nhật）. Không kèm ảnh bìa.

Chương chưa hoàn thành trong khoảng sẽ bỏ qua và hiển thị trong kết quả, không tính là lỗi.

#### Dùng model khác theo vai

Qua trường `roles` phân model khác cho các tác nhân khác nhau, vai chưa cấu hình dùng model mặc định：

```jsonc
{
  "provider": "openrouter",
  "model": "google/gemini-2.5-flash",
  "providers": {
    "openrouter": { "api_key": "sk-or-v1-xxx", "base_url": "https://openrouter.ai/api/v1" },
    "anthropic": { "api_key": "sk-ant-xxx" }
  },
  "roles": {
    "writer": { "provider": "anthropic", "model": "claude-sonnet-4" },
    "architect": { "provider": "openrouter", "model": "google/gemini-2.5-pro" }
  }
}
```

Vai có thể cấu hình: `coordinator` / `architect` / `writer` / `editor`

#### Proxy tùy chỉnh

Chọn bất kỳ Provider rồi điền địa chỉ proxy, hoặc dùng Custom Proxy và chỉ định loại giao thức API. `api_key` của proxy tùy chỉnh là tùy chọn; nếu proxy không cần xác thực, có thể bỏ qua：

```jsonc
{
  "provider": "my-proxy",
  "model": "gpt-4o",
  "providers": {
    "my-proxy": {
      "type": "openai",
      "base_url": "https://proxy.example.com/v1",
      "extra": {
        "user_agent": "my-client/1.0",
        "headers": { "X-Custom-Client": "my-client" }
      }
    }
  }
}
```

Provider hỗ trợ: `openrouter` / `anthropic` / `gemini` / `openai` / `deepseek` / `qwen` / `glm` / `grok` / `ollama` / `bedrock` và bất kỳ proxy tùy chỉnh nào.

Nếu proxy dùng giao thức Anthropic và yêu cầu trường nhận dạng client, `type` nên đặt `anthropic`, `anthropic_beta` đặt ở tầng trên cùng `extra`, header Stainless v.v. đặt trong `extra.headers`：

```jsonc
{
  "provider": "claude-proxy",
  "model": "claude-sonnet-4-6",
  "providers": {
    "claude-proxy": {
      "type": "anthropic",
      "api_key": "sk-xxx",
      "base_url": "https://proxy.example.com",
      "extra": {
        "user_agent": "claude-code/2.1.183",
        "anthropic_beta": "claude-code-20250219",
        "headers": {
          "X-Stainless-Lang": "js",
          "X-Stainless-Package-Version": "0.94.0",
          "X-Stainless-Runtime": "node"
        }
      }
    }
  }
}
```

Về `api_key`：

- Các dịch vụ hosted `openrouter` / `anthropic` / `gemini` / `openai` / `deepseek` / `qwen` / `glm` / `grok` thường cần điền `api_key`
- `ollama` và `bedrock` cho phép không điền `api_key`
- Proxy tùy chỉnh đã chỉ định `type` rõ ràng cho phép không điền `api_key`

Ví dụ cấu hình `ollama` cục bộ：

```jsonc
{
  "provider": "ollama",
  "model": "qwen3:latest",
  "providers": {
    "ollama": {
      "base_url": "http://localhost:11434/v1"
    }
  }
}
```

### Phong cách viết

Chuyển qua trường `style` trong tệp cấu hình：

- `default` — Phong cách tổng quát
- `suspense` — Trinh thám suy luận
- `fantasy` — Kỳ hiệp tiên hiệp
- `romance` — Ngôn tình

### Khử vị AI và quy tắc tùy chỉnh

Nội sẵn một baseline khử vị AI（trong `assets/`, mặc định xuất xưởng）: blacklist cơ học `rules/default.md`（câu khuôn / từ mệt mỏi, kiểm tra xác định khi commit）+ tiêu chí ngữ nghĩa `references/anti-ai-tone.md`（tiêm vào writer / editor để né và dẫn chứng）.

Muốn cộng dồn sở thích riêng **không cần đổi source code**: trong thư mục `~/.ainovel/rules/`（toàn cục, đặt bất kỳ `.md`, gộp theo thứ tự từ điển tên tệp）hoặc `./.ainovel/rules/`（cuốn sách này, cũng đặt bất kỳ `.md`, cùng hình thái với toàn cục）, **viết sở thích bằng ngôn ngữ thông thường**（ví dụ "nhân vật chính đừng viết thành thánh mẫu", "nhiều dùng cảm nhận thân thể"）, editor sẽ xem xét theo ngữ nghĩa — không định dạng, không YAML. Muốn "số từ / từ cấm" loại kiểm tra xác định cứng, mới **tùy chọn** thêm một đoạn front matter ở đầu tệp. Ghi đè gần nhất, cộng dồn với baseline nội; trường đầy đủ xem [`rules.md.example`](rules.md.example).

## Cấu trúc output

Tất cả dữ liệu sáng tác（chương, đại cương, nhân vật, tiến độ v.v.）lưu trong thư mục output. Chạy lại sau gián đoạn sẽ tự động tiếp viết từ tiến độ lần trước. Xóa thư mục output sẽ sáng tác lại từ đầu.

```
output/{tên_tiểu_thuyết}/
├── chapters/           # Bản cuối（Markdown）
│   ├── 01.md
│   └── ...
├── summaries/          # Tóm tắt chương（JSON）
├── drafts/             # Bản nháp chương
├── reviews/            # Báo cáo đánh giá
├── meta/
│   ├── premise.md      # Tiền đề truyện
│   ├── outline.json    # Đại cương chương phẳng（chỉ chứa chương đã triển khai）
│   ├── layered_outline.json # Đại cương phân tầng（cuốn hiện tại + cuốn xem trước, chế độ dài）
│   ├── compass.json   # La bàn hướng kết（chế độ dài）
│   ├── characters.json # Hồ sơ nhân vật
│   ├── world_rules.json# Quy tắc thế giới
│   ├── progress.json   # Trạng thái tiến độ
│   ├── timeline.json   # Timeline
│   ├── foreshadow.json # Sổ mồi nhử
│   ├── state_changes.json # Bản ghi biến đổi trạng thái nhân vật
│   ├── style_rules.json# Quy tắc phong cách viết（chiết xuất lúc ranh giới cung）
│   ├── snapshots/      # Snapshot trạng thái nhân vật（dài kỳ）
│   ├── checkpoints.jsonl # Checkpoint cấp Step（thêm sau mỗi công cụ thành công）
│   ├── characters.md   # Hồ sơ nhân vật（bản đọc được）
│   └── world_rules.md  # Quy tắc thế giới（bản đọc được）
```

## Khôi phục breakpoint

Viết một tiểu thuyết dài có thể mất nhiều giờ thậm chí nhiều ngày, sập giữa chừng, mất mạng, Ctrl+C đều là tình huống phổ biến. Hệ thống **tự động khôi phục khi chạy lại trong cùng thư mục**, không cần thao tác thủ công.

### Kịch bản khôi phục

| Thời điểm gián đoạn | Hành vi khôi phục |
|---|---|
| Giai đoạn quy hoạch（đang xây thế giới quan/đại cương） | Kiểm tra cài đặt đã lưu, tự động bổ sung mục thiếu |
| Đang viết một chương（có nháp chưa nộp） | Tiếp viết từ chương đó, đọc nháp đã có tiếp tục |
| Đang đánh giá | Kích hoạt lại đánh giá Editor |
| Hàng đợi viết lại/trau chuốt chưa xóa sạch | Tiếp xử lý chương cần viết lại |
| Triển khai cung/cuốn gián đoạn（đánh giá xong nhưng cung tiếp chưa triển khai） | Tự động phát hiện cung/cuốn khung, kích hoạt Architect triển khai |
| Can thiệp người dùng chưa hoàn thành | Tiêm lại chỉ thị can thiệp lần trước |
| Viết bình thường gián đoạn | Tiếp tục từ chương tiếp |

### Nguyên lý hoạt động

Tất cả sản phẩm sáng tác persisted trong thư mục `output/`. Mỗi công cụ thực thi thành công ghi checkpoint (`meta/checkpoints.jsonl`). Khi khởi động lại：

1. Đọc `progress.json` + checkpoint gần nhất + tín hiệu chờ xử lý
2. Sinh lệnh khôi phục chính xác cấp step（ví dụ "chương 7 draft đã lưu, hãy tiếp check_consistency"）
3. Một `Prompt` khởi động Coordinator, vào vòng lặp dài tiếp tục sáng tác

> Ghi tệp dùng thao tác nguyên tử temp + fsync + rename, ngay cả khi mất điện giữa chừng ghi cũng không làm hỏng dữ liệu đã có.

## Can thiệp thời gian thực（Steer）

Trong quá trình sáng tác có thể bất kỳ lúc nào đưa ý kiến sửa đổi qua ô nhập, **không cần tạm dừng hay khởi động lại**.

### Chế độ TUI

Sau khi sáng tác khởi động, ô nhập phía dưới tự động chuyển sang chế độ can thiệp：

```
❯ Đưa tuyến tình cảm lên trước chương 4, tăng thêm đối đầu nam nữ chính
```

Sau khi nhập nhấn Enter, hệ thống tự động：
1. Ghi lệnh can thiệp vào `run.json`（dùng khôi phục khi sập）
2. Tiêm vào Coordinator đang chạy
3. Coordinator đánh giá phạm vi ảnh hưởng, quyết định sửa cài đặt, viết lại chương đã có, hay điều chỉnh ở chương sau

### Ví dụ can thiệp

| Lệnh can thiệp | Phản hồi có thể của hệ thống |
|---|---|
| "Nhân vật chính đổi thành nữ" | Sửa cài đặt nhân vật, đánh giá chương đã viết có cần viết lại |
| "Đưa tuyến tình cảm lên trước chương 4" | Điều chỉnh đại cương, có thể viết lại chương 4 và sau |
| "Thêm một nhân vật phản diện" | Cập nhật hồ sơ nhân vật và quy tắc thế giới, đưa vào chương sau |
| "Nhịp độ quá chậm, đẩy nhanh tiến triển" | Điều chỉnh mật độ đại cương chương sau |

## Triết lý thiết kế

> **Chuyển độ phức tạp từ code sang model.** Code càng ít, chỗ có thể hỏng càng ít. Quyền ra quyết định giao cho vai trò giỏi quyết định hơn.

### LLM lái, càng đơn giản càng ổn định

- **Quyền quyết định thuộc LLM** — Toàn bộ quyết định quy trình do Coordinator tự chủ phán xét, Host không can thiệp. Khi công cụ thất bại trả về lỗi cấu trúc, do LLM tự quyết thử lại hay điều chỉnh chiến lược
- **Công cụ chỉ trả fact** — IO nguyên tử + ghi checkpoint, giá trị trả về là trường JSON fact（`final_verdict` / `pending_rewrites` / `arc_end_reached`）, không kèm chuỗi lệnh nào
- **Reminder lái mỗi vòng** — Host đọc tầng fact trước mỗi vòng gọi LLM, chạy generator hàm thuần sinh `<system-reminder>` tiêm vào, lệnh không vào lịch sử lâu dài, mỗi vòng tính lại từ fact
- **StopGuard gác vật lý** — Khi `Phase ≠ Complete` Coordinator vật lý không thể `end_turn`, chặn liên tục quá giới hạn mới nâng cấp chấm dứt
- **Từ chối điều phối phức tạp** — Không có task queue, không scheduler, không policy engine. Một Run của Coordinator là dòng điều khiển duy nhất
- **Model càng mạnh lợi càng lớn** — Kiến trúc để quyền quyết định trong prompt và ngữ nghĩa công cụ, sau khi model nâng cấp trực tiếp hưởng lợi, Host không cần sửa một dòng

### Vòng kín tự động hoàn chỉnh

Một câu nhập, tiểu thuyết hoàn chỉnh xuất：

```
"Viết một tiểu thuyết trinh thám" → Xây thế giới quan → Thiết kế nhân vật → Quy hoạch đại cương
                → Viết từng chương → Đánh giá chất lượng → Tự động viết lại
                → Tóm tắt cấp cung → Snapshot nhân vật → Hoàn thành thành sách
```

- **Coordinator tự chủ điều phối** — Trong một vòng lặp dài đọc tầng fact + Reminder quyết định bước tiếp, không cần Host can thiệp
- **Writer tự chủ sáng tác** — Mỗi chương độc lập hoàn thành vòng kín plan → draft → check → commit
- **Editor tự chủ đánh giá** — Phân tích vấn đề cấu trúc xuyên chương, xuất phán quyết và phạm vi ảnh hưởng
- **Architect tự chủ xây dựng** — Từ một câu yêu cầu suy ra cài đặt hoàn chỉnh, lúc ranh giới cung/cuốn tự chủ triển khai quy hoạch tiếp
- **Quản lý mồi nhử tự động** — Găm mồi, thúc đẩy, thu hồi toàn trình do Agent tự theo dõi
- **Điều chỉnh nhịp độ tự động** — Theo dõi lịch sử tuyến kể và loại neo, tránh chương liên tiếp cấu trúc lặp

### Tách fact và lệnh

Công cụ chỉ trả fact, lệnh do Reminder mỗi vòng tính lại từ tầng fact：

- `commit_chapter` / `save_review` trả về fact cấu trúc（`final_verdict` / `pending_rewrites` / `arc_end_reached` / `next_chapter`）, không kèm bất kỳ chuỗi `[hệ thống]` nào
- Generator hàm thuần dưới `internal/host/reminder/` đọc `Progress` + `Outline`, mỗi vòng pre-turn sinh `<system-reminder>`: `flow`（hiện nên làm gì / phanh cuối cung）/ `queue_guard`（cấm chương mới khi hàng đợi chưa xóa）/ `book_complete`（chỉ khi toàn sách xong mới cho qua）. Ssubclass vật lý do `StopGuard` đảm nhận khi `phase≠Complete` từ chối `end_turn`
- Reminder chỉ tồn tại một vòng, không vào lịch sử, không tham gia nén; quy tắc có unit test, thoái hóa có thể bị hồi quy bắt được

Như vậy lệnh không bị nuốt bởi chuỗi gọi, cũng không trôi dạt trong sản phẩm công cụ. Sửa bug chỉ cần thêm một generator + một test.

## Technology Stack

- **Go 1.25** — Ngôn ngữ chính
- **[agentcore](https://github.com/voocel/agentcore)** — Hạt nhân Agent tối giản（tool-calling + streaming）
- **[litellm](https://github.com/voocel/litellm)** — Adapter giao diện LLM thống nhất
- **[Bubble Tea](https://github.com/charmbracelet/bubbletea)** — Framework TUI terminal

## License

MIT

Dự án này tham gia tích cực và công nhận [cộng đồng linux.do](https://linux.do/).
