package host

import (
	"context"
	"strings"
	"testing"

	"github.com/ainovel-vi/ainovel-cli/internal/domain"
	"github.com/ainovel-vi/ainovel-cli/internal/host/imp"
	"github.com/ainovel-vi/ainovel-cli/internal/store"
)

// newFlagTestHost tạo một Host tối thiểu, chỉ đủ điều khiển state machine cờ cocreating và guard độc quyền.
// emitEvent dùng recover + select non-blocking, channel events có buffer là đủ, không cần coordinator/observer.
// Nhánh running của PauseForCoCreate sẽ gọi coordinator.Abort (tái dùng đường tạm dừng Esc đã xác minh),
// không nằm trong unit test này; đây chỉ bao phủ logic non-running và flag/guard không phụ thuộc coordinator.
func newFlagTestHost(lc lifecycle, cocreating bool) *Host {
	return &Host{
		lifecycle:  lc,
		cocreating: cocreating,
		events:     make(chan Event, 16),
	}
}

func TestPauseForCoCreate_NonRunningSetsFlag(t *testing.T) {
	h := newFlagTestHost(lifecycleIdle, false)
	if !h.PauseForCoCreate() {
		t.Fatal("trạng thái idle phải cho phép vào co-create giai đoạn")
	}
	if !h.cocreating {
		t.Error("sau khi vào, cocreating phải true")
	}
	if h.lifecycle != lifecycleIdle {
		t.Errorf("vào ở non-running không nên đổi lifecycle, được %s", h.lifecycle)
	}
}

func TestPauseForCoCreate_RejectsCompleted(t *testing.T) {
	h := newFlagTestHost(lifecycleCompleted, false)
	if h.PauseForCoCreate() {
		t.Error("sau khi toàn bộ hoàn thành không nên cho phép vào co-create giai đoạn")
	}
	if h.cocreating {
		t.Error("sau khi từ chối không nên set cờ cocreating")
	}
}

func TestPauseForCoCreate_RejectsReentrant(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	if h.PauseForCoCreate() {
		t.Error("đang trong co-create phải từ chối nhập lại")
	}
}

func TestCancelCoCreate_ClearsFlag(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	h.CancelCoCreate()
	if h.cocreating {
		t.Error("sau khi hủy, cocreating phải được xóa")
	}
	if h.lifecycle != lifecyclePaused {
		t.Errorf("hủy không nên đổi lifecycle, được %s", h.lifecycle)
	}
}

func TestCancelCoCreate_NoopWhenNotCocreating(t *testing.T) {
	h := newFlagTestHost(lifecycleRunning, false)
	h.CancelCoCreate() // không nên panic, không nên đổi trạng thái
	if h.cocreating || h.lifecycle != lifecycleRunning {
		t.Error("CancelCoCreate ở trạng thái không co-create phải là no-op")
	}
}

func TestResumeFromCoCreate_RejectsEmptyDraft(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, true)
	if err := h.ResumeFromCoCreate("   "); err == nil {
		t.Fatal("draft rỗng phải báo lỗi")
	}
	if !h.cocreating {
		t.Error("draft rỗng trả về trước khi xóa cờ, cocreating phải giữ true")
	}
}

func TestResumeFromCoCreate_RejectsWhenNotCocreating(t *testing.T) {
	h := newFlagTestHost(lifecyclePaused, false)
	err := h.ResumeFromCoCreate("## Hướng tiếp theo\n- Vào tập thứ hai")
	if err == nil || !strings.Contains(err.Error(), "not in co-create") {
		t.Fatalf("trạng thái không co-create phải báo not in co-create, được %v", err)
	}
}

func TestGuardExclusive(t *testing.T) {
	cases := []struct {
		name       string
		lc         lifecycle
		cocreating bool
		wantErr    string // rỗng=mong đợi được đi qua
	}{
		{"running", lifecycleRunning, false, "đang chạy"},
		{"cocreating", lifecyclePaused, true, "co-create giai đoạn"},
		{"idle free", lifecycleIdle, false, ""},
		{"paused free", lifecyclePaused, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newFlagTestHost(c.lc, c.cocreating)
			err := h.guardExclusive("nhập")
			if c.wantErr == "" {
				if err != nil {
					t.Fatalf("phải cho đi qua, được %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("phải chứa %q, được %v", c.wantErr, err)
			}
			if !strings.Contains(err.Error(), "nhập") {
				t.Errorf("thông báo lỗi phải mang action %q, được %v", "nhập", err)
			}
		})
	}
}

// TestStageCoCreate_OccupancyBlocksConcurrentEntries xác minh tất cả cổng độc quyền trong cửa sổ co-create bị chặn:
// import/start/resume/continue trong thời gian cocreating đều phải bị từ chối, bổ sung khoảng paused chỉ kiểm tra khoảng trống ==running.
func TestStageCoCreate_OccupancyBlocksConcurrentEntries(t *testing.T) {
	h := newFlagTestHost(lifecycleIdle, false)
	if !h.PauseForCoCreate() {
		t.Fatal("vào co-create giai đoạn thất bại")
	}

	if _, err := h.ImportFrom(context.Background(), imp.Options{}); err == nil {
		t.Error("ImportFrom trong cửa sổ co-create phải bị từ chối")
	}
	if err := h.StartPrepared("viết truyện mới"); err == nil {
		t.Error("StartPrepared trong cửa sổ co-create phải bị từ chối")
	}
	if _, err := h.Resume(); err == nil {
		t.Error("Resume trong cửa sổ co-create phải bị từ chối")
	}
	if err := h.Continue("tiếp tục viết"); err == nil {
		t.Error("Continue trong cửa sổ co-create phải bị từ chối")
	}

	// Thoát co-create thì chiếm dụng được giải tỏi (đây dùng Cancel; đường inject Resume cần coordinator, thuộc kiểm chứng tích hợp)
	h.CancelCoCreate()
	if h.cocreating {
		t.Fatal("sau khi thoát, cờ chiếm dụng phải được giải tỏi")
	}
}

func TestBuildStoryStateSummary_NilStore(t *testing.T) {
	if got := buildStoryStateSummary(nil); got != "" {
		t.Errorf("nil store phải trả về chuỗi rỗng, được %q", got)
	}
}

func TestBuildStoryStateSummary_Populated(t *testing.T) {
	dir := t.TempDir()
	st := store.NewStore(dir)
	if err := st.Init(); err != nil {
		t.Fatal(err)
	}
	if err := st.Progress.Init("Bài Thơ Bóng Tối", 100); err != nil {
		t.Fatal(err)
	}
	p, _ := st.Progress.Load()
	p.CompletedChapters = []int{1, 2, 3}
	p.TotalWordCount = 12000
	if err := st.Progress.Save(p); err != nil {
		t.Fatal(err)
	}
	if err := st.Outline.SaveCompass(domain.StoryCompass{
		EndingDirection: "nhân vật chính đăng lâm tuyệt đỉnh",
		OpenThreads:     []string{"thù môn phái chưa báo"},
		EstimatedScale:  "dự kiến 4-6 tập",
	}); err != nil {
		t.Fatal(err)
	}

	got := buildStoryStateSummary(st)
	for _, want := range []string{"Bài Thơ Bóng Tối", "đã hoàn thành 3 chuong", "chuong tiếp theo là chuong 4", "nhân vật chính đăng lâm tuyệt đỉnh", "thù môn phái chưa báo", "dự kiến 4-6 tập"} {
		if !strings.Contains(got, want) {
			t.Errorf("tóm tắt phải chứa %q, thực tế:\n%s", want, got)
		}
	}
}
