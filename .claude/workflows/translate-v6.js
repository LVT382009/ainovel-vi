export const meta = {
  name: 'ainovel-vi-translate-v6',
  description: 'Self-healing pipeline: sequential CJK→VN translation, verify, fix failed, final verify',
  phases: [
    { title: 'Implement', detail: 'Sequential agent per file, build check every 15' },
    { title: 'Verify', detail: 'CJK scan to find remaining' },
    { title: 'Fix-Failed', detail: 'Re-translate files still with CJK' },
    { title: 'Final-Verify', detail: 'Build + CJK scan confirmation' },
  ]
}

const P = 'D:\\\\ainovel-vi'

const RULES = 'CRITICAL (stall=death): 1. NEVER run go build/test 2. Read 60-line chunks (offset+limit) 3. Edit IMMEDIATELY after each chunk 4. NEVER Write existing .go files — Edit only 5. LF line endings 6. ONLY translate // comments and Go string literals 7. NEVER change function/variable/type names, import paths, struct fields, or code logic 8. Chinese punct: 。→. ：→: 、→, （）→() 【】→[] 《》→ 9. Keep spacing between VN words — no wordrun 10. SMART QUOTES FATAL: never curly quotes in Go strings, use straight quotes only11. Skip splitter.go 12. Do NOT add/remove lines — only replace CJK within existing lines 13. Module path stays github.com/voocel/ainovel-cli'

const GLOSS = 'Glossary: 伏笔→tiềm ẩn 角色→nhân vật 状态→trạng thái 关系→quan hệ 章节→chương 卷→tập 弧→chuỗi 大纲→đại cương 摘要→tóm tắt 工具→công cụ 日志→nhật ký 优先级→ưu tiên 基础→cơ bản 完备→đầy đủ 缺少→thiếu 记录→ghi 返回→trả về 检查→kiểm tra 提交→nộp 模型→model 协调→điều phối 信号→tín hiệu 事件→sự kiện 配置→cấu hình 提示→gợi ý 审核→xem xét 描述→mô tả 场景→cảnh 对话→hội thoại 结构→cấu trúc 数据→dữ liệu 文件→tệp 目录→thư mục 参数→tham số 错误→lỗi 完成→hoàn thành 必须→phải 默认→mặc định 匹配→khớp 删除→xóa 更新→cập nhật 创建→tạo 读取→đọc 写入→ghi 保存→lưu 发送→gửi 接收→nhận 启动→khởi động 停止→dừng 超时→hết giờ 重试→thử lại 并发→đồng thời 互斥→độc quyền 等待→chờ 安全→an toàn 权限→quyền 认证→xác thực 加密→mã hóa 漂移→trôi dạt 映射→ánh xạ 过滤→lọc 同步→đồng bộ 异步→bất đồng bộ 阻塞→chặn 迭代→lặp lại 并行→song song 被→được 将→sẽ 已→đã 未→chưa 不→không 从→từ 与→với 中→trong 后→sau 前→trước 终→kết thúc 故→nên 尽量→tận mức 混用→hỗn dụng'

function p(rel) { return P + '\\\\' + rel.split('/').join('\\\\') }

function t(rel) {
  return 'Translate ALL Chinese (CJK) to Vietnamese in ' + p(rel) + '. ' + RULES + ' ' + GLOSS + ' Read 60-line chunks, Edit immediately. Continue until file done.'
}

// All files with remaining CJK, ordered by count (most first)
const files = [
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
  'internal/host/events.go',
  'internal/tools/novel_context_builders.go',
  'internal/host/usage_test.go',
  'internal/agents/ctxpack/restore.go',
  'internal/rules/types.go',
  'internal/entry/tui/model.go',
  'internal/host/flow/dispatcher.go',
  'internal/host/budget.go',
  'internal/rules/parser.go',
  'internal/host/stream_extract.go',
  'internal/host/flow/router.go',
  'internal/domain/runtime.go',
  'internal/host/exp/txt_test.go',
  'internal/diag/runtime.go',
  'internal/host/imp/splitter_test.go',
  'internal/diag/redact.go',
  'internal/host/reminder/subagent_guards.go',
  'internal/entry/tui/theme.go',
  'internal/bootstrap/configfile_test.go',
  'internal/tools/save_foundation.go',
  'internal/agents/ctxpack/strategy_test.go',
  'internal/tools/edit_chapter.go',
  'internal/tools/ask_user.go',
  'internal/host/cocreate_stage_test.go',
  'internal/bootstrap/configfile.go',
  'internal/tools/reopen_book.go',
  'internal/tools/premise_structure_test.go',
  'internal/tools/save_directive.go',
  'internal/domain/writing.go',
  'internal/host/imp/foundation_test.go',
  'internal/diag/export_test.go',
  'internal/store/session.go',
  'internal/rules/merger.go',
  'internal/entry/tui/events.go',
  'internal/tools/edit_chapter_test.go',
  'internal/diag/runtime_rules.go',
  'internal/tools/draft_chapter.go',
  'internal/host/exp/exporter.go',
  'internal/host/imp/analyzer_test.go',
  'internal/host/imp/runner_test.go',
  'internal/tools/commit_chapter_test.go',
  'internal/host/exp/epub_test.go',
  'internal/host/flow/router_test.go',
  'internal/entry/tui/panels_test.go',
  'internal/host/imp/envelope_test.go',
  'internal/host/imp/runner.go',
  'internal/tools/chapter_guard.go',
  'internal/host/imp/foundation.go',
  'internal/tools/save_arc_summary.go',
  'internal/agents/context_manager.go',
  'internal/host/imp/analyzer.go',
  'internal/diag/rules_quality.go',
  'internal/host/imp/envelope.go',
  'internal/store/store.go',
  'internal/host/imp/types.go',
  'internal/host/observer_test.go',
  'internal/tools/save_review.go',
  'internal/tools/plan_chapter.go',
  'internal/diag/planner.go',
  'internal/diag/rules_flow.go',
  'internal/diag/rules_context.go',
  'internal/diag/rules_planning.go',
  'internal/tools/check_consistency.go',
  'internal/store/signals.go',
  'internal/rules/checker.go',
  'internal/diag/snapshot.go',
  'internal/entry/tui/layout.go',
  'internal/domain/chapter.go',
  'internal/domain/story.go',
  'internal/store/summaries.go',
  'internal/agents/ctxpack/builder.go',
  'internal/host/resume.go',
  'internal/host/exp/txt.go',
  'internal/host/exp/types.go',
  'internal/host/exp/epub.go',
  'internal/store/checkpoints.go',
  'internal/store/characters.go',
  'internal/entry/startup/cocreate.go',
  'internal/entry/tui/commands.go',
  'internal/entry/tui/report.go',
  'internal/diag/types.go',
  'internal/tools/read_chapter.go',
  'internal/store/outline.go',
  'internal/host/reminder/stop_guard.go',
  'internal/host/flow/state.go',
  'internal/host/cocreate_stage.go',
  'internal/tools/draft_chapter_test.go',
  'internal/host/sim/runner.go',
  'internal/host/sim/scanner.go',
  'internal/host/sim/import.go',
  'internal/host/reminder/reminder_test.go',
  'internal/notify/notify.go',
  'internal/store/signals_test.go',
  'internal/entry/tui/command_help.go',
  'internal/entry/tui/command_palette.go',
  'internal/entry/tui/command_model.go',
  'internal/entry/tui/app.go',
  'internal/tools/save_volume_summary.go',
  'internal/tools/plan_chapter_test.go',
  'internal/tools/save_directive_test.go',
  'internal/tools/save_arc_summary_test.go',
  'internal/tools/save_foundation_test.go',
  'internal/tools/save_review_test.go',
  'internal/tools/reopen_book_test.go',
  'internal/tools/read_draft_test.go',
  'internal/notify/notify_test.go',
  'internal/stylestat/stylestat_test.go',
  'internal/entry/headless/ask_user_test.go',
  'internal/diag/rules_planning_test.go',
  'internal/diag/rules_flow_test.go',
  'internal/diag/rules_context_test.go',
  'internal/store/runtime_test.go',
  'internal/store/world_test.go',
  'internal/store/usage_test.go',
  'internal/store/outline_test.go',
  'internal/store/directives_test.go',
  'internal/store/checkpoints_test.go',
  'internal/store/cast_test.go',
  'internal/rules/lint_test.go',
  'internal/rules/checker_test.go',
  'internal/rules/loader_test.go',
  'internal/rules/merger_test.go',
  'internal/rules/parser_test.go',
  'internal/domain/transitions_test.go',
  'internal/bootstrap/config_test.go',
  'internal/logger/logger.go',
  'internal/models/pricing.go',
  'internal/models/gen_models.go',
  'internal/models/model_lookup.go',
  'internal/models/registry.go',
  'internal/store/cast.go',
  'internal/store/doc.go',
  'internal/store/io.go',
  'internal/store/progress.go',
  'internal/store/progress_test.go',
  'internal/store/run_meta.go',
  'internal/store/run_meta_test.go',
  'internal/utils/input.go',
  'internal/utils/stream_extract.go',
  'internal/utils/textenc.go',
  'internal/version/update.go',
  'internal/host/sim/runner_test.go',
  'assets/load.go',
  'cmd/ainovel-cli/main.go',
  'internal/host/exp/exporter_test.go',
  'internal/entry/startup/mode.go',
  'internal/entry/startup/quick.go',
  'internal/entry/headless/ask_user.go',
  'internal/entry/headless/run.go',
]

// === WAVE 1: IMPLEMENT — sequential, build check every 15 ===
phase('Implement')

let done = 0
let errors = 0

for (let i = 0; i < files.length; i++) {
  const f = files[i]
  // Skip splitter.go (but not splitter_test.go)
  if (f.includes('splitter.go') && !f.includes('splitter_test.go') && !f.includes('imp/splitter_test.go')) {
    continue
  }

  const label = f.split('/').pop().replace('.go','')
  let result = null
  try {
    result = await agent(t(f), {label: label})
    done++
    log('[' + done + '/' + files.length + '] OK: ' + f)
  } catch (e) {
    errors++
    log('[' + done + '/' + files.length + '] ERROR: ' + f + ' — ' + String(e).slice(0, 80))
  }

  // Build check every 15 files
  if (done > 0 && done % 15 === 0) {
    log('Build check at ' + done + ' files...')
    const buildResult = await agent(
      'Build check: run Bash command: PATH="/c/Program Files/Go/bin:$PATH" && cd "' + P + '" && go build -o ainovel-cli.exe ./cmd/ainovel-cli/ 2>&1 | tail -10. Report SUCCESS or first 3 error lines.',
      {label: 'build-check-' + Math.floor(done/15)}
    )
    if (buildResult && buildResult.includes('error')) {
      log('BUILD FAILED after ' + done + ' files! Last 3 files may have broken something.')
    } else {
      log('Build OK at ' + done + ' files')
    }
  }
}

log('Wave 1 done: ' + done + ' files processed, ' + errors + ' errors')

// === WAVE 2: VERIFY — CJK scan to find remaining ===
phase('Verify')

const scanResult = await agent(
  'Run CJK scan on ' + P + '. Use Bash: cd "D:\\\\ainovel-vi" && python3 -c "import re,os,sys; sys.stdout.reconfigure(encoding=\'utf-8\',errors=\'replace\'); c=re.compile(r\'[一-鿿]\'); t=0; failed=[]; [None for r,d,fs in os.walk(\'.\') if \'.git\' not in r for f in fs if f.endswith(\'.go\') and \'splitter.go\' not in f for fp in [os.path.join(r,f)] for x in [open(fp,\'r\',encoding=\'utf-8\').read()] for h in [c.findall(x)] if h and (t:=t+len(h)) is not None and not failed.append(fp + \':\' + str(len(h)))] ; print(\'TOTAL:\' + str(t)) ; [print(f) for f in failed]". Report total count and list of files still with CJK.',
  {label: 'cjk-scan'}
)

log('Verify: ' + scanResult)

// Parse scan result to find files that still need work
const remainingMatch = scanResult && scanResult.match(/TOTAL:(\d+)/)
const remainingCount = remainingMatch ? parseInt(remainingMatch[1]) : -1

// === WAVE 3: FIX FAILED — only retry files with remaining CJK ===
phase('Fix-Failed')

if (remainingCount > 100) {
  log('Still ' + remainingCount + ' CJK chars. Running fix wave...')

  // Extract file paths from scan result that still have CJK
  const failedFiles = []
  if (scanResult) {
    const lines = scanResult.split('\n')
    for (const line of lines) {
      // Match patterns like .\internal/host/observer.go:123
      const m = line.match(/\.\\?(\S+\.go):(\d+)/)
      if (m) {
        let fp = m[1].replace(/\\\\/g, '/').replace(/\\/g, '/')
        // Convert to forward-slash relative path
        if (fp.startsWith('./')) fp = fp.slice(2)
        if (parseInt(m[2]) > 5) { // Only fix files with >5 CJK chars remaining
          failedFiles.push(fp)
        }
      }
    }
  }

  log('Files to fix: ' + failedFiles.length)

  for (const f of failedFiles) {
    const label = 'fix-' + f.split('/').pop().replace('.go','')
    try {
      await agent(t(f), {label: label})
      log('Fixed: ' + f)
    } catch (e) {
      log('Fix failed: ' + f + ' — ' + String(e).slice(0, 80))
    }
  }
} else if (remainingCount >= 0) {
  log('Only ' + remainingCount + ' CJK chars remaining — below threshold, skipping fix wave')
} else {
  log('Could not parse CJK count from scan — running fix wave as precaution')
  // Re-run all top files as a safety net
  const topFiles = files.slice(0, 20)
  for (const f of topFiles) {
    try {
      await agent(t(f), {label: 'safety-' + f.split('/').pop().replace('.go','')})
    } catch (e) {}
  }
}

// === WAVE 4: FINAL VERIFY ===
phase('Final-Verify')

const finalBuild = await agent(
  'Final build: run Bash: PATH="/c/Program Files/Go/bin:$PATH" && cd "' + P + '" && go build -o ainovel-cli.exe ./cmd/ainovel-cli/ 2>&1 | tail -10. Report PASS or FAIL.',
  {label: 'final-build'}
)

const finalScan = await agent(
  'Final CJK scan: run Bash: cd "D:\\\\ainovel-vi" && python3 -c "import re,os,sys; sys.stdout.reconfigure(encoding=\'utf-8\',errors=\'replace\'); c=re.compile(r\'[一-鿿]\'); t=0; [None for r,d,fs in os.walk(\'.\') if \'.git\' not in r for f in fs if f.endswith(\'.go\') and \'splitter.go\' not in f for fp in [os.path.join(r,f)] for x in [open(fp,\'r\',encoding=\'utf-8\').read()] for h in [c.findall(x)] if h and (t:=t+len(h)) is not None and print(f\'{fp}: {len(h)}\')] ; print(f\'TOTAL:{t}\')". Report final total.',
  {label: 'final-scan'}
)

log('FINAL — Build: ' + finalBuild + ' | CJK: ' + finalScan)

return { wave1_done: done, wave1_errors: errors, remaining_after_verify: remainingCount, finalBuild, finalScan }
