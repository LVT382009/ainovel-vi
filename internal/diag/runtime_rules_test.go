package diag

import "testing"

// TestRuntimeFindings_Classify chứng minh chữ ký trùng lặp phân loại theo hình thái, ngưỡng nâng hạ cấp chính xác,
// và Finding Runtime toàn bộ AutoNone (kỷ luật người quan sát: chỉ chẩn đoán không sinh Action).
func TestRuntimeFindings_Classify(t *testing.T) {
	rc := RuntimeCapture{
		Repeats: []RepeatStat{
			{Sig: "coordinator · err: InputValidationError", Count: 14}, // Vòng lặp lỗi critical
			{Sig: "coordinator · subagent", Count: 45},                  // Công cụ tần suất cao bình thường → không sinh Finding
			{Sig: "writer · save_plan (args invalid)", Count: 4},        // Tham số không hợp lệ warning
		},
		StuckStep:  "writing.commit_ch07",
		StuckCount: 9, // Kẹt critical
		LogKinds:   map[string]int{"stream_idle": 4},
		LogErrors:  270, // Tích lũy chạy dài, không nên riêng sinh Finding
	}

	fs := runtimeFindings(&rc)
	sev := map[string]Severity{}
	for _, f := range fs {
		sev[f.Rule] = f.Severity
		if f.AutoLevel != AutoNone {
			t.Errorf("%s nên là AutoNone (kỷ luật người quan sát), được %s", f.Rule, f.AutoLevel)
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
			t.Errorf("%s: được %q muốn %q", rule, sev[rule], w)
		}
	}
	// Công cụ tần suất cao bình thường / nhật ký tích lũy error không nên sinh Finding (tránh báo nhầm chạy dài).
	if _, ok := sev["RepeatedToolCall"]; ok {
		t.Error("Trùng công cụ bình thường không nên sinh Finding")
	}
	if _, ok := sev["LogErrorBurst"]; ok {
		t.Error("Nhật ký error tích lũy không nên riêng sinh Finding")
	}
}

// TestRuntimeFindings_Quiet chứng minh không có tín hiệu bất thường thì không sinh bất kỳ Finding Runtime nào (báo nhầm số không).
func TestRuntimeFindings_Quiet(t *testing.T) {
	rc := RuntimeCapture{
		LogKinds:  map[string]int{"stream_idle": 1}, // Dưới ngưỡng
		LogErrors: 2,
	}
	if fs := runtimeFindings(&rc); len(fs) != 0 {
		t.Errorf("Trạng thái yên tĩnh không nên sinh Finding, được %d: %+v", len(fs), fs)
	}
}
