package headless

import (
	"context"
	"strings"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/tools"
)

func TestTerminalAskUserSingleSelect(t *testing.T) {
	handler := newTerminalAskUser(strings.NewReader("2\n"), &strings.Builder{})
	resp, err := handler.handle(context.Background(), []tools.Question{
		{
			Question: "Ban muon phong cach gi?",
			Header:   "Phong cach",
			Options: []tools.Option{
				{Label: "Nhiet huyet", Description: "Thien ve thang cap"},
				{Label: "Trinh tham", Description: "Thien ve bi an"},
			},
		},
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got := resp.Answers["Ban muon phong cach gi?"]; got != "Trinh tham" {
		t.Fatalf("unexpected answer: %q", got)
	}
}

func TestTerminalAskUserCustomInput(t *testing.T) {
	handler := newTerminalAskUser(strings.NewReader("0\nKhong can tuyen tinh cam\n"), &strings.Builder{})
	resp, err := handler.handle(context.Background(), []tools.Question{
		{
			Question: "Con han che gi nua khong?",
			Header:   "Han che",
			Options: []tools.Option{
				{Label: "Bong toi", Description: "Cam giac ap luc"},
				{Label: "Nhe nhang", Description: "Ton sang sua"},
			},
		},
	})
	if err != nil {
		t.Fatalf("handle: %v", err)
	}
	if got := resp.Answers["Con han che gi nua khong?"]; got != "Tuy chinh" {
		t.Fatalf("unexpected answer: %q", got)
	}
	if got := resp.Notes["Con han che gi nua khong?"]; got != "Khong can tuyen tinh cam" {
		t.Fatalf("unexpected note: %q", got)
	}
}
