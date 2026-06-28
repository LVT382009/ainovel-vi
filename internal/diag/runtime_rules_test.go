package diag

import "testing"

// TestRuntimeFindings_Classify 证明lặp lại签名按形态分类,阈值升降级正确，
// 且运行时 Finding 全部 AutoNone（观察者纪律:只诊断không产 Action）.
func TestRuntimeFindings_Classify(t *testing.T) {
	rc := RuntimeCapture{
		Repeats: []RepeatStat{
			{Sig: "coordinator · err: InputValidationError", Count: 14}, // lỗivòng lặp critical
			{Sig: "coordinator · subagent", Count: 45},                  // 正常高频công cụ → không产 Finding
			{Sig: "writer · save_plan (args invalid)", Count: 4},        // tham sốkhông có效 warning
		},
		StuckStep:  "writing.commit_ch07",
		StuckCount: 9, // 卡住 critical
		LogKinds:   map[string]int{"stream_idle": 4},
		LogErrors:  270, // 长跑累计，không应单独产 Finding
	}

	fs := runtimeFindings(&rc)
	sev := map[string]Severity{}
	for _, f := range fs {
		sev[f.Rule] = f.Severity
		if f.AutoLevel != AutoNone {
			t.Errorf("%s 应为 AutoNone（观察者纪律），got %s", f.Rule, f.AutoLevel)
		}
	}

	want := map[string]Severity{
		"RepeatedToolError": SevCritical,
		"ArgsInvalidLoop":   SevWarning,
		"StuckStep":         SevCritical,
		"StreamIdleStorm":   SevWarning,
	}
	for rule, w := range want {
		if sev[rule] != w {
			t.Errorf("%s: got %q want %q", rule, sev[rule], w)
		}
	}
	// 正常高频công cụ / nhật ký累计 error không应产 Finding（避免长跑误报）.
	if _, ok := sev["RepeatedToolCall"]; ok {
		t.Error("普通công cụlặp lạikhông应产 Finding")
	}
	if _, ok := sev["LogErrorBurst"]; ok {
		t.Error("nhật ký error 累计không应单独产 Finding")
	}
}

// TestRuntimeFindings_Quiet 证明không có异常tín hiệu时không产任何运行时 Finding（零误报）.
func TestRuntimeFindings_Quiet(t *testing.T) {
	rc := RuntimeCapture{
		LogKinds:  map[string]int{"stream_idle": 1}, // 低于阈值
		LogErrors: 2,
	}
	if fs := runtimeFindings(&rc); len(fs) != 0 {
		t.Errorf("安静态không应产 Finding，got %d: %+v", len(fs), fs)
	}
}
