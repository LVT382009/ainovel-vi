export const meta = {
  name: 'ainovel-vi-translate-v5',
  description: 'Translate remaining ~30K CJK in Go files to Vietnamese, parallel batches',
  phases: [
    { title: 'Phase1-Big', detail: '14 files >500 CJK chars' },
    { title: 'Phase2-Med-A', detail: 'files 100-500 CJK, batch A' },
    { title: 'Phase2-Med-B', detail: 'files 100-500 CJK, batch B' },
    { title: 'Phase3-Small', detail: 'files <=100 CJK chars' },
    { title: 'Verify', detail: 'build + CJK scan' },
  ]
}

const P = 'D:\\\\ainovel-vi'

const RULES = 'CRITICAL: ONLY translate // comments and Go string literals. NEVER change function/variable/type names, import paths, struct fields, or code logic. Read in 60-line chunks. Use Edit tool only. LF line endings. Skip splitter.go. Smart quotes ""->FATAL use straight. Chinese punct: 。→. ：→: 、→, （）→()'

const GLOSS = '伏笔→tiềm ẩn 角色→nhân vật 状态→trạng thái 关系→quan hệ 章节→chương 卷→tập 弧→chuỗi 大纲→đại cương 摘要→tóm tắt 工具→công cụ 日志→nhật ký 优先级→ưu tiên 基础→cơ bản 完备→đầy đủ 缺少→thiếu 记录→ghi 返回→trả về 检查→kiểm tra 提交→nộp 模型→model 协调→điều phối 信号→tín hiệu 事件→sự kiện 配置→cấu hình 提示→gợi ý 审核→xem xét 描述→mô tả 场景→cảnh 对话→hội thoại 结构→cấu trúc 数据→dữ liệu 文件→tệp 目录→thư mục 参数→tham số 错误→lỗi 完成→hoàn thành 必须→phải 默认→mặc định 匹配→khớp 删除→xóa 更新→cập nhật 创建→tạo 读取→đọc 写入→ghi 保存→lưu 发送→gửi 接收→nhận 启动→khởi động 停止→dừng 超时→hết giờ 重试→thử lại 并发→đồng thời 互斥→độc quyền 等待→chờ 安全→an toàn 权限→quyền 认证→xác thực 加密→mã hóa 漂移→trôi dạt 映射→ánh xạ 过滤→lọc 同步→đồng bộ 异步→bất đồng bộ 阻塞→chặn 迭代→lặp lại 并行→song song 被→được 将→sẽ 已→đ đã 未→chưa 不→không 无→không có 从→từ 与→với 中→trong 后→sau 前→trước 终→kết thúc 故→nên 尽量→tận mức 混用→hỗn dụng'

function p(rel) { return P + '\\\\' + rel.split('/').join('\\\\') }

function t(rel) {
  return 'Translate ALL Chinese (CJK) to Vietnamese in ' + p(rel) + '. ' + RULES + ' Glossary: ' + GLOSS + ' Read 60-line chunks, Edit immediately after each. Continue until file done.'
}

// === PHASE 1: Big files (>500 CJK) — parallel, 4 at a time ===
phase('Phase1-Big')
const bigFiles = [
  'internal/host/observer.go',
  'internal/tools/novel_context_test.go',
  'internal/host/usage.go',
  'internal/tools/commit_chapter.go',
  'internal/host/cocreate.go',
  'internal/entry/tui/cocreate.go',
  'internal/tools/novel_context.go',
  'internal/entry/tui/model_update.go',
  'internal/tools/commit_chapter_test.go',
  'internal/bootstrap/config.go',
  'internal/stylestat/stylestat.go',
  'internal/agents/build.go',
  'internal/rules/loader.go',
  'internal/host/stream_extract_test.go',
]

// Process big files 4 at a time
for (let i = 0; i < bigFiles.length; i += 4) {
  const batch = bigFiles.slice(i, i + 4)
  await parallel(batch.map(f => () => agent(t(f), {label: f.split('/').pop().replace('.go','')})))
  log('Big batch done: ' + (i+4) + '/' + bigFiles.length)
}

// === PHASE 2: Medium files (100-500 CJK) — parallel, 6 at a time ===
phase('Phase2-Med-A')
const medA = [
  'internal/host/events.go', 'internal/tools/novel_context_builders.go',
  'internal/host/usage_test.go', 'internal/agents/ctxpack/restore.go',
  'internal/rules/types.go', 'internal/entry/tui/model.go',
  'internal/host/flow/dispatcher.go', 'internal/host/budget.go',
  'internal/rules/parser.go', 'internal/host/stream_extract.go',
  'internal/host/flow/router.go', 'internal/domain/runtime.go',
  'internal/host/exp/txt_test.go', 'internal/diag/runtime.go',
  'internal/host/imp/splitter_test.go', 'internal/diag/redact.go',
  'internal/host/reminder/subagent_guards.go', 'internal/entry/tui/theme.go',
  'internal/bootstrap/configfile_test.go', 'internal/tools/save_foundation.go',
  'internal/agents/ctxpack/strategy_test.go', 'internal/tools/edit_chapter.go',
  'internal/tools/ask_user.go', 'internal/host/cocreate_stage_test.go',
  'internal/bootstrap/configfile.go', 'internal/tools/reopen_book.go',
  'internal/tools/premise_structure_test.go', 'internal/tools/save_directive.go',
  'internal/domain/writing.go', 'internal/host/imp/foundation_test.go',
  'internal/diag/export_test.go', 'internal/store/session.go',
  'internal/rules/merger.go', 'internal/entry/tui/events.go',
  'internal/tools/edit_chapter_test.go', 'internal/diag/runtime_rules.go',
]

for (let i = 0; i < medA.length; i += 6) {
  const batch = medA.slice(i, i + 6)
  await parallel(batch.map(f => () => agent(t(f), {label: f.split('/').pop().replace('.go','')})))
  log('Med-A batch done: ' + Math.min(i+6, medA.length) + '/' + medA.length)
}

phase('Phase2-Med-B')
const medB = [
  'internal/tools/draft_chapter.go', 'internal/host/exp/exporter.go',
  'internal/host/imp/analyzer_test.go', 'internal/host/imp/runner_test.go',
  'internal/tools/commit_chapter_test.go', 'internal/host/exp/epub_test.go',
  'internal/host/flow/router_test.go', 'internal/entry/tui/panels_test.go',
  'internal/tools/novel_context_test_builders.go', 'internal/host/imp/envelope_test.go',
  'internal/host/imp/runner.go', 'internal/tools/chapter_guard.go',
  'internal/host/imp/foundation.go', 'internal/tools/save_arc_summary.go',
  'internal/agents/context_manager.go', 'internal/host/imp/analyzer.go',
  'internal/diag/rules_quality.go', 'internal/host/imp/envelope.go',
  'internal/store/store.go', 'internal/host/imp/types.go',
  'internal/host/observer_test.go', 'internal/tools/save_review.go',
  'internal/tools/plan_chapter.go', 'internal/tools/chapter_guard.go',
  'internal/diag/planner.go', 'internal/diag/rules_flow.go',
  'internal/diag/rules_context.go', 'internal/diag/rules_planning.go',
  'internal/tools/check_consistency.go', 'internal/store/signals.go',
  'internal/rules/checker.go', 'internal/diag/snapshot.go',
  'internal/entry/tui/layout.go', 'internal/host/exp/exporter.go',
  'internal/domain/chapter.go', 'internal/domain/story.go',
  'internal/store/summaries.go', 'internal/agents/ctxpack/builder.go',
]

for (let i = 0; i < medB.length; i += 6) {
  const batch = medB.slice(i, i + 6)
  await parallel(batch.map(f => () => agent(t(f), {label: f.split('/').pop().replace('.go','')})))
  log('Med-B batch done: ' + Math.min(i+6, medB.length) + '/' + medB.length)
}

// === PHASE 3: Small files (<=100 CJK) — fast parallel, 8 at a time ===
phase('Phase3-Small')
const smallFiles = [
  'internal/host/resume.go', 'internal/host/exp/txt.go', 'internal/host/exp/types.go',
  'internal/host/exp/epub.go', 'internal/store/checkpoints.go', 'internal/store/characters.go',
  'internal/entry/startup/cocreate.go', 'internal/entry/tui/commands.go',
  'internal/entry/tui/report.go', 'internal/diag/types.go', 'internal/tools/read_chapter.go',
  'internal/store/outline.go', 'internal/host/reminder/stop_guard.go',
  'internal/host/flow/state.go', 'internal/host/cocreate_stage.go', 'internal/tools/draft_chapter_test.go',
  'internal/host/sim/runner.go', 'internal/host/sim/scanner.go', 'internal/host/sim/import.go',
  'internal/host/reminder/reminder_test.go', 'internal/notify/notify.go',
  'internal/store/signals_test.go', 'internal/entry/tui/command_help.go',
  'internal/entry/tui/command_palette.go', 'internal/entry/tui/command_model.go',
  'internal/entry/tui/app.go', 'internal/tools/save_volume_summary.go',
  'internal/tools/save_review.go', 'internal/tools/plan_chapter_test.go',
  'internal/tools/save_directive_test.go', 'internal/tools/save_arc_summary_test.go',
  'internal/tools/save_foundation_test.go', 'internal/tools/save_review_test.go',
  'internal/tools/reopen_book_test.go', 'internal/tools/read_draft_test.go',
  'internal/notify/notify_test.go', 'internal/stylestat/stylestat_test.go',
  'internal/entry/headless/ask_user_test.go', 'internal/diag/rules_planning_test.go',
  'internal/diag/rules_flow_test.go', 'internal/diag/rules_context_test.go',
  'internal/store/runtime_test.go', 'internal/store/world_test.go',
  'internal/store/usage_test.go', 'internal/store/outline_test.go',
  'internal/store/directives_test.go', 'internal/store/checkpoints_test.go',
  'internal/store/cast_test.go', 'internal/rules/lint_test.go',
  'internal/rules/checker_test.go', 'internal/rules/loader_test.go',
  'internal/rules/merger_test.go', 'internal/rules/parser_test.go',
  'internal/domain/transitions_test.go', 'internal/bootstrap/config_test.go',
  'internal/host/imp/splitter_test.go', 'internal/logger/logger.go',
  'internal/models/pricing.go', 'internal/models/gen_models.go',
  'internal/models/model_lookup.go', 'internal/models/registry.go',
  'internal/store/cast.go', 'internal/store/doc.go', 'internal/store/io.go',
  'internal/store/progress.go', 'internal/store/progress_test.go',
  'internal/store/run_meta.go', 'internal/store/run_meta_test.go',
  'internal/utils/input.go', 'internal/utils/stream_extract.go',
  'internal/utils/textenc.go', 'internal/version/update.go',
  'internal/host/sim/runner_test.go', 'assets/load.go',
  'cmd/ainovel-cli/main.go', 'internal/host/exp/exporter_test.go',
  'internal/entry/startup/mode.go', 'internal/entry/startup/quick.go',
  'internal/entry/headless/ask_user.go', 'internal/entry/headless/run.go',
]

for (let i = 0; i < smallFiles.length; i += 8) {
  const batch = smallFiles.slice(i, i + 8)
  await parallel(batch.map(f => () => agent(t(f), {label: f.split('/').pop().replace('.go','')})))
  log('Small batch done: ' + Math.min(i+8, smallFiles.length) + '/' + smallFiles.length)
}

// === PHASE 4: Verify ===
phase('Verify')
const buildOk = await agent('Build check: run PATH="/c/Program Files/Go/bin:$PATH" && cd "' + P + '" && go build -o ainovel-cli.exe ./cmd/ainovel-cli/ 2>&1 | tail -10. Report SUCCESS or errors.', {label: 'build-check'})
log('Build: ' + buildOk)

const cjkCount = await agent('CJK scan: cd "' + P + '" && python3 -c "import re,os,sys; sys.stdout.reconfigure(encoding=\'utf-8\',errors=\'replace\'); c=re.compile(r\'[一-鿿]\'); t=0; [None for r,d,fs in os.walk(\'.\') if \'.git\' not in r for f in fs if f.endswith(\'.go\') and \'splitter.go\' not in f for fp in [os.path.join(r,f)] for x in [open(fp,\'r\',encoding=\'utf-8\').read()] for h in [c.findall(x)] if h and (t:=t+len(h)) is not None and print(f\'{fp}: {len(h)}\')]; print(f\'Total: {t}\')". Report total count.', {label: 'cjk-scan'})
log('Remaining CJK: ' + cjkCount)

return { buildOk, cjkCount }
