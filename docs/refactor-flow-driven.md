# Đề án tái cấu trúc: Hybrid Coordinator — Host định tuyến × LLM phán định

> Trạng thái: **Đã được chấp nhận và triển khai** (2026-04-20)
> Thời gian nghiên cứu: 2026-04-20
> Tài liệu hiện hành tương ứng: `docs/architecture.md` §2 / §3 / §7 / §8 / §13 đã được cập nhật đồng bộ
>
> **Tài liệu này là bản thứ hai.** Các vấn đề của bản thứ nhất (phương án triệt để — xoá hoàn toàn Coordinator) xem phụ lục A, giữ lại phần này để tránh lặp lại sai lầm.
>
> Kết quả triển khai:
> - `internal/host/flow/` mới tạo (router.go / state.go / dispatcher.go / router_test.go, 15 nhánh đơn vị kiểm thử đều đạt)
> - `internal/host/reminder/` xoá `flow.go` / `queue_guard.go` / `book_complete.go`; giữ lại StopGuard và Guard của sub-agent
> - `assets/prompts/coordinator.md` từ 88 dòng giảm xuống ~45 dòng (nhiệm vụ thu hẹp còn thực thi lệnh Host + phán định + chọn loại khi khởi động)
> - `internal/host/resume.go` đơn giản hoá đáng kể, chỉ tạo label và prompt ngắn, bước tiếp theo cụ thể do Router phân phối sau lần đầu TurnEnd
> - `internal/store/` thêm phương thức hỗ trợ `HasArcReview` / `HasArcSummary` / `HasVolumeSummary` / `CheckConsistency`
> - `observer.go` bug agent state không dừng ở working cũng được sửa cùng lúc

---

## 1. Bối cảnh

### 1.1 Định vị dự án

```
agentcore       — framework agent chung
litellm         — cổng LLM chung
ainovel-cli     — agent chuyên biệt sáng tác tiểu thuyết (dự án này)
```

Không gian quyết định của agent chuyên ngành là **kín**: sơ đồ quy trình cố định, nhánh hữu hạn, thúc đẩy bởi sự thật. Triết lý thiết kế của agent chung ("đặt cược vào khả năng mô hình") khi áp dụng vào chuyên ngành có nguy cơ thái quá.

### 1.2 Mục tiêu người dùng (theo thứ tự ưu tiên)

1. **Ổn định** — viết liên tục, không gián đoạn do định tuyến sai
2. **Tận dụng lợi ích nâng cấp LLM** — kiến trúc không đối đầu với khả năng mô hình
3. **Tận dụng đầy đủ khả năng đa agent** — phân công chức năng rõ ràng

Đề án này thực hiện **cải tiến Pareto** giữa ba mục tiêu (không hy sinh mục tiêu này để đổi lấy mục tiêu khác).

---

## 2. Nghiên cứu hiện trạng

### 2.1 Phân loại điểm quyết định của Coordinator

Trích xuất từng điểm quyết định trong `coordinator.md`:

| # | Điểm quyết định | Tính chất | Tần suất |
|---|---|---|---|
| 1 | Chọn architect_long / short khi khởi động | Phán định (hiểu ngữ nghĩa) | 1 lần mỗi sách |
| 2 | Mở rộng đầu vào (<20 chữ tự động bổ sung) | Phán định (sáng tạo) | 0-1 lần mỗi sách |
| 3 | Vòng lặp bổ sung quy hoạch | Định tuyến (thúc đẩy bởi sự thật) | 1-3 lần |
| 4 | Bước tiếp theo sau mỗi chương commit | **Định tuyến** | **1-2 lần mỗi chương** |
| 5 | Thực hiện từng bước đánh giá cuối chuỗi | Định tuyến | 3-5 lần mỗi chuỗi |
| 6 | Phân nhánh verdict đánh giá | Định tuyến (đã mã hoá, xem §2.3) | 1 lần mỗi chuỗi |
| 7 | Xử lý can thiệp người dùng | Phán định (bắt buộc LLM) | Tuỳ ý |
| 8 | Phân công lại khi sub-agent báo lỗi | Định tuyến | Thỉnh thoảng |
| 9 | Xuất tổng kết khi hoàn thành toàn sách | Định tuyến | 1 lần |

**Kết luận**: Trong 9 điểm quyết định, 6 điểm là định tuyến thuần tuý (tra bảng), 3 điểm thực sự cần LLM phán định. **Tần suất định tuyến cao hơn nhiều so với phán định** (1-2 lần mỗi chương vs vài lần mỗi sách).

### 2.2 Kênh Reminder đã là bán thành phẩm mã hoá quy trình

Các generator dưới `internal/host/reminder/` mỗi vòng tạo **chỉ thị cụ thể đến mức hành động** dựa trên sự thật:

- `flow.go` → `"Hiện tại flow=writing, next_chapter=37. Vui lòng gọi trực tiếp subagent(writer, \"Viết chương 37\")..."`
- `queue_guard.go` → `"Hiện tại flow=rewriting, hàng chờ: [3,5]. Vui lòng gọi ngay writer viết lại từng chương..."`
- `book_complete.go` → `"Toàn sách đã hoàn thành. Vui lòng xuất tổng kết toàn sách..."`

**Kiến trúc hiện tại có double dispatch**:
```
Lớp quy tắc: coordinator.md định nghĩa "nếu A thì B"
  ↓
Lớp Reminder: mỗi vòng cụ thể hoá quy tắc dựa trên sự thật → tạo "bây giờ hãy làm B"
  ↓
Lớp LLM: đọc reminder tạo tool_call (về cơ bản là nhắc lại reminder)
  ↓
SubAgent thực thi
```

**LLM thực chất chỉ "thực thi" chỉ thị mà Reminder cung cấp**. Khâu trung gian này vừa tốn tokens, vừa gây thiếu xác định (LLM có thể không tuân thủ hoàn toàn reminder, ví dụ lỗi định tuyến mid đã quan sát được).

### 2.3 Lớp công cụ đã đảm nhận phần lớn phán đoán

- `save_review.evaluateScorecardGate()`: cổng thẻ điểm, tự động nâng cấp accept lên polish/rewrite
- `save_review.ContractStatus` kiểm tra: contract=missed tự động nâng cấp thành rewrite
- `commit_chapter.CheckArcBoundary()`: tính toán tức thời `arc_end / needs_expansion / needs_new_volume`
- `commit_chapter.applyCompletion()`: xác định tức thời `book_complete`
- `CommitResult` trả về 17 trường sự thật

**Kết luận**: Lớp công cụ đã mã hoá phần lớn "phán đoán" thành code, Coordinator nhận các sự thật này ra quyết định về cơ bản chỉ là if-else.

### 2.4 Chi phí thực tế của hiện trạng

Mỗi vòng Coordinator LLM mỗi chương:
- **1-2 turns mỗi chương** (đọc system prompt ~3000 tokens + reminder ~200 tokens + lịch sử + CommitResult ~500 tokens → tạo tool_call ~50 tokens)
- Tiểu thuyết dài 200 chương khoảng **200-400 turns** gọi Coordinator LLM
- Trong đó **~90% là định tuyến thuần** (LLM nhắc lại reminder), **~10% là phán định**

**Mỗi chương ~3500-7000 tokens cho quyết định Coordinator, 95% là dư thừa** (Reminder đã tính ra đáp án).

---

## 3. Phương án thiết kế: Hybrid Coordinator

### 3.1 Tư duy cốt lõi

**Chuyển quyết định quy trình từ LLM sang Host, nhưng giữ Coordinator làm nút phán định và kênh thực thi chỉ thị**.

```
┌──────────────────────────────────────────────────────────┐
│                   Entry (TUI / headless)                   │
└────────────────────────────────┬─────────────────────────┘
                                 │ Start / Resume / Steer
┌────────────────────────────────▼─────────────────────────┐
│                            Host                            │
│                                                             │
│   ┌──────────────────────────────────────────────────┐     │
│   │  Flow Router (thành phần cốt lõi mới)            │     │
│   │  ───────────                                      │     │
│   │  Đăng ký sự kiện Coordinator: kích hoạt khi     │     │
│   │  sub-agent tool trả về                            │     │
│   │  Hàm thuần: route(Progress, Checkpoint, Boundary) │     │
│   │      → NextInstruction                             │     │
│   │  Có chỉ thị → coordinator.FollowUp(chỉ thị)      │     │
│   │  Không chỉ thị (kịch bản phán định)               │     │
│   │  → không can thiệp, để LLM tự chủ                │     │
│   └──────────────────────────────────────────────────┘     │
│                                                             │
│   Giữ lại: API vòng đời / Observer / Usage Tracker         │
│   Giữ lại: resume.go (đơn giản hoá, không đổi lõi)        │
└────────────────────────────────┬─────────────────────────┘
                                 │
┌────────────────────────────────▼─────────────────────────┐
│                    Coordinator Agent (LLM)                  │
│                                                             │
│   Nhiệm vụ thu hẹp còn hai loại:                           │
│   1. Nhận chỉ thị Host FollowUp → tạo tool_call tương ứng  │
│   2. Tự chủ phán định khi Steer của người dùng đến         │
│      (truy vấn / chỉnh sửa / đánh giá)                     │
│                                                             │
│   coordinator.md: 88 dòng → ~25 dòng                       │
│   MaxTurns: 1000 giữ lại (phản hồi steer + thực thi lệnh)  │
└────────────────────────────────┬─────────────────────────┘
                                 │
                                 ▼
         ┌──────────────────────┼───────────────────────┐
         ▼                      ▼                       ▼
    ┌────────┐             ┌────────┐             ┌────────┐
    │Architect│             │ Writer │             │ Editor │
    └────────┘             └────────┘             └────────┘
```

### 3.2 Phân chia lại trách nhiệm

| Lớp | Làm gì | Không làm gì |
|---|---|---|
| **Host / Flow Router** | Đọc sự thật → hàm thuần định tuyến → chỉ thị FollowUp | Tự gọi SubAgent (vẫn qua Coordinator) |
| **Coordinator** | Thực thi lệnh Host + phán định can thiệp người dùng + chọn quy hoạch khi khởi động | Tự quyết định "bước tiếp theo làm gì" |
| **SubAgent (A/W/E)** | Công việc chuyên môn | Không thay đổi |
| **Lớp công cụ** | Lưu trữ nguyên tử + trả về sự thật | Không thay đổi |

**Bất biến trọng yếu**:
- ✅ Coordinator vẫn là một agent run liên tục, giữ "nhận thức liên tục" toàn sách
- ✅ Steer người dùng vẫn qua `coordinator.Inject()`, khả năng ngắt ngay được giữ lại
- ✅ SubAgentTool vẫn do LLM gọi (đi đường native agentcore), luồng sự kiện / ContextManager / chuyển model đều không đổi
- ✅ agentcore không sửa gì

### 3.3 Logic cụ thể của Flow Router

```go
// internal/host/flow/router.go

type NextInstruction struct {
    Agent  string   // architect_long / architect_short / writer / editor
    Task   string   // Mô tả nhiệm vụ cho sub-agent
    Reason string   // Lý do cho Coordinator xem (tuỳ chọn, tiện gỡ lỗi)
}

type RouterState struct {
    Progress        *domain.Progress
    LatestCheckpoint *domain.Checkpoint
    // Biên chuỗi của chế độ phân tầng (tính khi chương trước hoàn thành)
    LastCompleted   int
    ArcBoundary     *store.ArcBoundary
    HasArcReview    bool
    HasArcSummary   bool
    // Mục thiếu trong thiết lập cơ bản
    FoundationMissing []string
}

// Route trả về chỉ thị bước tiếp theo. Trả nil nghĩa là để Coordinator tự chủ phán định (kịch bản phán định).
func Route(s RouterState) *NextInstruction {
    p := s.Progress

    // 0. Trạng thái kết: để LLM xuất tổng kết, không định tuyến
    if p.Phase == domain.PhaseComplete {
        return nil
    }

    // 1. Giai đoạn quy hoạch: phán định (chọn nhà quy hoạch) do LLM làm, không định tuyến
    if p.Phase != domain.PhaseWriting {
        return nil
    }

    // 2. Giai đoạn viết
    // 2a. Hàng chờ viết lại/dòm chân ưu tiên
    if len(p.PendingRewrites) > 0 {
        ch := p.PendingRewrites[0]
        verb := "viết lại"
        if p.Flow == domain.FlowPolishing {
            verb = "dòm chân"
        }
        return &NextInstruction{
            Agent:  "writer",
            Task:   fmt.Sprintf("%s chương %d", verb, ch),
            Reason: fmt.Sprintf("Hàng chờ PendingRewrites còn %d chương", len(p.PendingRewrites)),
        }
    }

    // 2b. Đang đánh giá: không định tuyến, để Coordinator theo kết quả save_review đi phân nhánh verdict
    if p.Flow == domain.FlowReviewing {
        return nil
    }

    // 2c. Xử lý hậu kỳ cuối chuỗi ở chế độ phân tầng
    if p.Layered && s.ArcBoundary != nil && s.ArcBoundary.IsArcEnd {
        b := s.ArcBoundary
        if !s.HasArcReview {
            return &NextInstruction{
                Agent:  "editor",
                Task:   fmt.Sprintf("Đánh giá cấp chuỗi cho chuỗi %d tập %d", b.Arc, b.Volume),
                Reason: "Đánh giá cuối chuỗi chưa hoàn thành",
            }
        }
        if !s.HasArcSummary {
            return &NextInstruction{
                Agent:  "editor",
                Task:   fmt.Sprintf("Tạo tóm tắt chuỗi %d tập %d", b.Arc, b.Volume),
                Reason: "Tóm tắt chuỗi chưa hoàn thành",
            }
        }
        if b.NeedsExpansion {
            return &NextInstruction{
                Agent:  "architect_long",
                Task:   fmt.Sprintf("Triển khai chuỗi %d tập %d (save_foundation type=expand_arc)", b.NextArc, b.NextVolume),
                Reason: "Khung chuỗi tiếp theo cần triển khai",
            }
        }
        if b.NeedsNewVolume {
            return &NextInstruction{
                Agent:  "architect_long",
                Task:   "Đánh giá và thực hiện save_foundation(type=append_volume) hoặc mark_final",
                Reason: "Tập kết thúc cần quyết định bổ sung tập mới",
            }
        }
    }

    // 2d. Tiếp tục viết bình thường
    next := p.NextChapter()
    return &NextInstruction{
        Agent:  "writer",
        Task:   fmt.Sprintf("Viết chương %d", next),
        Reason: "Tiếp tục viết",
    }
}
```

**Đặc tính hàm**:
- Hàm thuần (đầu vào RouterState, đầu ra NextInstruction)
- Có thể đơn vị kiểm thử (cho trạng thái, khẳng định kết quả định tuyến)
- **Trả nil là hợp pháp** — nghĩa là "đây là kịch bản phán định, hãy để LLM tự chủ"

### 3.4 Thời điểm kích hoạt

Host đăng ký sự kiện `agentcore.EventToolExecEnd`:

```go
coordinator.Subscribe(func(ev agentcore.Event) {
    if ev.Type == agentcore.EventToolExecEnd && ev.Tool == "subagent" && !ev.IsError {
        // SubAgent vừa trả về → đọc trạng thái mới nhất → định tuyến
        h.flowRouter.Dispatch()
    }
})
```

```go
func (r *FlowRouter) Dispatch() {
    state := r.loadState()
    instruction := Route(state)
    if instruction == nil {
        return // Kịch bản phán định, để LLM tự chủ
    }
    msg := formatInstruction(instruction)
    _ = r.coordinator.FollowUp(agentcore.UserMsg(msg))
}

func formatInstruction(i *NextInstruction) string {
    return fmt.Sprintf(
        "[Host ban chỉ thị] Bước tiếp theo: gọi subagent(%s, %q)\n"+
        "Lý do: %s\n"+
        "Đây là chỉ thị rõ ràng từ lớp quy trình, vui lòng thực thi ngay, không gọi novel_context trước, không xuất suy luận trước.",
        i.Agent, i.Task, i.Reason,
    )
}
```

### 3.5 Khả năng đáp ứng và đồng thời

**Đường dẫn Steer người dùng** (không thay đổi):
```
Steer → coordinator.Inject(UserMsg("[Can thiệp người dùng] xxx"))
```

- Đang chạy: tin nhắn chèn vào hàng đợi run hiện tại
- Idle: resume run
- Paused: xếp hàng

**Đồng thời giữa chỉ thị định tuyến + Steer**:
- Cả hai đều vào hàng đợi tin nhắn của Coordinator, xử lý theo thứ tự native agentcore
- Nếu Host vừa gửi `FollowUp("[Host chỉ thị] Viết chương 37")`, ngay sau đó người dùng Steer `"Dừng một chút, chỉnh phong cách"`
  - Coordinator xử lý chỉ thị Host trước? Hay Steer trước?
  - **Ngữ nghĩa `Inject` là chèn lên đầu hàng đợi hiện tại**, nên Steer được xử lý trước
  - Đây là hành vi mong muốn: can thiệp người dùng ưu tiên cao hơn điều độ thường lệ của Host

**Tránh xung đột giữa chỉ thị Host và Steer**:
- Flow Router sau khi nhận tín hiệu "Steer đã chèn" sẽ **tạm dừng** vài turn (để Coordinator xử lý xong Steer rồi mới định tuyến)
- Cảm nhận kết quả xử lý Steer qua đăng ký `agentcore.EventMessageEnd` + kiểm tra thay đổi trạng thái Progress

### 3.6 Ví dụ đơn giản hoá coordinator.md

Từ 88 dòng giảm xuống khoảng 25 dòng:

```markdown
Bạn là tổng điều phối sáng tác tiểu thuyết.

## Chế độ làm việc của bạn

**Chính**: Host sẽ ban `[Host ban chỉ thị]` sau mỗi lần sub-agent trả về, bảo bạn bước tiếp theo gọi sub-agent nào làm gì. Nhận chỉ thị thì ngay lập tức tạo tool_call tương ứng, không gọi novel_context suy luận trước, không nhắc lại.

**Phán định**: Khi gặp các trường hợp sau bạn cần tự chủ phán đoán (Host không ban chỉ thị, bạn phải hành động tự chủ):

### Khi khởi động: Chọn nhà quy hoạch

- Mặc định → `architect_long`
- Chỉ khi người dùng yêu cầu rõ ràng truyện ngắn/đơn tập/tiểu_sg7 và giới hạn trong 25 chương → `architect_short`

Nếu đầu vào người dùng < 20 chữ, trước hết bổ sung hướng khác biệt, độc giả mục tiêu, ít nhất một hook thuật chuyện phi thường vào mô tả task, rồi phân phối.

### Steer người dùng

Định dạng: `[Can thiệp người dùng] xxx`

- **Loại truy vấn** (hỏi trạng thái/thiết lập): xuất trực tiếp câu trả lời văn bản, không cần gọi thêm công cụ; Host sẽ tiếp tục phân phối.
- **Loại chỉnh sửa** (yêu cầu đổi thiết lập/viết lại/chỉnh phong cách): đánh giá phạm vi ảnh hưởng:
  - Liên quan thay đổi thiết lập → gọi architect_* làm `save_foundation(type=...)`
  - Liên quan chương đã viết → để công cụ tự động ghi các chương mục tiêu vào `PendingRewrites` (có thể thông qua việc gọi lại writer kèm ý định viết lại)
  - Chỉ ảnh hưởng phong cách phía sau → mô tả ngắn gọn yêu cầu, lần sau nhận chỉ thị Host thì đính kèm vào mô tả task của writer

## Công cụ

- `subagent(agent, task)`: gọi sub-agent
- `novel_context`: chỉ sử dụng khi cần truy vấn người dùng, không gọi khi chỉ thị Host đã đến

## Sub-agent

- `architect_long` / `architect_short` / `writer` / `editor`

## Cấm

- Gọi novel_context trước khi hành động khi chỉ thị Host đã đến
- Tự quyết định bước tiếp theo khi không có Steer người dùng và không có chỉ thị Host
```

### 3.7 Kênh Reminder giảm béo đáng kể

**Xoá**:
- `flow.go` (Host FollowUp đã ban chỉ thị cụ thể, nhắc nhở định tuyến của Reminder mất giá trị)
- `queue_guard.go` (hàng chờ do Host Router đảm bảo)
- `book_complete.go` (Host FollowUp chỉ thị xuất tổng kết khi Phase=Complete)

**Giữ lại**:
- `subagent_guards.go` (StopGuard của Writer/Architect/Editor, đảm bảo sub-agent không kết thúc tay không)
- Thêm `foundation_reminder.go` nhẹ: giai đoạn quy hoạch báo cho Coordinator các mục thiếu (đây là **thông tin cần cho phán định** chứ không phải chỉ thị định tuyến)

**StopGuard giữ lại**:
- StopGuard của Coordinator giữ lại (chặn end_turn làm an toàn khi `Phase != Complete`)
- Thêm nhắc nhở khi "nhận chỉ thị Host nhưng vòng này chưa gọi sub-agent tương ứng"

### 3.8 resume.go đơn giản hoá nhỏ

Hiện tại `buildResumePrompt` theo checkpoint tạo chỉ thị ngôn ngữ tự nhiên chi tiết đến từng bước (121 dòng).

Kiến trúc mới:
- Khi Resume đọc Progress trước, Flow Router tính ra `NextInstruction`
- Coordinator nhận một resume prompt **rất ngắn**, rồi chờ chỉ thị FollowUp từ Host

```
[Phục hồi] Sách 「xxx」 đã hoàn thành N chương, vào giai đoạn XX.
Vui lòng chờ chỉ thị bước tiếp theo từ Host, hoặc xử lý can thiệp người dùng có thể còn lại trong thời gian ngừng.
```

Gần như toàn bộ logic nhánh hạ xuống Flow Router (Router vốn đã định tuyến theo trạng thái, Resume không cần đường dẫn đặc biệt).

---

## 4. Đánh giá mức độ đạt mục tiêu

### 4.1 Ổn định

| Rủi ro | Hiện tại | Kiến trúc mới |
|---|---|---|
| Coordinator chọn sai architect | Đã xảy ra (lỗi định tuyến mid) | Khi khởi động vẫn là phán định, nhưng prompt từ ba mức về dạng nhị nguyên (đã thực hiện), mặt sai giảm mạnh |
| Coordinator không tuân "chỉ nói viết chương N" | Đã xảy ra | Host ban chỉ thị định dạng cố định, không cần LLM tạo mô tả task |
| Coordinator bỏ sót kiểm tra queue_drained | Đã xảy ra | Host Router bắt buộc đi theo thứ tự |
| Coordinator quên gọi editor sau commit cuối chuỗi | Có thể | Host Router phát hiện IsArcEnd && !HasArcReview thì phân phối trực tiếp |
| Nhánh phục hồi sau sập thiếu | Khoảng trống đã biết | Máy trạng thái của Flow Router tự nhiên bao phủ mọi nhánh |
| StopGuard chặn liên tiếp 5 lần nâng cấp fatal | Tồn tại | Chỉ thị Host rõ ràng nên LLM khó bị chặn liên tiếp (trừ khi prompt hỏng nghiêm trọng) |

### 4.2 Lợi ích nâng cấp LLM

| Chiều | Mức giữ lại |
|---|---|
| Nâng cấp model Writer → chất lượng viết | 100% |
| Nâng cấp model Editor → đánh giá chính xác | 100% |
| Nâng cấp model Architect → quy hoạch tinh tế | 100% |
| **Nâng cấp model Coordinator → phán định chính xác hơn** | **100%** (kịch bản phán định giữ lại) |
| ~~Nâng cấp model Coordinator → định tuyến chính xác hơn~~ | Bỏ (tỷ lệ lỗi định tuyến vốn nên là 0, không cần LLM thông minh hơn) |

**Giữ lại trọng yếu**: Đánh giá can thiệp người dùng, chọn loại quy hoạch, phán đoán biên verdict v.v. vẫn do LLM xử lý, nâng cấp mô hình hưởng lợi trực tiếp.

### 4.3 Khả năng đa agent

- SLượng SubAgent, chức năng, phương thức lắp ráp **hoàn toàn không đổi**
- Dị mô hình (coordinator/architect/writer/editor cấu hình độc lập) **hoàn toàn không đổi**
- Coordinator vẫn là run liên tục, giữ "góc nhìn toàn sách"
- Phương tiện cộng tác (sản phẩm trong Store) không đổi

### 4.4 Khả năng đáp ứng

- Khả năng ngắt Steer người dùng qua `coordinator.Inject` **hoàn toàn giữ lại**
- Host Router phân phối chỉ thị khi SubAgent trả về, đi cùng kênh tin nhắn với Steer người dùng
-.priority Inject cao hơn FollowUp (`Inject` ngữ nghĩa là chèn đầu), Steer không bị chỉ thị Host đẩy ra

### 4.5 Chi phí Token

Hiện tại mỗi chương: Coordinator ~3500-7000 tokens × 1-2 turns = 3500-14000 tokens

Kiến trúc mới mỗi chương:
- Coordinator prompt từ ~3000 tokens giảm xuống ~800 tokens
- Mỗi chương vẫn cần 1 turn (Coordinator đọc chỉ thị FollowUp + tạo tool_call)
- Tổng cộng ~1000-1500 tokens

**Tiết kiệm 60-80%**. Tiểu thuyết dài 200 chương tiết kiệm khoảng 400k-1M tokens (không triệt để 100% như phương án cấp tiến, nhưng không hy sinh khả năng đáp ứng và góc nhìn toàn sách).

---

## 5. Tác động đến docs/architecture.md

### 5.1 §2 Điều chỉnh nguyên tắc cốt lõi

**Nguyên tắc một** (vòng lặp chính do LLM điều khiển) → điều chỉnh thành:
```
LLM điều khiển sáng tác và phán định, Host điều khiển định tuyến quy trình.

- Sáng tác và phán định (quyết định cần hiểu ngữ nghĩa, đánh giá chất lượng, nhận dạng ý định) vẫn để LLM
- Định tuyến quy trình (đọc sự thật → tra bảng → ban chỉ thị) do code Host đảm nhận
- Host không vòng qua Coordinator để gọi SubAgent trực tiếp, mà qua FollowUp ban chỉ thị rõ ràng,
  giữ Coordinator làm kênh thực thi chỉ thị và nút phán định
```

**Nguyên tắc hai** (đặt cược vào khả năng mô hình, không đặt cược vào mã cứng) → điều chỉnh thành:
```
Đặt cược vào mô hình ở chiều sáng tác và phán định (khả năng phán định của Writer/Editor/Architect/Coordinator),
dùng code diễn đạt ở chiều định tuyến quy trình (không gian quyết định của agent chuyên ngành là kín, LLM không có lợi nhuần cho tác vụ tra bảng).
```

### 5.2 §13 Điều chỉnh danh sách cấm

- §13.13 "Không làm Host đọc file tín hiệu → chèn chỉ thị bước tiếp theo trên mặt điều khiển xác định" →
  **Sửa cách diễn đạt**: "Không dùng file tín hiệu làm IPC (đọc trực tiếp Progress + Checkpoint là đủ), Host đọc sự thật rồi qua `coordinator.FollowUp` ban chỉ thị gọi sub-agent rõ ràng, là định tuyến chuyên ngành hợp lý"
- §13.14 "Không làm mã cứng máy trạng thái cho Flow chuyển đổi" →
  **Sửa cách diễn đạt**: "Nhãn Flow vẫn chỉ do công cụ cập nhật (không viết 'nếu A thì SetFlow(B)' máy trạng thái trong Host), nhưng Flow Router có thể quyết định bước tiếp theo gọi ai dựa trên Flow và các sự thật khác"

### 5.3 §7 Điều chỉnh lắp ráp Agent

- Giữ lại lắp ráp Coordinator
- `coordinator.md` từ 88 dòng giảm xuống ~25 dòng
- Kênh Reminder thu hẹp (xoá flow/queue_guard/book_complete, giữ foundation/subagent_guards)
- Thêm gói `internal/host/flow/`

---

## 6. Điểm yếu đã biết (liệt kê trung thực)

### 6.1 Tiến hoá dài hạn của Flow Router

- Khi thêm kịch bản mới (trạng thái flow mới, xử lý hậu kỳ cuối chuỗi mới), switch-case của Router sẽ dài hơn
- Cần ràng buộc nghiêm ngặt: **chỉ xử lý định tuyến, không xử lý logic nghiệp vụ**; quy tắc quyết định viết đơn vị kiểm thử
- Cảnh giác như v0.0.1 `handleSubAgentDone` luôn hữu hiệu; nhưng phương án này qua "hàm thuần + đơn vị kiểm thử + chỉ gọi sự thật thuần" tránh trượt thành đối tượng tối cao

### 6.2 Phức tạp của can thiệp người dùng

- Thiết kế hiện tại giao Steer hoàn toàn cho LLM phán định của Coordinator
- Nhưng một số Steer trải nhiều loại (ví dụ "làm rõ nhân vật A mấy chương đầu + thêm tuyến phụ cho nhân vật đó phía sau")
- Cần dựa vào khả năng LLM để phân giải, prompt cần chỉ dẫn rõ ràng
- **Phần này nâng cấp mô hình hưởng lợi trực tiếp** (so với mã cứng enum phân loại InterventionAgent, LLM phán định linh hoạt phù hợp kịch bản thực tế hơn)

### 6.3 Tiền đề nhất quán của lớp sự thật

- Router quyết định dựa trên Progress + Checkpoint, lớp sự thật phải đáng tin cậy
- Hiện tại `withWriteLock` đóng gói tốt, bộ ba commit_chapter hoàn thành nguyên tử
- Nhưng nếu lớp sự thật bất nhất (ví dụ Progress nói chương 3 hoàn thành nhưng chapters/ không có), Router sẽ quyết định sai
- Đề xuất: thêm một lần **kiểm tra nhất quán lớp sự thật** khi khởi động (nếu phát hiện Progress.CompletedChapters không khớp thư mục chapters/, báo warning)

### 6.4 Coordinator vẫn giữ khả năng định tuyến LLM

- Ngay cả khi chỉ thị rõ ràng, LLM có thể "sáng tạo" không thực thi (ví dụ tạo một đoạn suy nghĩ rồi mới gọi công cụ)
- StopGuard an toàn: nhận chỉ thị Host nhưng vòng này chưa gọi sub-agent thì chèn nhắc nhở
- Đây là an toàn, không phải cấm — mô hình mạnh thỉnh thoảng "nghĩ thêm một bước" cũng không phải điều xấu

### 6.5 Yêu cầu phủ kiểm thử cao hơn

- Flow Router là hàm thuần, phải có đơn vị kiểm thử đầy đủ (bao phủ mọi tổ hợp Phase × Flow × Boundary)
- Kiểm thử tích hợp: mô phỏng chuỗi hoàn chỉnh "commit → router → FollowUp → coordinator phản hồi → subagent"
- Kiểm thử phục hồi sập: kill tiến trình rồi resume, khẳng định Router suy luận đúng bước tiếp theo

---

## 7. Lộ trình triển khai

### Giai đoạn 1: Củng cố lớp sự thật (khoảng 0.5 ngày)

- Bổ sung kiểm tra nhất quán §6.3: quét một lần khi khởi động/Resume, tạo warning
- Đảm bảo API `store.HasArcReview(vol, arc)` và `HasArcSummary(vol, arc)` có sẵn (nếu chưa có thì thêm)

### Giai đoạn 2: Nhập khung Flow Router (khoảng 1 ngày)

- Tạo gói `internal/host/flow/` mới:
  - `route.go` — hàm thuần `Route(state) → *NextInstruction`
  - `dispatcher.go` — đăng ký sự kiện + FollowUp ban chỉ thị
  - `route_test.go` — đơn vị kiểm thử bao phủ mọi nhánh
- Điều khiển bật/tắt qua config `flow_driven: true/false`
- Mặc định tắt (false), chạy đối chiếu trước

### Giai đoạn 3: Kích hoạt và xác minh (khoảng 1 ngày)

- Bật `flow_driven: true`
- Chạy một tiểu thuyết 30-50 chương, so sánh chỉ số:
  - SLượng gọi Coordinator LLM
  - SLượng lỗi định tuyến (nên là 0)
  - Khả năng đáp ứng (steer ngắt có bình thường không)
- Sửa bug, điều chỉnh quy tắc Router

### Giai đoạn 4: Đơn giản hoá coordinator.md + Reminder giảm béo (khoảng 0.5 ngày)

- Sửa coordinator.md theo §3.6
- Xoá `reminder/flow.go / queue_guard.go / book_complete.go`
- Giữ reminder foundation cần thiết
- Cập nhật subagent StopGuard nếu cần (thường không cần)

### Giai đoạn 5: Đơn giản hoá resume.go (khoảng 0.5 ngày)

- Xoá phần lớn nhánh của `buildResumePrompt`
- Thay bằng tin nhắn ngắn gọn chung "[Phục hồi] Vui lòng chờ chỉ thị từ Host"
- Sau Resume Router tự nhiên suy luận ra hành động tiếp tục

### Giai đoạn 6: Cập nhật tài liệu kiến trúc (khoảng 0.5 ngày)

- Sửa `docs/architecture.md` §2 / §13 / §7 theo §5
- Chuyển trạng thái tài liệu đề án này sang "đã chấp nhận", lưu vào `docs/history/`

### Giai đoạn 7: Thời kỳ quan sát (2-4 tuần)

- Chạy liên tục 2-3 tiểu thuyết dài (mỗi cái 100+ chương)
- Ghi nhận mọi lỗi định tuyến (nếu có), vấn đề đáp ứng, hành vi Coordinator bất thường
- Tinh chỉnh quy tắc Router và coordinator.md dựa trên quan sát

**Tổng cộng khoảng 4 ngày triển khai + thời kỳ quan sát**.

---

## 8. Bảng so sánh

| Chiều | Kiến trúc hiện tại | Hybrid (phương án này) | Phương án cấp tiến (Phụ lục A) |
|---|---|---|---|
| Ổn định | Trung (LLM thỉnh thoảng định tuyến sai) | **Cao** | Cao |
| Khả năng đáp ứng | Cao | **Cao** | **Thấp** (Host gọi trực tiếp SubAgent không thể ngắt) |
| Lợi ích LLM | 100% | **100%** | 85% (bỏ chiều định tuyến) |
| Tiết kiệm Token | 0 | ~70% | ~95% |
| Góc nhìn toàn sách | Có | **Có** | Không (mỗi SubAgent chạy độc lập) |
| Chi phí triển khai | - | Trung (khoảng 4 ngày) | Cao (khoảng 1 tuần + sửa agentcore) |
| Cập nhật tài liệu | - | Nhỏ (§2/§13 điều chỉnh nhỏ) | Lớn (viết lại nguyên tắc §2) |
| Cần sửa agentcore | - | Không | Có thể (gọi trực tiếp SubAgent) |
| Khó khôi phục | - | Thấp (bật/tắt config) | Cao |

---

## 9. Điểm quyết định

1. **Có chấp nhận đề án này (Hybrid Coordinator) không?** [ ] Chấp nhận · [ ] Chấp nhận sau sửa đổi · [ ] Không chấp nhận
2. Giai đoạn 3 có làm PR độc lập triển khai xác minh trước không? [ ]
3. Điều chỉnh `docs/architecture.md` §2 / §13 có xử lý cùng lúc không? [ ]
4. Độ dài thời kỳ quan sát: [ ] 2 tuần · [ ] 4 tuần · [ ] Dài hơn

---

## Phụ lục A: Phương án cấp tiến đã đánh giá (xoá hoàn toàn Coordinator)

> Phương án bản thứ nhất. Hạ cấp thành tài liệu tham khảo do lùi khả năng đáp ứng, nghi ngờ khả thi kỹ thuật, mất góc nhìn toàn sách của Coordinator.

Cốt lõi phương án cấp tiến: Host gọi trực tiếp `SubAgentTool.Execute`, không qua Coordinator LLM.

**Vấn đề đã nhận diện**:

1. **Lùi khả năng đáp ứng**: `SubAgentTool.Execute` là gọi đồng bộ chặn, Steer người dùng phải đợi SubAgent hiện tại trả về mới xử lý được. Kiến trúc hiện tại `Inject` có thể ngắt ngay lập tức.
2. **Nghi ngờ khả thi kỹ thuật**:
   - Host gọi trực tiếp SubAgentTool vi phạm thông lệ sử dụng agentcore
   - Luồng sự kiện (`Subscribe` Event) có thể không bong đúng lên observer
   - Đường dẫn callback `ContextManagerFactory` / `OnMessage` của SubAgent chưa rõ
   - Cần sửa agentcore hoặc sửa lớn observer
3. **Mất góc nhìn toàn sách của Coordinator**: Mỗi SubAgent chạy run độc lập, không có "người gác LLM liên tục". Trong chạy dài, hiện tượng trôi phong cách, rạn nứt nhân vật thiếu một lớp bảo vệ ẩn.
4. **InterventionAgent đơn giản quá mức**: Phương án cấp tiến dùng enum (query/modify_setting/rewrite_chapters/adjust_style/noop) phân loại ý định người dùng, Steer thực tế có thể trải nhiều loại, ép schema sẽ phân loại sai.
5. **Khối lượng viết lại tài liệu kiến trúc lớn**: Lật đổ nguyên tắc cốt lõi §2, 30% nội dung tài liệu bị ảnh hưởng.
6. **FlowDriver sẽ lớn thành đối tượng tối cao**: Một vòng lặp nhét tất cả logic định tuyến, mỗi thêm kịch bản đều phải sửa, đồng cấu với v0.0.1 `handleSubAgentDone`.

Phương án Hybrid tránh được 4 vấn đề đầu, vấn đề 5 giảm còn điều chỉnh nhỏ, vấn đề 6 quản lý qua "hàm thuần + đơn vị kiểm thử".

---

## Phụ lục B: Chi tiết vị trí các điểm quyết định

| Điểm quyết định | Vị trí hiện tại | Vị trí kiến trúc mới | Loại |
|---|---|---|---|
| Chọn nhà quy hoạch | coordinator.md L26-29 | Coordinator LLM phán định (khi khởi động) | Phán định |
| Mở rộng đầu vào | coordinator.md L31 | Coordinator LLM phán định (khi khởi động) | Phán định |
| Vòng lặp bổ sung quy hoạch | coordinator.md L36-38 | Nhánh Host Router Phase=Premise/Outline (trả nil để LLM tự chủ hoặc FollowUp architect rõ ràng) | Hỗn hợp |
| Bước tiếp theo mỗi chương | coordinator.md L46-51 + reminder/flow | **Nhánh Host Router 2d** (FollowUp writer) | Định tuyến |
| Đánh giá cuối chuỗi | coordinator.md L78-82 | **Nhánh Host Router 2c** (FollowUp editor/architect) | Định tuyến |
| Phân nhánh verdict | coordinator.md L59-61 + công cụ save_review | Lớp công cụ đã mã hoá, Router chỉ đọc Flow | Định tuyến (đã hoàn thành) |
| Can thiệp người dùng | coordinator.md L67-70 | Coordinator LLM phán định (khi nhận tin Inject) | Phán định |
| Nhà quy hoạch báo lỗi phân công lại | coordinator.md L40 | Host Router phát hiện FoundationMissing không thay đổi, bộ đếm thử lại | Định tuyến |
| Tổng kết hoàn thành toàn sách | coordinator.md L63-65 + reminder/book_complete | Host Router phát hiện Phase=Complete → FollowUp "xuất tổng kết" | Định tuyến |

---

## Phụ lục C: Vị trí mã nguồn tham chiếu

- `assets/prompts/coordinator.md` — cần đơn giản hoá
- `internal/host/reminder/flow.go` / `queue_guard.go` / `book_complete.go` — cần xoá
- `internal/host/reminder/subagent_guards.go` — giữ lại
- `internal/host/reminder/stop_guard.go` — giữ lại + thêm kiểm tra "nhận chỉ thị Host phải thực thi"
- `internal/host/resume.go` — đơn giản hoá đáng kể
- `internal/host/observer.go` — đăng ký EventToolExecEnd mới kích hoạt Router
- `internal/host/flow/` — gói mới thêm
- `internal/tools/commit_chapter.go` L220-280 — CommitResult 17 trường đã đầy đủ
- `internal/tools/save_review.go` L76-116 — nâng cấp verdict và chuyển Flow đã mã hoá
- `internal/store/outline.go` `CheckArcBoundary` — API sự thật biên giới chuỗi
