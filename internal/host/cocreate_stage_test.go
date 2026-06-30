package host

import (
	"context"
	"strings"
	"testing"

	"github.com/voocel/ainovel-cli/internal/domain"
	"github.com/voocel/ainovel-cli/internal/host/imp"
	"github.com/voocel/ainovel-cli/internal/store"
)

// newFlagTestHost 造一个最小 Host，只够驱动 cocreating đánh dấutrạng thái机vớiđồng thời守卫.
// emitEvent 用 recover + 非chặn select，缓冲 events 通道即可，không có需 coordinator/observer.
// PauseForCoCreate đang chạy态分支会调 coordinator.Abort(复用đãxác minh Esc tạm dừngđường dẫn)，
// không在此单测;这里只覆盖khôngphụ thuộc coordinator 非đang chạy态vớiđánh dấu/守卫logic.
func newFlagTestHost(lc lifecycle, cocreating bool) *Host {
	return &Host{
		lifecycle: lc,
		cocreating: cocreating,
		events: make(chan Event, 16),
	}
}

func TestPauseForCoCreate_NonRunningSetsFlag(t *testing.T) {
	h := newFlagTestHost(lifecycleIdle, false)
	if !h.PauseForCoCreate() {
		t.Fatal("idle 态应cho phépvàophễu共创")
	}
	if !h.cocreating {
		t.Error("vàosau cocreating 应为 true")
	}
	if h.lifecycle != lifecycleIdle {
		t.Errorf("非đang chạy态vàokhông应改 lifecycle，得 %s", h.lifecycle)
	}
}

func TestPauseForCoCreate_RejectsCompleted(t *testing.T) {
	h := newFlagTestHost(lifecycleCompleted, false)
	if h.PauseForCoCreate() {
		t.Error("全书hoàn thànhsaukhông应cho phépvàophễu共创")
	}
	if h.cocreating {
		t.Error("từ chốisaukhông应置位 cocreating")
	}
}

func TestPauseForCoCreate_RejectsReentrant(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	if h.PauseForCoCreate() {
		t.Error("đã在共创trong应từ chối重入")
	}
}

func TestCancelCoCreate_ClearsFlag(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	h.CancelCoCreate()
	if h.cocreating {
		t.Error("bỏsau cocreating 应xóa sạch")
	}
	if h.lifecycle != lifecyclePaused {
		t.Errorf("bỏkhông应改 lifecycle，得 %s", h.lifecycle)
	}
}

func TestCancelCoCreate_NoopWhenNotCocreating(t *testing.T) {
	h := newFlagTestHost(lifecycleRunning, false)
	h.CancelCoCreate() // không应 panic，không应改trạng thái
	if h.cocreating || h.lifecycle != lifecycleRunning {
		t.Error("非共创态 CancelCoCreate 应为 no-op")
	}
}

func TestResumeFromCoCreate_RejectsEmptyDraft(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	if err := h.ResumeFromCoCreate(" "); err == nil {
		t.Fatal("空 draft 应报错")
	}
	if !h.cocreating {
		t.Error("空 draft 在清đánh dấutrướctrả về，cocreating 应保持 true")
	}
}

func TestResumeFromCoCreate_RejectsWhenNotCocreating(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, false)
	err := h.ResumeFromCoCreate("## tiếp theo走向\n- vào第二tập")
	if err == nil || !strings.Contains(err.Error(), "not in co-create") {
		t.Fatalf("非共创态应报 not in co-create，得 %v", err)
	}
}

func TestGuardExclusive(t *testing.T) {
	cases := []struct {
		name string
		lc lifecycle
		cocreating bool
		wantErr string // 空=期望放行
	}{
		{"running", lifecycleRunning, false, "đang chạytrong"},
		{"cocreating", lifecyclePaused, true, "phễu共创"},
		{"idle free", lifecycleIdle, false, ""},
		{"paused free", lifecyclePaused, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFlagTestHost(c.lc, c.cocreating)
			err := h.guardExclusive("nhập vào")
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("应放行，得 %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("应含 %q，得 %v", c.wantErr, err)
			}
			if !strings.Contains(err.Error(), "nhập vào") {
				t.Errorf("lỗi文案应带 action %q，得 %v", "nhập vào", err)
			}
		})
	}
}

// TestStageCoCreate_OccupancyBlocksConcurrentEntries xác minh共创窗口内独占性入口toàn bộđược堵:
// import/start/resume/continue 在 cocreating 期间都应được拒，补上 paused 期只查 ==running 缺口.
func TestStageCoCreate_OccupancyBlocksConcurrentEntries(t *testing.T) {
	h := newFlagTestHost(lifecycleIdle, false)
	if !h.PauseForCoCreate() {
		t.Fatal("vàophễu共创thất bại")
	}

	if _, err := h.ImportFrom(context.Background(), imp.Options{}); err == nil {
		t.Error("共创窗口内 ImportFrom 应được拒")
	}
	if err := h.StartPrepared("写个新nên事"); err == nil {
		t.Error("共创窗口内 StartPrepared 应được拒")
	}
	if _, err := h.Resume(); err == nil {
		t.Error("共创窗口内 Resume 应được拒")
	}
	if err := h.Continue("继tiếp viết"); err == nil {
		t.Error("共创窗口内 Continue 应được拒")
	}

	// thoát共创sauchiếm解除(这里走 Cancel;Resume 注入đường dẫn需 coordinator，归tích hợpxác minh)
	h.CancelCoCreate()
	if h.cocreating {
		t.Fatal("thoátsauchiếmđánh dấu应解除")
	}
}

func TestBuildStoryStateSummary_NilStore(t *testing.T) {
	if got := buildStoryStateSummary(nil); got != "" {
		t.Errorf("nil store 应trả về空串，得 %q", got)
	}
}

func TestBuildStoryStateSummary_Populated(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Init(); err != nil {
		t.Fatal(err)
	}
	if err := st.Progress.Init("影之诗", 100); err != nil {
		t.Fatal(err)
	}
	p, _ := st.Progress.Load()
	p.CompletedChapters = []int{1, 2, 3}
	p.TotalWordCount = 12000
	if err := st.Progress.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := st.Outline.SaveCompass(domain.StoryCompass{
		EndingDirection: "主角登临绝巅",
		OpenThreads: []string{"师门血仇chưa报"},
		EstimatedScale: "预计 4-6 tập",
	}); err != nil {
		t.Fatal(err)
	}

	got := buildStoryStateSummary(st)
	for _, want := range []string{"影之诗", "đãhoàn thành 3 章", "下一章为第 4 章", "主角登临绝巅", "师门血仇chưa报", "预计 4-6 tập"} {
		if !strings.Contains(got, want) {
			t.Errorf("tóm tắt应含 %q，实际:\n%s", want, got)
		}
	}
}
