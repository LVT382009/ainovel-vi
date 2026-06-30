export const meta = {
  name: 'ainovel-vi-translate-v4b',
  description: 'Translate CJK chars in Go comments/strings to Vietnamese — middle files (batch B)',
  phases: [
    { title: 'Translate-B', detail: 'Sequential per-file CJK→VN translation (middle batch)' },
  ]
}

const P = 'D:\\\\ainovel-vi'

const RULES = [
  'CRITICAL RULES (stall = death):',
  '1. NEVER run go build / go test / cargo build — NEVER',
  '2. Read files in CHUNKS of 60 lines max (offset + limit)',
  '3. Use Edit tool IMMEDIATELY after reading each chunk',
  '4. NEVER use Write for existing .go files — Edit only',
  '5. Use LF line endings only — never CRLF',
  '6. ONLY translate: (a) // comments and (b) Go string literals "..."',
  '7. NEVER change: function names, variable names, type names, struct fields, import paths, package names, or ANY code logic',
  '8. Chinese punctuation: 。→. ：→: 、→, （）→() 【】→[] 《》→',
  '9. Keep proper spacing between Vietnamese words — CJK removal causes wordrun like "wordword"',
  '10. SMART QUOTES ARE FATAL: never use "" (U+201C/U+201D) or \'\' (U+2018/U+2019) in Go strings — use straight quotes "" and \'\' only',
  '11. Skip splitter.go entirely — it has intentional CJK regex (cnNum)',
  '12. Do NOT add or remove lines — only replace CJK text within existing lines',
  '13. Do NOT touch import paths — module is github.com/voocel/ainovel-cli',
].join('\\n')

const GLOSS = 'CJK→VN glossary: 伏笔→tiềm ẩn 角色→nhân vật 状态→trạng thái 关系→quan hệ 章节→chương 卷→tập 弧→chuỗi 大纲→đại cương 摘要→tóm tắt 工具→công cụ 日志→nhật ký 优先级→ưu tiên 基础→cơ bản 完备→đầy đủ 缺少→thiếu 记录→ghi 返回→trả về 检查→kiểm tra 提交→nộp 模型→model 协调→điều phối 信号→tín hiệu 事件→sự kiện 配置→cấu hình 提示→gợi ý 审核→xem xét 描述→mô tả 场景→cảnh 对话→hội thoại 结构→cấu trúc 数据→dữ liệu 文件→tệp 目录→thư mục 路径→đường dẫn 输入→nhập 输出→xuất 处理→xử lý 执行→thực thi 函数→hàm 方法→phương thức 变量→biến 类型→kiểu 参数→tham số 结果→kết quả 错误→lỗi 完成→hoàn thành 开始→bắt đầu 结束→kết thúc 当前→hiện tại 需要→cần 必须→phải 默认→mặc định 包含→chứa 匹配→khớp 删除→xóa 更新→cập nhật 创建→tạo 读取→đọc 写入→ghi 保存→lưu 发送→gửi 接收→nhận 启动→khởi động 停止→dừng 超时→hết giờ 重试→thử lại 并发→đồng thời 互斥→độc quyền 等待→chờ 安全→an toàn 权限→quyền 认证→xác thực 加密→mã hóa 漂移→trôi dạt 对冲→đối trọng 映射→ánh xạ 过滤→lọc 同步→đồng bộ 异步→bất đồng bộ 阻塞→chặn 归约→rút gọn 迭代→lặp lại 并行→song song 被→được 将→sẽ 已→đã 未→chưa 不→không 无→không có 的→(possessive, remove or use của) 从→từ 与→với 中→trong 后→sau 前→trước 异→khác 终→kết thúc 故→nên 尽量→tận mức 混用→hỗn dụng'

function t(relPath) {
  const fullPath = P + '\\\\' + relPath.split('/').join('\\\\')
  return 'Translate ALL Chinese (CJK) text to Vietnamese in ' + fullPath + '. ' + RULES + ' GLOSSARY: ' + GLOSS + ' Read file in 60-line chunks. For EACH chunk with CJK: identify Chinese chars, translate to Vietnamese using glossary, apply via Edit tool. Continue until entire file done. Skip if no CJK found.'
}

phase('Translate-B')

// Middle batch: files 30-60 from the main list
const files = [
  'internal/host/flow/state.go',
  'internal/host/cocreate_stage.go',
  'internal/tools/draft_chapter.go',
  'internal/agents/context_manager.go',
  'internal/host/imp/analyzer.go',
  'internal/diag/rules_quality.go',
  'internal/host/imp/runner.go',
  'internal/host/imp/foundation.go',
  'internal/host/imp/envelope.go',
  'internal/store/store.go',
  'internal/host/imp/types.go',
  'internal/host/observer_test.go',
  'internal/tools/save_review.go',
  'internal/tools/plan_chapter.go',
  'internal/tools/chapter_guard.go',
  'internal/diag/planner.go',
  'internal/diag/rules_flow.go',
  'internal/diag/rules_context.go',
  'internal/diag/rules_planning.go',
  'internal/tools/check_consistency.go',
  'internal/store/signals.go',
  'internal/rules/checker.go',
  'internal/diag/snapshot.go',
  'internal/entry/tui/layout.go',
  'internal/host/exp/exporter.go',
  'internal/domain/chapter.go',
  'internal/domain/story.go',
  'internal/store/summaries.go',
  'internal/tools/save_arc_summary.go',
  'internal/agents/ctxpack/builder.go',
  'internal/host/resume.go',
  'internal/host/exp/epub.go',
  'internal/host/exp/txt.go',
  'internal/host/imp/analyzer_test.go',
  'internal/host/imp/foundation_test.go',
  'internal/host/reminder/stop_guard.go',
  'internal/store/checkpoints.go',
  'internal/store/characters.go',
  'internal/entry/startup/cocreate.go',
  'internal/entry/tui/commands.go',
  'internal/entry/tui/report.go',
  'internal/entry/tui/theme.go',
  'internal/diag/types.go',
  'internal/tools/edit_chapter.go',
  'internal/tools/read_chapter.go',
  'internal/host/exp/types.go',
  'internal/store/outline.go',
]

let processed = 0
for (const f of files) {
  if (f.includes('splitter.go') && !f.includes('splitter_test.go')) continue
  const label = f.split('/').pop().replace('.go','')
  await agent(t(f), {label: 'b-' + label})
  processed++
  log('Batch B: ' + processed + '/' + files.length + ' — ' + f)
}

return { filesProcessed: processed }
