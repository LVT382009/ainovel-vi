package host

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/voocel/agentcore"
)

// sessionRecord 是 meta/sessions/*.jsonl 单条ghi chép轻量phân tích形态 — — 只取
// tích lũy usage cầntrường.Content 等大trườngbỏ quaphân tích，节省khởi động期 IO.
//
// model归属三级hạ cấp:
// 1. Usage.Provider/Model — agentcore/litellm 透传thậtđáp ứngmodel(首选)
// 2. Meta(_meta) — 上游chưa透传时，ghi侧由 ModelLookup 补"当时生效"model
// 3. 都没有 — replay trả lại effectiveModel 用hiện tại ModelSet 反推(精度受损)
type sessionRecord struct {
	Role agentcore.Role `json:"role"`
	Usage *agentcore.Usage `json:"usage,omitempty"`
	Meta *sessionRecordMeta `json:"_meta,omitempty"`
}

type sessionRecordMeta struct {
	Provider string `json:"provider,omitempty"`
	Model string `json:"model,omitempty"`
}

// ReplaySessions 扫 meta/sessions/coordinator.jsonl với meta/sessions/agents/*.jsonl，
// 把每条 assistant 消息 usage 重新累加到 tracker.trả về回填条数.
//
// 调用ràng buộc:仅在 meta/usage.json mất(首次nâng cấp或 schema thay đổi)时调用一次，做
// lịch sửdữ liệu回填.日常bền化走 SaveNow / autoSaveLoop.
//
// 精度phụ thuộc见 sessionRecord chú thích三级hạ cấp — — 第 3 级(Usage 和 _meta 都缺)
// 在更老nhật ký或上游bất thường时才会kích hoạt.
func (t *UsageTracker) ReplaySessions(rootDir string) (int, error) {
	if t == nil {
		return 0, nil
	}
	sessionsDir := filepath.Join(rootDir, "meta", "sessions")
	info, err := os.Stat(sessionsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	if !info.IsDir() {
		return 0, nil
	}

	total := 0
	if n, err := t.replayFile(filepath.Join(sessionsDir, "coordinator.jsonl"), "coordinator"); err != nil {
		slog.Warn("replay coordinator session failed", "module", "usage", "err", err)
	} else {
		total += n
	}

	agentsDir := filepath.Join(sessionsDir, "agents")
	walkErr := filepath.WalkDir(agentsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".jsonl") {
			return nil
		}
		agentName := parseAgentNameFromFile(name)
		if agentName == "" {
			return nil
		}
		n, fileErr := t.replayFile(path, agentName)
		if fileErr != nil {
			slog.Warn("replay agent session failed", "module", "usage", "file", name, "err", fileErr)
			return nil
		}
		total += n
		return nil
	})
	if walkErr != nil && !os.IsNotExist(walkErr) {
		return total, walkErr
	}
	return total, nil
}

// replayFile 扫单个 jsonl tệp，把所有带 Usage assistant 消息喂给 accumulate.
// agentName 由调用方传入(coordinator 或tệp名phân tích sub-agent 名).
func (t *UsageTracker) replayFile(path, agentName string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	defer f.Close()

	role := agentRoleName(agentName)
	count := 0
	scanner := bufio.NewScanner(f)
	// 单行可能很长(assistant 消息 + tool args 等都打平了)，放宽到 4MB.
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec sessionRecord
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		if rec.Role != agentcore.RoleAssistant || rec.Usage == nil {
			continue
		}
		provider, modelName := usageActualModel(rec.Usage)
		if rec.Meta != nil {
			if provider == "" {
				provider = rec.Meta.Provider
			}
			if modelName == "" {
				modelName = rec.Meta.Model
			}
		}
		t.accumulate(role, provider, modelName, *rec.Usage)
		count++
	}
	if err := scanner.Err(); err != nil {
		return count, fmt.Errorf("scan %s: %w", path, err)
	}
	return count, nil
}

// parseAgentNameFromFile từ "writer-ch01.jsonl" / "architect_short-001.jsonl" trích xuất
// agent 名("-" 之trướcphần).命名thỏa thuận见 store/session.go::subAgentPath:
// agentName không含 dash，suffix 是 ch<n> 或tăng dần序号.
func parseAgentNameFromFile(name string) string {
	base := strings.TrimSuffix(name, ".jsonl")
	if i := strings.Index(base, "-"); i > 0 {
		return base[:i]
	}
	return ""
}
