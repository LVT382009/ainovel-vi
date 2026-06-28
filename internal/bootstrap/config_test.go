package bootstrap

import "testing"

func TestConfigResolveThinking(t *testing.T) {
	cfg := Config{
		Thinking: "low", // 顶层mặc định
		Roles: map[string]RoleConfig{
			"writer":    {Provider: "p", Model: "m", Thinking: "high"}, // nhân vật覆盖
			"architect": {Provider: "p", Model: "m"},                   // không có thinking，应回落mặc định
		},
	}

	cases := []struct {
		role string
		want string
	}{
		{"writer", "high"},     // nhân vật覆盖优先
		{"architect", "low"},   // nhân vậtchưa配 → 回落顶层mặc định
		{"editor", "low"},      // nhân vậtkhông存在 → 顶层mặc định
		{"", "low"},            // 空 → 顶层mặc định
		{"default", "low"},     // default → 顶层mặc định
		{"coordinator", "low"}, // chưa配 → 顶层mặc định
	}
	for _, c := range cases {
		if got := cfg.ResolveThinking(c.role); got != c.want {
			t.Errorf("ResolveThinking(%q) = %q, want %q", c.role, got, c.want)
		}
	}

	// 顶层mặc định也为空时，chưa覆盖nhân vậttrả về ""（không覆盖）.
	empty := Config{Roles: map[string]RoleConfig{"writer": {Thinking: "xhigh"}}}
	if got := empty.ResolveThinking("editor"); got != "" {
		t.Errorf("空mặc định下 editor 应trả về \"\"，得 %q", got)
	}
	if got := empty.ResolveThinking("writer"); got != "xhigh" {
		t.Errorf("空mặc định下 writer 覆盖应生效，得 %q", got)
	}
}
