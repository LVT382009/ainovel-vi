# ainovel-cli Kiến trúc Runtime

> Để LLM viết xong một cuốn tiểu thuyết trong một lần Run, Host chỉ làm khởi động / phục hồi / định tuyến / quan sát, quyền quyết định cố gắng để lại cho model.

---

## 1. Mục tiêu (theo thứ tự ưu tiên)

1. **Ổn định**: Một câu đầu vào, ổn định viết xong toàn bộ tiểu thuyết (200~500 chương). Không tự ngắt giữa chừng do vấn đề kiến trúc.
2. **Chất lượng có thể lặp**: prompt / tài liệu tham khảo / tiêu chí đánh giá / chiến lược ngữ cảnh có thể điều chỉnh độc lập, không liên lụy kiến trúc.
3. **Khả năng phục hồi**: Sau sập, mất mạng, hoặc tạm dừng có thể tiếp tục từ checkpoint gần nhất.
4. **Khả năng quan sát**: Tiến độ, sản phẩm, thời gian của mỗi chương mỗi bước có thể tra cứu.

"Ổn định" là tiền đề, "chất lượng" là tầng trên. Mỗi quyết định kiến trúc ưu tiên phục vụ tính ổn định.

---

## 2. Nguyên tắc cốt lõi

### 2.1 LLM điều khiển sáng tạo và phán quyết, Host điều khiển định tuyến quy trình

Không gian quyết định của agent chuyên ngành khép kín: sơ đồ quy trình cố định, nhánh hữu hạn, sự kiện dẫn dắt. Hai loại quyết định đi qua các phương tiện khác nhau:

- **Sáng tạo và phán quyết** (ngữ nghĩa/chất lượng/hiểu ý) → LLM. Khả năng phán quyết của Writer/Editor/Architect/Coordinator được hưởng lợi tuyến tính khi model nâng cấp
- **Định tuyến quy trình** (đọc sự kiện tra bảng) → Code. `flow.Router` hàm thuần + unit test, tỷ lệ lỗi tiệm cận 0

Host không trực tiếp gọi SubAgent, mà ở mỗi Coordinator TurnEnd do Flow Router tính toán lệnh, thông qua `coordinator.FollowUp("[Host ban lệnh]…")` ban lệnh.

### 2.2 Công cụ là giao diện duy nhất của tầng sự kiện

Tất cả tương tác với file system, Progress, Checkpoint đều do công cụ hoàn thành. **Công cụ ghi phải có bộ ba nguyên tử**: artifact ghi xuống đĩa + Progress tiến lên + Checkpoint bổ sung, hoàn thành trong khóa độc quyền. Chạy lại cùng công cụ thu được kết quả giống nhau hoặc bỏ qua trực tiếp (digest lũy đẳng).

### 2.3 Tầng quan sát chỉ quan sát

UI, chẩn đoán, event log đều là người tiêu dùng thụ động được chiếu từ event stream / artifact chỉ đọc. Đọc sự kiện, không tạo sự kiện, không ảnh hưởng control flow.

**`internal/diag` là subsystem khả năng quan sát duy nhất của engine** -- cơ sở hạ tầng hạng nhất, nhưng không phải là cốt lõi sản phẩm (cốt lõi là engine sáng tạo §6; diag mất vẫn viết tiểu thuyết được). Nó đọc gần như tất cả artifact + session + log + checkpoint, gánh hai trách nhiệm: ① **Chẩn đoán chất lượng sáng tạo** (quy tắc → Finding, báo cáo trên màn `/diag`); ② **Debug runtime + xuất khẩu làm nhạy** (xương hành vi bóc nội dung + tổng hợp vòng lặp → ghi đè `meta/diag-export.md`, cho người dùng dán vào issue; người bảo trì không có local output cũng có thể định vị vấn đề vòng lặp chết/ngắt).

**Kỷ luật người quan sát (không thể lỏng lẻo)**: diag có thể chẩn đoán, có thể đề xuất, nhưng **không bao giờ tự tay làm** -- không tự động sửa, không tiếp tục chạy, không đổi quy trình. Nó càng mạnh, càng có người muốn nó "sửa luôn cho", càng phải giữ vạch này, nếu không sẽ rơi vào hố đã xóa như idleResume / StallDetector (xem §10.5, §10.14). Cấu trúcđối ngoại (như `RuntimeCapture`) bảo trì như hợp đồng hạ tầng, đừng tùy ý đổi trường.

### 2.4 Tầng sự kiện phẳng

Chỉ có ba loại sự kiện:

- **Progress** -- chỉ mục tiến độ (viết đến chương mấy, danh sách cần viết lại)
- **Checkpoint** -- bản ghi đẩy cấp bước (plan / draft / commit / review / arc_summary)
- **Artifact** -- nội dung chương, dàn ý, nhân vật, tóm tắt và các sản phẩm khác

Không nhập WorkflowInstance / TaskInstance / Command / Dispatcher và các khái niệm trừu tượng tương tự.

### 2.5 Ba luật sắt

**Luật sắt một: Công cụ chỉ trả về sự kiện, không trả về lệnh điều phối**. `commit_chapter` trả về các trường cấu trúc như `arc_end_reached` / `next_skeleton_arc`; không kèm chuỗi lệnh loại `[Hệ thống]`. Trường `next_step` trong subagent là hướng dẫn nội tuyến của sự kiện ("tôi vừa lưu plan, bước tiếp theo là draft"), không tính vi phạm -- xem §6.4.

**Luật sắt hai: Định tuyến quy trình do Flow Router gánh**. `internal/host/flow/router.go` `Route(state) → *Instruction` là hàm thuần, sau khi đăng ký `EventToolExecEnd` thông qua `FollowUp` ban lệnh. Trả về nil nghĩa là "cảnh bản phán quyết, để LLM tự chủ". **Kênh lệnh không im lặng**: Khi Route liên tục tính ra cùng một lệnh (nghĩa là sau lần dispatch trước trạng thái không tiến triển), Dispatcher kèm sự kiện "lần thứ N ban lệnh" gửi lại thay vì im lặng nuốt -- "kết quả định tuyến lặp lại" là sự kiện chỉ Host có thể quan sát, im lặng sẽ khiến Coordinator rơi vào mâu thuẫn kép "không có lệnh thì không hành động / StopGuard không cho dừng". Không đặt ngưỡng, không ngắt mạch, cách thoát do LLM phán quyết.

**Luật sắt ba: Coordinator không thể vật lý end_turn, trừ khi Phase=Complete**. StopGuard chặn `end_turn` ở lớp agentcorechèn user message; liên tục 5 lần không chặn được thì nâng cấp terminate. Ba subagent (architect / writer / editor) có `CheckpointDeltaGuard` riêng.

---

## 3. Toàn cảnh kiến trúc

```
[Entry: TUI / headless]
        │ prompt / steer
[Hostvỏ mỏng]
   ├── observer        Sự kiện → Chiếu UI/log
   ├── flow.Dispatcher Đăng ký ToolExecEnd → Route(state) → FollowUp
   └── usage / Quản lý model
        │
[Coordinator (LLM, MaxTurns=100_000)]
   ├── Khởi động bản phán quyết architect_short / long
   ├── Nhận [Host ban lệnh] → sinh subagent tool_call
   └── Nhận [Can thiệp người dùng] → Tự chủ phán quyết
        │
[architect / writer / editor SubAgent (mỗi cái chạy độc lập + context + model)]
        │ Gọi công cụ
[Tools]  novel_context · read_chapter · plan_chapter · draft_chapter · edit_chapter
         check_consistency · commit_chapter · save_review · save_arc_summary
         save_volume_summary · save_foundation
        │ Bộ ba nguyên tử
[Store: File system (tmp + rename)]
   Progress · Checkpoints · Outline · Drafts · Summaries · Characters · World · Signals
```

| Lớp | Làm gì | Không làm gì |
|---|---|---|
| Entry | Hiển thị, nhận đầu vào | Quyết định nghiệp vụ |
| Host | Khởi động/phục hồi/can thiệp/chiếu sự kiện/Định tuyến Flow | Bypass Coordinator trực tiếp gọi SubAgent; ghi trạng thái |
| Coordinator | Thực thi lệnh Host, phán quyết Steer người dùng, khởi động chọn planner | Tự quyết định bước tiếp theo mỗi chương; ghi file |
| Agents | Suy nghĩ, viết, đánh giá | Đọc ghi trực tiếp Store |
| Tools | IO nguyên tử + checkpoint + lũy đẳng | Lệnh điều độ liên subagent |
| Store | Ghi xuống đĩa file system | Logic nghiệp vụ |

Phụ thuộc một chiều: `entry → host → agents → tools → store → domain`. `tools/` không tham chiếu `agents/host/`, `host/` không trực tiếp tham chiếu `tools/store/`. Module ngang độc lập: `errs/` có thể được bất kỳ lớp nào tham chiếu, `diag/` đăng ký event stream của host + chỉ đọc `store/`.

---

## 4. Mô hình dữ liệu

### 4.1 Progress (`internal/domain/runtime.go`)

```go
type Progress struct {
    NovelName         string
    Phase             Phase           // init / premise / outline / writing / complete
    CurrentChapter    int
    TotalChapters     int
    CompletedChapters []int
    TotalWordCount    int
    ChapterWordCounts map[int]int
    InProgressChapter int             // Chương đang viết
    Flow              FlowState       // writing / reviewing / rewriting / polishing / steering
    PendingRewrites   []int
    StrandHistory     []string        // Chuỗi dominant_strand
    HookHistory       []string        // Chuỗi hook_type
    CurrentVolume, CurrentArc int     // Phân tầng tiểu thuyết dài
    Layered           bool
}
```

Logic điều khiển chỉ đọc các trường sự kiện trên, không phụ thuộc bất kỳ "dấu thời gian cập nhật" nào -- thông tin thời gian do `OccurredAt` của checkpoint gánh.

### 4.2 Checkpoint (`internal/domain/checkpoint.go`)

```go
type Scope      struct { Kind ScopeKind; Chapter, Volume, Arc int }
type Checkpoint struct {
    Seq        int64       // Tự tăng đơn điệu
    Scope      Scope       // chapter / arc / volume / global
    Step       string      // plan / draft / commit / review / arc_summary / ...
    Artifact   string
    Digest     string
    OccurredAt time.Time
}
```

Lưu trữ: `meta/checkpoints.jsonl`, chỉ bổ sung. Ghi lặp cùng `Scope+Step+Digest` coi như lũy đẳng không sinh dòng mới.

### 4.3 Artifact và Signals

Artifact ở `store/outline.go` `drafts.go` `summaries.go` `characters.go` `world.go` -- mỗi loại sản phẩm đều có thể được checkpoint tham chiếu.

Signals: `PendingCommit` (phục hồi gián đoạn commit) / `PendingSteer` (can thiệp người dùng trong thời gian ngừng). Đọc khi khởi động/phục hồi, không đọc lúc chạy.

---

## 5. Quy ước công cụ

Công cụ là điểm tương tác duy nhất giữa tầng sự kiện và Agent.

### 5.1 Công cụ đọc

`novel_context(scope)` / `read_chapter(n)` -- Bất kỳ lúc nào cũng có thể gọi, không phụ thuộc trạng thái tiên quyết, dữ liệu trả về đủ để LLM độc lập ra quyết định.

### 5.2 Công cụ ghi (bộ ba nguyên tử)

Mỗi lần gọi thành công phải: artifact ghi xuống đĩa → Progress tiến lên → checkpointbổ sung. Ba bước hoàn thành trong khóađộc quyền.

| Công cụ | Artifact | Step |
|---|---|---|
| `plan_chapter` | drafts/chXX.plan.json | plan |
| `draft_chapter` | drafts/chXX.draft.md | draft |
| `edit_chapter` | drafts/chXX.draft.md | edit |
| `check_consistency` | Không (chỉ đọc, inline trả về) | consistency_check |
| `commit_chapter` | chapters/chXX.md + Progress | commit |
| `save_review` | reviews/chXX.json (global là chXX-global.json) | review |
| `save_arc_summary` | summaries/arc-vNNaNN.json | arc_summary |
| `save_volume_summary` | summaries/vol-vNN.json | volume_summary |
| `save_foundation` | foundation/*.json | premise / outline / layered_outline / characters / world_rules / expand_arc / append_volume / update_compass / complete_book |

`commit_chapter` gánh phat hiện hoàn thành arc/volume/toàn sách, trả về 19 trường sự kiện (`arc_end` / `needs_expansion` / `book_complete` v.v.; khi bật kiểm tra quy tắc cơ học thì kèm `rule_violations`). `save_review` gánh nâng cấp verdict (cửa cổng thẻ điểm, contract missed → rewrite). Những logic từng rải rác ở tầng policy nay được cố hóa trong công cụ.

`edit_chapter` là vỏ bộ mỏng của `agentcore.EditTool`, kiểm tra quyền sở hữu đảm bảo chương đã hoàn thành phải nằm trong `PendingRewrites` mới được chỉnh sửa.

### 5.3 Phân tầng lỗi

| Loại lỗi | Xử lý tại | Hành động |
|---|---|---|
| Network timeout / streaming EOF | Tools | Thử lại 3 lần |
| Provider 429/503 | litellm | Failover sang provider dự phòng |
| Xác thực / Model không tồn tại | Tools | Ném lên terminal |
| Thiếu artifact tiên quyết | Tools | Ném conflict lên, LLM gọi `novel_context` rồi thử lại |
| Tham số công cụ bất hợp lệ | Tools | Ném validation lên, LLM đổi tham số |
| MaxTurns cạn kiệt | agentcore | Kết thúc run, Host phát done |
| Tin nhắn LLM không tuân thủ (thinking-only stop v.v.) | agentcore (`llm/litellm.go` `convertMessages`) | nhập stack dự phòng + xuất stack lọc; Host không hay biết |
| Streaming phản hồi rỗng / suy nghĩ dài | litellm (`StreamIdleTimeout=5min`) | Watchdog kích hoạt thử lại |

### 5.4 Lũy đẳng

Mỗi công cụ ghi trước khi thực thi kiểm tra checkpoint: nếu `Step+Digest` của checkpoint mới nhất trong scope hiện tại giống lần này, trả về sản phẩm đã có trực tiếp. LLM có thể yên tâm thử lại, sẽ không sinh chương trùng lặp hoặc tiến độ lệch.

---

## 6. Lắp ráp Agent

> Một Prompt siêu lớn đơn nhất + một Agent chạy xong một cuốn sách về lý thuyết khả thi, nhưng ba việc sẽ chặn ổn định: **Bùng nổ ngữ cảnh** (200 chương dù nén mạnh cũng suy thoái), **Xung đột trách nhiệm** (lập kế hoạch chặt chẽ / viết tưởng tượng / đánh giá phê bình trong cùng một promptlẫn nhau làm nhạt), **Mất lợi ích dị cấu hình model** (lập kế hoạch dùng Opus, viết dùng Sonnet, đánh giá dùng Pro, chọn model độc lập cho tiểu thuyết dài là không gian tối ưu chi phí/chất lượng đáng kể). Topology đa agent do đó cần thiết.

### 6.1 Coordinator

Người điều khiển vòng lặp chính duy nhất. Lắp ráp tại `internal/agents/build.go`:

```go
agent := agentcore.NewAgent(
    agentcore.WithModel(coordinatorModel),
    agentcore.WithSystemPrompt(bundle.Prompts.Coordinator),
    agentcore.WithTools(subagentTool, contextTool),
    agentcore.WithMaxTurns(100_000),
    agentcore.WithToolsAreIdempotent(true),
    agentcore.WithMaxToolErrors(0),  // subagent không ngắt mạch
    agentcore.WithMaxRetries(subagentMaxRetries),
    agentcore.WithContextManager(...),
    agentcore.WithStopGuard(reminder.NewStopGuard(store, nil)),
    agentcore.WithToolGate(completePhaseGate(store)),  // phase=complete chặn cứng subagentphân phát
)
```

Trách nhiệm: Khởi động chọn planner → Vòng lặp bổ sung kế hoạch → Nhận `[Host ban lệnh]` lập tức sinh `subagent` tool_call tương ứng → Xử lý `[Can thiệp người dùng]` tự chủ phán quyết → Sau `book_complete=true` xuất tổng kết.

Không làm: Ghi file, trực tiếp đọc Progress (dùng novel_context), tự quyết bước tiếp theo khi lệnh Host đến.

> **Tại sao không xóa Coordinator để Host trực tiếp gọi subagent?** Có vẻ "sạch" hơn, nhưng sẽ mất bốn thứ: (1) Quyết định "bước tiếp theo làm gì" được giữ ở tầng LLM, model nâng cấp hưởng lợi trực tiếp; (2) Phán quyết mềm về verdict đánh giá (accept/polish/rewrite + phạm vi ảnh hưởng) chuyển ra khỏi Go code; (3) Đánh giá ảnh hưởng Steer người dùng giao cho model -- một câu "nhân vật phụ cần động cơ rõ hơn" nên viết lại mấy chương nào, Coordinator có thể phán xét, Host hardcode không được; (4) Nhánh ngoại lệ (writer phản hồi dàn ý, editor phát hiện lỗ hổng thế giới quan) do model tự xử lý, tránh viết Go state machine cho mỗi nhánh. **Xóa Coordinator đồng nghĩa cược từ "model càng mạnh" sang "Go code của tôi càng mạnh" -- đây không phải cược tốt**.

### 6.2 Topology subagent và dị cấu hình model

```
Coordinator (1 agent run, MaxTurns=100_000)
    ↓ subagent()
architect_short/long  ·  writer  ·  editor
    ↓ Gọi công cụ
Store (Phương tiện hợp tác, subagent không giao tiếp trực tiếp với nhau)
```

Đếm turn của subagent độc lập (agentcore nguyên sinh), không chiếm hạn ngạch 100_000 turn của Coordinator. Subagent giao tiếp thông qua artifact cấu trúc trong Store, Coordinator chỉ truyền "mô tả nhiệm vụ" không chuyển nội dung.

`bootstrap.ModelSet` hỗ trợ model cấp vai trò: coordinator/architect/writer/editor mỗi cái cấu hình độc lập + provider failover. Writer chạy Sonnet thay vì Opus có thể tiết kiệm chi phí một bậc số lượng trên tiểu thuyết dài 200 chương.

### 6.3 Ba loại mô hình hợp tác

Subagent không giao tiếp trực tiếp với nhau, tất cả thông tin chảy qua artifact cấu trúc trong Store. Ba loại mô hình phủ kín toàn bộ quy trình làm việc của hệ thống:

**Mô hình A · Bàn giao nối tiếp (thânchính)**: Coordinator → Architect lập kế hoạch → Writer chương 1..N → Editor đánh giá cuốichuỗi → Writer viết lại. Mô hình phổ biến nhất, Coordinator thông qua `novel_context` tra trạng thái hiện tại phán đoán bước tiếp theo gọi ai.

**Mô hình B · Phản hồi đánh giá (vòng kín)**: Writer trong draft phát hiện lệch dàn ý → Giá trị trả về của `commit_chapter` kèm trường `writer_feedback` → Coordinator thấy phản hồi phán đoán có nên nâng cấp thành gọi architect điều chỉnh dàn ý. Writer không trực tiếp gọi Architect, phản hồi thông qua trường cấu trúc gửi về Coordinator.

**Mô hình C · Mở rộng khung (lập kế hoạch cuộn)**: `commit_chapter` phát hiện chuỗi tiếp theo vẫn là khung → Trả về `arc_end_reached + next_skeleton_arc` → Flow Routerphân phát lệnh → Coordinator gọi architect_long mở rộng chương chi tiết chuỗi tiếp theo → Writer tiếp tục. Khả năng "lập kế hoạch cuộn" cho tiểu thuyết dài chính là do vòng kín này thực hiện.

### 6.4 Ràng buộc code quy trình subagent (không dựa vào nạng prompt)

> Quy trình writer ban đầu dựa vào ràng buộc "tuân thủ nghiêm ngặt thứ tự sau" trong `writer.md`. LLM thường vi phạm -- bỏ qua plan nhảy thẳng draft, sau commit vẫn nói thêm đoạn tiêu hao token, chỉ viết nội dung vào chat không ghi xuống đĩa. **Ràng buộc quy trình bằng prompt không ổn định**, mạnh yếu hoàn toàn phụ thuộc vào "mức độ nghe lời" hiện tại của model, model nâng cấp ngược lại có thể khiến nó "sáng tạo không tuân thủ".

Bốn lớp ràng buộc code (đồng thời có hiệu lực):

| Lớp | Vị tríđích đến | Tác dụng |
|---|---|---|
| `StopAfterTools` / `StopAfterToolResult` | `agents/build.go` SubAgentConfig | Công cụ quan trọng thành công thì end_turn thoát subagent run. Writer `commit_chapter` trúng thì dừng (`StopAfterTools`); Editor `save_arc_summary`/`save_volume_summary`, Architect kết thúcchuỗi/tập đi `StopAfterToolResult`. Editor `save_review` không dừng cứng -- nếu không sẽ bypass StopGuard chặt đứt run tóm tắt chuỗi, phần kết thúc giao cho `NewEditorStopGuard` |
| `CheckpointDeltaGuard` | `host/reminder/subagent_guards.go` | Lấy checkpoint baseline làm ranh giới, trước khi kết thúcvòng này phải thấy checkpoint mới của step tương ứng, nếu không từ chối `end_turn`; liên tục chặn 3 lần nâng cấp terminate (dự phòng vòng lặp chết của model yếu) |
| `next_step` nội tuyến công cụ | Trường giá trị trả về của từng công cụ | Mỗi sự kiện tự kèm "gợi ý bước tiếp theo". Ví dụ `plan_chapter` trả về `next_step: "Lập tức gọi draft_chapter..."`. LLM thấy sự kiện là biết bước tiếp theo, không cần quay lại system prompt tìm |
| Kiểm tra quyền sở hữu/tiên quyết trong công cụ | `edit_chapter` `commit_chapter` v.v. | Chặn vật lý tầng dữ liệu: `edit_chapter` từ chối sửa chương đã hoàn thành không nằm trong `PendingRewrites`; `commit_chapter` từ chối nộp trắng draft==thảo xong; `ConcurrencySafe=false` ngăn cạnh tranh đồng thời |

Trong kiến trúc mới writer.md chỉ gánh: Hướng dẫn chất lượng viết, mô hình nhận thức tiếp tục chạy sau điểm ngắt, giải mã contract chương. **Không làm điều phối quy trình** -- khi LLM nhảy bước prompt không cứu trường, code sẽ. architect / editor cũng có bốn lớp ràng buộc tương tự trong công cụ/Guard riêng.

> Về luật sắt một: `next_step` là sự kiện nội tuyến của công cụ ("tôi vừa lưu plan"), không phảiđiều phối quy trình chènxuyêngọi bởi Host. Điều phối xuyên subagent ở tầng Coordinator vẫn nghiêm ngặt đi qua Flow Router → FollowUp.

### 6.5 Phụ thuộc agentcore

`../agentcore` là thư viện Agent chung thuộc dự án này (go.work liên kết). Tất cả nguyên ngữ mà kiến trúc mới sử dụng đều đã tồn tại: `Prompt` / `Inject` / `FollowUp` / `Subscribe` / `WithMaxTurns` / `WithStopGuard` / `WithToolGate` / `SubAgentConfig` / `WithContextManager`.

**Ranh giới sửa đổi**:

- Có thể vào agentcore: Strategies ContextManager mới, adapter provider mới, loại sự kiện mới, pattern chèn tin nhắn chung
- Không vào agentcore: Mô hình nghiệp vụ như Progress/Checkpoint/Scope, công cụ nghiệp vụ như novel_context/commit_chapter, quy tắc nghiệp vụ như phat hiện kết thúcchuỗi/cửa cổng đánh giá

Tiêu chuẩn phán đoán: Giả sử agentcore tương lai được sử dụng bởi coding agent / agent dịch vụ khách hàng, năng lực mới thêm chỉ có ý nghĩa trong kịch bản đó mới cho phép vào. **Cấm viết bản vá bù ở tầng ứng dụng** (proxy, wrapper, monkey patch) -- thiếu năng lực thì trực tiếp đi sửa agentcore.

**Năng lực cố ý không dùng** (tránh sử dụng sai):

- `Agent.TaskRuntime() / Tasks() / StopTask()` -- Quản lý tác vụ nền tích hợp của agentcore (fire-and-forget background subagent). Trong kiến trúc mới tất cả gọi subagent đều là foreground đồng bộ, **không sử dụng**
- `Agent.FollowUp(msg)` -- **Người sử dụng hợp pháp duy nhất là `flow.Dispatcher`**, dùng để ban `[Host ban lệnh]`. Các phương thức công khai khác của Host cấm gọi. Steer người dùng đi `Inject` (giữ khả năng ngắt ngay lập tức), Resume đi `Prompt` khởi chạy run mới
- `Agent.Steer(msg)` -- Giao diện steering cũ, kiến trúc mới nhất luậtdùng `Inject`
- `WithPermission*` -- Cơ chế duyệt quyền (người dùng approve thao tác nguy hiểm), ứng dụng tiểu thuyết không có thao tác nguy hiểm, **không sử dụng**

**Strategy hook đã bật**: `WithToolGate` -- Cách dùng duy nhất là khi `phase=complete` chặn cứng phân phát `subagent` (`agents/build.go` `completePhaseGate`). Sau khi hoàn thành nếu người dùng yêu cầu tiếp tục viết/viết lại, Coordinator LLM vẫn có thể tự phân phát subagent, và Writer viết chương vượt giới sẽ bị `commit_chapter` từ chối, `CheckpointDeltaGuard` lại không cho qua `end_turn` → Vòng lặp chết. Flow Router khi complete trả về nil chỉ chặn Host tự động phân phát, không chặn LLM chủ động phân phát, nên Gate bổ một lớp bảo vệ trạng thái cuối tại điểm yết hầu. Nó là bù đắp quy trình dùng hẹp, **không phải là xét duyệt luồng loại `WithPermission*`**, đừng nhầm lẫn hai thứ.

---

## 7. Tầng Host

### 7.1 Cấu trúc

```go
type Host struct {
    cfg               bootstrap.Config
    bundle            assets.Bundle
    store             *store.Store
    models            *bootstrap.ModelSet
    coordinator       *agentcore.Agent
    coordinatorCtxMgr *corecontext.ContextEngine  // Liên động cửa sổ ngữ cảnh khi đổi model
    askUser           *tools.AskUserTool
    writerRestore     *ctxpack.WriterRestorePack

    observer     *observer
    router       *flow.Dispatcher  // Đăng ký + Route + FollowUp
    routerDetach func()
    usage        *UsageTracker
    usageCancel  context.CancelFunc
    budget       *BudgetSentinel   // Component chính sách Host: Thực thi khai báo ngân sách người dùng (tương đương thay người Abort), đăng ký trước Dispatcher
    notifier     *notify.Notifier  // Tầng quan sát: Bản sao ngoại sân của ba loại cảnh báo run_end/repeat/budget, không bao giờ can thiệp control flow

    events, streamCh, done chan ...

    mu        sync.Mutex
    lifecycle lifecycle  // idle / running / paused / completed
    closeOnce sync.Once
}
```

### 7.2 APIcông khai

**Vòng đời** (Run entry point của Coordinator): `Start` / `StartPrepared` / `Resume` / `Continue` / `Steer` / `Abort` / `Close`

**Kênh quan sát**: `Events` / `Stream` / `Done` (Xả streamđi sentinel trong streamCh)

**Tổng hợp UI**: `Snapshot()` -- TUI một lần kéo toàn bộ dữ liệu hiển thị

**Cấu hình/Mở rộng**: Quản lý model (`SwitchModel`), nhập khẩu tiểu thuyết ngoài reverse (`ImportFrom`), đối thoại sáng tạo chung (`CoCreateStream`), phát lại sự kiện (`ReplayQueue`), hồ sơmô phỏng viết (`Simulate`/`ImportSimulationProfile`), xuất khẩu (`Export`)

Không có phương pháp điềuđiều phối nghiệp vụ như `decideNext` `retryActiveTask`. Flow Router là tổ hợp mỏng của hàm thuần + FollowUp, không giữ trạng thái ẩn như "nhiệm vụ đang thử lại".

### 7.3 Hình thái `waitDone`

```go
func (h *Host) waitDone() {
    h.coordinator.WaitForIdle()
    h.observer.finalize()

    if Phase == Complete { lifecycle=completed; Phát sự kiện "Sáng tạo hoàn thành" }
    else if running        { lifecycle=idle;     Phát sự kiện "Coordinator dừng (đã hoàn thành N chương)" }

    select { case h.done <- struct{}{}: default: }
}
```

Ba việc: Đợi idle → Chuyển lifecycle → Phát sự kiện trạng thái cuối + Gửi tín hiệu done. **Cấm `Inject` / `FollowUp` / `Prompt` xuất hiện trong thân hàm**. Sau khi LLM chạy xong một Run, toàn bộ Host vào trạng thái cuối.

Để hoạt động lại chỉ có hai cách: Người dùng chủ động `Continue`/`Start`, hoặc khởi động lạitiến trình đi `Resume`.

> Bài học lịch sử: Từng thêm bản vá `idleResumeCount` tự động khởi động lại Run trong hàm này. Trong lần kích hoạt thực tế duy nhất trong chạy dài mimo, 100% không cứu trường, ngược lại che giấu nguyên nhân thật "tin nhắn thinking-only stop vào lịch sử" ở tầng agentcore. **"Khởi động lại phòng thủ" ở tầng Host luôn là sửa sai lệch**. Chi tiết xem `feedback_no_host_resilience.md` và §5 điều 5.

---

## 8. Khởi động và Phục hồi

### 8.1 Tạo mới

```
User: "Một câu yêu cầu"
  → Host.Start
    → store.Progress.Init / store.Checkpoints.Reset
    → coordinator.Prompt(userPrompt) + flow.Dispatcher.Enable + Dispatch
    → Coordinator long loop: Lập kế hoạch → Viết 1..N → Đánh giá → done
```

### 8.2 Phục hồi (Sau sập khởi động lại)

```
Khởi động tiến trình
  → Đọc Progress + Checkpoint gần nhất + PendingCommit + PendingSteer
  → buildResumePrompt → Thông báo ngắn (không phải lệnh cấp bước)
  → coordinator.Prompt(resumePrompt) + Dispatcher.Enable + Dispatch
  → Coordinator tiếp tục theo lệnh Host
```

Resume dùng `Prompt` khởi chạy Run mới (đếm turn reset, context sạch), không phải `FollowUp`. Bước tiếp theo cụ thể do Flow Router sau TurnEnd đầu tiên từ tầng sự kiện phái sinh.

### 8.3 Can thiệp người dùng

| Lối vào | Tiền tố | Ngữ nghĩa | Triển khai |
|---|---|---|---|
| `Steer(text)` | `[Can thiệp người dùng]` | Sửa đổi/Truy vấn, cần Coordinator phán quyết | Đang chạy đi `Inject`; Ngừng máy ghi PendingSteer vào `meta/run.json` |
| `Continue(text)` | `[Can thiệp người dùng]` | Viết tiếp, đánh thức sau ngừng máy | Đang chạy đi `FollowUp`; Ngừng máy đi `Inject` tự động phục hồi run |

Hai lối vào thống nhất qua helper `interventionMsg` thêm tiền tố `[Can thiệp người dùng]` -- nó là điểm neo phân loại can thiệp của `coordinator.md`; từng Continue gửi văn bản trần sẽ bỏ qua phân loại, bị gửi nhầm cho writer sửa chương đã viết (đã sửa).

Ngữ nghĩa `Inject`: Chèn vào đầu hàng đợi run hiện tại khi đang chạy; Tự động phục hồi run và chèn khi rảnh; Xếp hàng chờ phục hồi khi tạm dừng.

**Tầng bền vững của can thiệp dài hạn**: Trong phân loại can thiệp "yêu cầu dài hạn chỉ ảnh hưởng viết hậu tiếp" (loại phong cách/định hướng) do Coordinator gọi `save_directive` ghi xuống `meta/user_directives.json` (tối đa 20 mục, thêm loại bỏ trùng lặp / remove theo số thứ tự), `novel_context` chèn vào `working_memory.user_directives` -- tất cả subagent tự động thấy mỗi chương, có hiệu lực xuyên nén, xuyên khởi động lại, không phụ thuộc trí nhớ đối thoại và chuyển truyền chỉ thị của Coordinator. Ba loại can thiệp còn lại xuất đường vốn đi store (số trang→compass/outline, thiết định→foundation, sửa chương cũ→PendingRewrites). Đi theo phong bì không đi system prompt: Bảo vệ writer xuyên chương system tiền tố cache.

Mỗi lệnh khi ghi xuống đĩa kèm **ảnh chụp tiến độ tại thời điểm ban lệnh** (at_chapter / at_total_chapters): Lệnh có hiệu lực từ at_chapter trở đi (editor khôngtruy ngược chương cũ);trong trường hợp lệnh tương đối ("thêm 10 chương") bị lưu nhầm thành yêu cầu dài hạn, bên đọc có thể dựa ảnh chép phán đoán đã thỏa mãn chứ không thực thi lặp lại. Lối ra chính đạo của lệnh loại hành động vẫn là dịch lúc ghi của định tuyến tương ứng (architect/editor → trạng thái tuyệt đối của dàn ý/compass/PendingRewrites), ảnh chép là bảo hiểm khi phân loại sai.

---

## 9. Cấu trúc thư mục

```
internal/
  domain/         Dữ liệu thuần: Phase / FlowState / Progress / Checkpoint / Scope / Story / Plan /
                  Review / StateChange / Quy tắc chuyển di Phase-Flow
  store/          Lưu trữ bền vững file system (tmp+rename + bộ ba): progress / checkpoints / outline /
                  drafts / summaries / characters / world / signals / run_meta / runtime / session
  tools/          11 công cụ Agent, công cụ ghi toàn bộ bộ ba nguyên tử + digest lũy đẳng + ConcurrencySafe=false
                  + premise_structure (dùng nội bộ save_foundation) + ask_user
  agents/         build.go lắp ráp Coordinator + ba subagent; ctxpack/ Chiến lược nén ngữ cảnh Writer
  host/           host.go + resume.go + observer.go + events.go + usage.go + usage_replay.go
                  + stream_extract.go + cocreate.go
    flow/         router.go (hàm thuần 11 nhánh) + state.go + dispatcher.go + router_test.go
    reminder/     stop_guard.go (Coordinator) + subagent_guards.go (CheckpointDeltaGuard ×3)
    imp/          Nhập khẩu tiểu thuyết ngoài reverse: split → foundation → Phân tích từng chương
    exp/          Xuất khẩu chương đã hoàn thành: Gộp chương → TXT / EPUB 3,_DRIVE hậu tố path; Chỉ đọc thuần, không phụ thuộc LLM
  entry/          tui (Bubble Tea) / headless / startup
  bootstrap/      config + ModelSet + provider failover + setup hướng dẫn
  models/         Đăng ký model công cộng như OpenRouter + Làm mới giá (24h cache đĩa)
  errs/           Phân tầng lỗi
  diag/           Module chẩn đoán chỉ đọc đăng ký event stream của host
  utils/          Di thừa kiến trúc cũ (ít công cụ phân tích, code mới thêm không nên phụ thuộc)

assets/
  prompts/        coordinator (~55 dòng) / architect-short|long / writer / editor / import-* / simulation-*
  references/     Kỹ năng viết + Mẫu thể loại + Lập kế hoạch tiểu thuyết dài v.v.
  styles/         Mặc định/Kỳ ảo/Tình cảm/Trinh thám

../agentcore     Framework Agent chung (go.work thư mục anh em, có thể thêm năng lực chung, không thêm nghiệp vụ)
../litellm       LLM Gateway
```

### 9.1 Cột mốc tiến hóa

| Thời gian | Tái cấu trúc | Hiệu quả thuần |
|---|---|---|
| 2026-04-10 | `internal/orchestrator/` (6342 dòng) → `host/` + `agents/` | Lõi runtime -74% |
| 2026-04-20 | Hybrid Coordinator: Tạo mới `host/flow/`, `reminder/` giảm béo, `coordinator.md` 88 dòng → 45 dòng | Tỷ lệ lỗi định tuyến tiệm cận 0 |
| 2026-05-02 | agentcore `WithMaxToolErrors(0)` + `isReasoningOnlyStopAssistant`; `StreamIdleTimeout=5min`; Xóa bản vá tiếp tục chạy `idleResumeCount` | mimo / Stream suy nghĩ chậm chạy thông |
| 2026-06-05 | Vòng kín lập kế hoạch cuộn (`expand_arc`/`append_volume`) + `/import` reverse phân tầng tiếp tục viết + Can thiệp số trang người dùng | 200+ chương lần đầu chạy thông |

Thực đo: hy3-preview free 12 chương / 73 phút, mimo-v2.5-pro 10 chương / 8.4 vạn chữ (trung bình 8400/chương), đều một lần chạy xong; tiểu thuyết dài gpt-5.4 "Phàm Cốt" 235 chương / 127 vạn chữ / trung bình 5407/chương, vòng kín lập kế hoạch cuộn chạy thông.

---

## 10. Những việc rõ ràng không làm

Vi phạm đồng nghĩa với lệch khỏi kiến trúc.

1. **Không sử dụng khái niệm Task / Job / WorkItem**. "Nhiệm vụ hiện tại" hiển thị trên UI là chiếu event stream, không phải sự kiện.
2. **Không sử dụng Dispatcher / Scheduler / Ready Evaluator**. Quyền quyết định nằm ở Coordinator LLM và tầng công cụ.
3. **Không làm cơ chế "tiếp tục chạy khi rảnh" loại `idle_dispatch`**. Coordinator Run kết thúc = Host phát done.
4. **Không tại Host bypass Coordinator trực tiếp gọi SubAgent**. Flow Router thông qua `coordinator.FollowUp` để Coordinator sinh tool_call. Resume dùng `Prompt` khởi chạy Run mới.
5. **Không tại Host thêm bản vá tiếp tục chạy tự động cho LLM dừng bất thường**. Run kết thúc = Host vào trạng thái cuối. `idleResumeCount` từng tồn tại đã bị xóa (chi tiết xem §7.3, `feedback_no_host_resilience.md`).
6. **Không dựa vào "tool exec end" suy đoán nhiệm vụ hoàn thành**. Bằng chứng hoàn thành duy nhất là checkpoint được ghi.
7. **Không làm mô hình bốn lớp WorkflowInstance / TaskInstance / Command + Apply**. Tầng sự kiện chỉ có ba loại Progress + Checkpoint + Artifact.
8. **Không hỗ trợ task song song**. Coordinator Run hoạt động đơn, đẩy một cuốn sách nối tiếp. Nhiều tiểu thuyết dùng nhiều tiến trình.
9. **Không tại tầng công cụ gọi LLM** (ngoại trừ công cụ Agent tự thân). IO thuần + Kiểm tra + Lũy đẳng.
10. **Không để UI trực tiếp đọc Store**. Chỉ có thể đăng ký sự kiện hoặc đọc `Snapshot()` của Host.
11. **Không dùng file tín hiệu làm IPC**. Host trực tiếp đọc Progress + Checkpoint + dàn ý phân tầng, `flow.Route` từ sự kiện phái sinh lệnh là định tuyến chuyên ngành hợp lý.
12. **Không viết state machine Flow ở Host đầu**. Nhãn Flow chỉ do công cụ cập nhật, Router chỉ đọc không ghi.
13. **Không viết hardcode bù cho "ảo giác LLM"**. Tối ưu prompt, cải thiện cấu trúc giá trị trả về công cụ, để `novel_context` trình bày sự kiện rõ ràng hơn -- chứ không phải Host ép đổi quy trình.
14. **Không để diag / tầng quan sát can thiệp control flow**. Chẩn đoán chỉ đọc, chỉ sinh Finding và xuất khẩu làm nhạy; Tự động sửa /tiếp tục chạy / đổi quy trình nhất luật không làm (xem §2.3 Kỷ luật người quan sát).
15. **Ngân sách và cảnh báo không vào tầng Route/công cụ, cảnh báo không vào control flow**. `BudgetSentinel` là component chính sách Host (thực thi Abort người dùng ký trước, không đánh giá hành vi model); `notify` là quan sát thuần (không thử lại, không đổi phân phát, không dừng máy). `flow.Route` giữ hàm thuần, không hay biết cả hai.

---

## 11. Chiến lược xác minh

### 11.1 Kịch bản ổn định

- **A Chạy dài**: 80~200 chương một lần chạy xong, Phase=complete. Cho phép provider failover, công cụ transient thử lại; Cấm Host tiếp tục chạy hoặc Coordinator nhiều lần Run.
- **B Phục hồi sập**: Sau draft chương N / Trước commit kill tiến trình → Resume → Tiếp tục từ consistency_check, không viết lại draft đã ghi xuống. `checkpoints.jsonl` không có step trùng lặp.
- **C Provider rung động**: Mô phỏng 503 gián đoạn → litellm failover; Vòng lặp chính LLM không hay biết.
- **D Can thiệp người dùng**: Steer lúc chạy → Coordinator xử lý turn tiếp theo; Steer sau ngừng máy → Lần Resume sau promptbao gồm.

### 11.2 Tuân thủ (có thể viết thành linter / test)

- `internal/host/` không cho phép `import "internal/scheduler"` loại gói điều độ
- Số lượng API vòng đời của `host.go` ổn định; Phương thức công khai mới thêm chỉ có thể là loại "lối vào mở rộng" (sáng tạo chung/nhập khẩu/quản lý model)
- Thân hàm `waitDone` không cho phép `coordinator.Inject` / `FollowUp` / `Prompt`
- Code liên quan `recovery` chỉ có thể xuất hiện tại `host/resume.go`
- `flow.Route` phải là hàm thuần: Cấm đọc Store / bất kỳ IO

### 11.3 Lặp lại chất lượng

Sửa `writer.md` lập tức tạo sự thay đổi phong cách; Thêm chiều đánh giá editor mới tương thích về sau (save_review nhận JSON cấu trúc). Thêm một tài liệu tham khảo md mới cần ba điểm kết nối (`tools.References` trường + `loadReferences` của `assets/load.go` + chèn `writerReferences`/`architectReferences` của `novel_context.go`), không phải đặt vào thư mục là tự động tải -- `References` là ánh xạ trường hiển thị, thuận tiện cắt xén theo vai trò/chương.

**Thống kê phong cách cấp toàn sách (`internal/stylestat`)**: Cửa sổ đánh giá trong chuỗi đối với "tic câu mẫu trung bình mấy chục lần mỗi chương, hình thái cuối chương đồng cấu, lặp lại từng chữ xuyên chương" loại cố hóa cấp toàn sách này tự nhiên mù -- mỗi chương xem mỗi nơi đều bình thường. Đường dẫn chương của `novel_context` chạy thống kê xác định trên tất cả chương đã hoàn thành (lớp mẫu câu mẫu / cụm từ tần suất cao cửa sổ gần / câu lặp xuyên chương / hình thái cuối chương / định dạng tiêu đề hỗn dụng),chèn vào `episodic_memory.style_stats`: Editor phán quyết theo số ở chiều aesthetic, Writer dựa đó tự tránh. **Thống kê thuộc code, phán quyết thuộc LLM** -- Ngưỡng không ghi cố trong code, số liệu có thành bệnh hay không do model phán đoán theo thể loại. Song song với đó, đáy sản phẩm `rules.Lint` (cặn markdown / đoạn phi tiếng Trung) luôn thực thi trong commit_chapter, chỉ trả về sự kiện.

---

## 12. Tổng kết

> **Để LLM viết xong một cuốn tiểu thuyết trong một lần Run, Host chỉ làm khởi động / phục hồi / định tuyến / quan sát, ghi chép sự kiện do công cụ nguyên tử ghi xuống, quyền quyết định tận mức để lại cho model.**

Không có workflow engine, không có task queue, không có dispatcher, không có scheduler. Chỉ có:

- Một Coordinator 100_000 turn
- Ba loại subagent chức năng (context và model độc lập)
- 11 công cụ nguyên tử
- Một file checkpoint jsonl
- Vỏ ngoài Host ~860 dòng
- Hàm thuần Flow Router ~150 dòng (11 nhánh + unit test)

Mỗi dòng code nghiệp vụ của Host đều là cược đối trọng với model nâng cấp. **Host tối thiểu, Prompt béo nhất (tầng chất lượng), Công cụ mạnh nhất** để kiến trúc mỗi năm tự động trở nên tốt hơn -- Quyết định Coordinator chính xác hơn, Writer viết tốt hơn, Editor đánh giá chính xác hơn, Architect lập kế hoạch tinh tế hơn, toàn bộ là lợi ích trực tiếp đổi model mà kiến trúc không hay biết.

Ngược lại, hardcode trong Host những quy tắc như "lần review trước nói cần viết lại chương 3, 5" hoặc "liên tục 3 lần không tiến triển thì dừng máy", model nâng cấp sẽ biến chúng thành **tác dụng ngược**: Phán xét nên do LLM làm trở nên dư thừa, Logic bảo vệ trở thành giả báo. **Tệ nhất là không ai dám xóa -- Xóa đi đồng nghĩa với "tin tưởng model", gánh nặng tâm lý còn khó dọn hơn code**. Loại code này để lại càng nhiều, chi phí tái cấu trúc tương lai càng cao.

**Khả năng mở rộng đến từ đúng điểm mở rộng**: Đổi phong cách → Đổi prompt; Chiều đánh giá mới → Đổi prompt; Thể loại mới → Thêm tài liệu tham khảo; Loại subagent mới → Thêm một dòng SubAgentConfig; Nhiều tiểu thuyết song song → Nhiều tiến trình.

Kỷ luật duy nhất: **Khi có người muốn "để Host thông minh hơn một chút", trước hết hãy hỏi "tại sao không để LLM thông minh hơn một chút"**. Câu hỏi này nếu không trả lời được lý do "Host bắt buộc", thì đừng thêm code vào Host.
