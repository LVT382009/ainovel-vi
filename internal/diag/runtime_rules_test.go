package diag

import "testing"

// TestRuntimeFindings_Classify chứng minhlặp lạiký按形态phân loại,ngưỡng升hạ cấp正确，
// 且đang chạy时 Finding toàn bộ AutoNone(quan sát者纪律:只诊断không产 Action).
func TestRuntimeFindings_Classify(t *testing.T) {
	rc := RuntimeCapture{
		Repeats: []RepeatStat{
			{Sig: "coordinator · err: InputValidationError", Count: 14}, // lỗivòng lặp critical
			{Sig: "coordinator · subagent", Count: 45}, // 正常高频công cụ → không产 Finding
			{Sig: "writer · save_plan (args invalid)", Count: 4}, // tham sốkhông có效 warning
		},
		StuckStep: "writing.commit_ch07",
		StuckCount: 9, // 卡住 critical
		LogKinds: map[string]int{"stream_idle": 4},
		LogErrors: 270, // 长跑tích lũy，không应độc lập产 Finding
	}

	fs := runtimeFindings(&rc)
	sev := map[string]Severity{}
	for _, f := range fs {
		sev[f.Rule] = f.Severity
		if f.AutoLevel != AutoNone {
			t.Errorf("%s 应为 AutoNone(quan sát者纪律)，got %s", f.Rule, f.AutoLevel)
		}
	}

	want := map[string]Severity{
		"RepeatedToolError": SevCritical,
		"ArgsInvalidLoop": SevWarning,
		"StuckStep": SevCritical,
		"StreamIdleStorm": SevWarning,
	}
	for rule, w := range want {
		if sev[rule] != w {
			t.Errorf("%s: got %q want %q", rule, sev[rule], w)
		}
	}
	// 正常高频công cụ / nhật kýtích lũy error không应产 Finding(避免长跑误报).
	if _, ok := sev["RepeatedToolCall"]; ok {
		t.Error("普通công cụlặp lạikhông应产 Finding")
	}
	if _, ok := sev["LogErrorBurst"]; ok {
		t.Error("nhật ký error tích lũykhông应độc lập产 Finding")
	}
}

// TestRuntimeFindings_Quiet chứng minhkhông cóbất thườngtín hiệu时không产任何đang chạy时 Finding(零误报).
func TestRuntimeFindings_Quiet(t *testing.T) {
	rc := RuntimeCapture{
		LogKinds: map[string]int{"stream_idle": 1}, // 低于ngưỡng
		LogErrors: 2,
	}
	if fs := runtimeFindings(&rc); len(fs) != 0 {
		t.Errorf("安tĩnhkhông应产 Finding，got %d: %+v", len(fs), fs)
	}
}
