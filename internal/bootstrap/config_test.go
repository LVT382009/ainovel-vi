package bootstrap

import "testing"

func TestConfigResolveThinking(t *testing.T) {
	cfg := Config{
		Thinking: "low", // Mặc định tầng đầu
		Roles: map[string]RoleConfig{
			"writer":    {Provider: "p", Model: "m", Thinking: "high"}, // Ghi đè vai
			"architect": {Provider: "p", Model: "m"},                   // Không có thinking, nên thoái về mặc định
		},
	}

	cases := []struct {
		role string
		want string
	}{
		{"writer", "high"},     // Ghi đè vai ưu tiên
		{"architect", "low"},   // Vai chưa cấu hình → thoái về mặc định tầng đầu
		{"editor", "low"},      // Vai không tồn tại → mặc định tầng đầu
		{"", "low"},            // Rỗng → mặc định tầng đầu
		{"default", "low"},     // default → mặc định tầng đầu
		{"coordinator", "low"}, // Chưa cấu hình → mặc định tầng đầu
	}
	for _, c := range cases {
		if got := cfg.ResolveThinking(c.role); got != c.want {
			t.Errorf("ResolveThinking(%q) = %q, want %q", c.role, got, c.want)
		}
	}

	// Khi mặc định tầng đầu cũng rỗng, vai không ghi đè trả về "" (không ghi đè).
	empty := Config{Roles: map[string]RoleConfig{"writer": {Thinking: "xhigh"}}}
	if got := empty.ResolveThinking("editor"); got != "" {
		t.Errorf("Khi mặc định rỗng editor nên trả về \"\", được %q", got)
	}
	if got := empty.ResolveThinking("writer"); got != "xhigh" {
		t.Errorf("Khi mặc định rỗng ghi đè writer nên có hiệu lực, được %q", got)
	}
}
