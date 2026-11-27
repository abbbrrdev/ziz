package codeagent

import (
	"context"
	"errors"
	"testing"
	"time"
)

// fakeExec is the device-side CLI run, faked for tests («desktop-адаптер с
// фейковым исполнителем»): internal/app would really wire this to
// internal/desktop's Hub, which ships the work to the Mac/Windows app.
type fakeExec struct {
	outcome ExecOutcome
	err     error
	delay   time.Duration
	calls   []ExecRequest
}

func (f *fakeExec) Run(ctx context.Context, req ExecRequest) (ExecOutcome, error) {
	f.calls = append(f.calls, req)
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return ExecOutcome{}, ctx.Err()
		}
	}
	return f.outcome, f.err
}

type fakePush struct {
	url   string
	err   error
	calls int
}

func (f *fakePush) Push(ctx context.Context, req ExecRequest, remote string) (string, error) {
	f.calls++
	return f.url, f.err
}

func allowOnly(device, dir, label string) DeviceCheck {
	return func(owner, d, p string) (string, bool, error) {
		if d != device || p != dir {
			return "", false, errors.New("папка «" + p + "» не в белом списке этого компьютера")
		}
		return label, true, nil
	}
}

func waitTerminal(t *testing.T, r *DesktopRunner, owner, id string) Result {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		res, err := r.Status(context.Background(), owner, id)
		if err != nil {
			t.Fatal(err)
		}
		if res.State != StateRunning {
			return res
		}
		if time.Now().After(deadline) {
			t.Fatalf("task %s never left running", id)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestDesktopRunnerWhitelist(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{}
	r := &DesktopRunner{Store: store, Exec: exec, Allowed: allowOnly("mac1", "/Users/r/ziz", "Мой Mac")}

	if _, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Device: "mac1", Dir: "/etc", Text: "x"}); err == nil {
		t.Fatal("folder outside the whitelist must be rejected")
	}
	if len(exec.calls) != 0 {
		t.Fatalf("exec must not run for a disallowed folder: %v", exec.calls)
	}
}

func TestDesktopRunnerHappyPathAndPush(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{outcome: ExecOutcome{Diff: "1 file changed", Remote: "git@github.com:rauan/ziz.git"}}
	push := &fakePush{url: "https://github.com/rauan/ziz/pull/9"}
	r := &DesktopRunner{Store: store, Exec: exec, Push: push, Allowed: allowOnly("mac1", "/Users/r/ziz", "Мой Mac")}

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Codex, Device: "mac1", Dir: "/Users/r/ziz", Text: "добавь тест"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Branch == "" || res.State != StateRunning {
		t.Fatalf("start result = %+v", res)
	}

	final := waitTerminal(t, r, "tg:1", res.ID)
	if final.State != StateReady || final.Diff != "1 file changed" {
		t.Fatalf("after exec: %+v", final)
	}
	if len(exec.calls) != 1 || exec.calls[0].Branch != res.Branch || exec.calls[0].Dir != "/Users/r/ziz" {
		t.Fatalf("exec called with %+v", exec.calls)
	}

	// pushing before "да" from a human is exactly what ConfirmPush gates on:
	// nothing pushes until this is called, and it can only be called once the
	// diff is ready.
	if push.calls != 0 {
		t.Fatalf("must not push before confirmation: %d calls", push.calls)
	}
	pushed, err := r.ConfirmPush(context.Background(), "tg:1", res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pushed.State != StateDone || pushed.PRURL != "https://github.com/rauan/ziz/pull/9" || push.calls != 1 {
		t.Fatalf("after push: %+v, calls=%d", pushed, push.calls)
	}
	if _, err := r.ConfirmPush(context.Background(), "tg:1", res.ID); err == nil {
		t.Fatal("pushing an already-done task twice should error")
	}
}

func TestDesktopRunnerTimeout(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{delay: time.Second, outcome: ExecOutcome{Diff: "x"}}
	r := &DesktopRunner{Store: store, Exec: exec, Timeout: 20 * time.Millisecond, Allowed: allowOnly("mac1", "/d", "Мой Mac")}

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Device: "mac1", Dir: "/d", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTerminal(t, r, "tg:1", res.ID)
	if final.State != StateFailed {
		t.Fatalf("a run past its timeout should fail, got %+v", final)
	}
}

func TestDesktopRunnerCancel(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{delay: time.Second, outcome: ExecOutcome{Diff: "x"}}
	r := &DesktopRunner{Store: store, Exec: exec, Allowed: allowOnly("mac1", "/d", "Мой Mac")}

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Device: "mac1", Dir: "/d", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(context.Background(), "tg:1", res.ID); err != nil {
		t.Fatal(err)
	}
	st, err := r.Status(context.Background(), "tg:1", res.ID)
	if err != nil || st.State != StateCancelled {
		t.Fatalf("status after cancel = %+v, %v", st, err)
	}
	// the exec goroutine, once it does finish, must not overwrite the
	// cancelled state back to failed/ready.
	time.Sleep(50 * time.Millisecond)
	st, _ = r.Status(context.Background(), "tg:1", res.ID)
	if st.State != StateCancelled {
		t.Fatalf("cancelled state got clobbered: %+v", st)
	}
	if _, err := r.ConfirmPush(context.Background(), "tg:1", res.ID); err == nil {
		t.Fatal("pushing a cancelled task should error")
	}
}

func TestDesktopRunnerEmptyDiffFails(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{outcome: ExecOutcome{}}
	r := &DesktopRunner{Store: store, Exec: exec, Allowed: allowOnly("mac1", "/d", "Мой Mac")}
	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Device: "mac1", Dir: "/d", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTerminal(t, r, "tg:1", res.ID)
	if final.State != StateFailed {
		t.Fatalf("an empty diff should be reported as failed, not silently ready: %+v", final)
	}
}

// Cursor has no sandbox for its CLI (cursor-agent -p --force runs arbitrary
// shell commands without asking) — desktop mode must refuse it outright and
// never dispatch to the device; GitHub mode (@cursor mention) is unaffected.
func TestDesktopRunnerRefusesCursor(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{outcome: ExecOutcome{Diff: "x"}}
	r := &DesktopRunner{Store: store, Exec: exec, Allowed: allowOnly("mac1", "/d", "Мой Mac")}
	if _, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Cursor, Device: "mac1", Dir: "/d", Text: "x"}); err == nil {
		t.Fatal("cursor in desktop mode should be refused")
	}
	if len(exec.calls) != 0 {
		t.Fatalf("exec must never run for cursor in desktop mode: %v", exec.calls)
	}
}

// «секрет в staged → отказ»: the device itself refuses to commit (it can see
// file contents, Ziz never does) and reports why; the task must fail, not
// quietly succeed with an empty/garbage diff, and push must never be called.
func TestDesktopRunnerBlockedBySecretScan(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	exec := &fakeExec{outcome: ExecOutcome{Blocked: true, Reasons: []string{"id_rsa: похоже на приватный ключ (имя файла)"}}}
	push := &fakePush{url: "https://github.com/rauan/ziz/pull/1"}
	r := &DesktopRunner{Store: store, Exec: exec, Push: push, Allowed: allowOnly("mac1", "/d", "Мой Mac")}

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Device: "mac1", Dir: "/d", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	final := waitTerminal(t, r, "tg:1", res.ID)
	if final.State != StateFailed || final.Error == "" {
		t.Fatalf("a blocked commit should fail with a reason, got %+v", final)
	}
	if _, err := r.ConfirmPush(context.Background(), "tg:1", res.ID); err == nil {
		t.Fatal("pushing a blocked (failed) task should error")
	}
	if push.calls != 0 {
		t.Fatalf("push must never be called after a blocked commit: %d calls", push.calls)
	}
}

// «ветка не ziz/* → отказ»: ConfirmPush must refuse to push anything whose
// branch doesn't carry the server-generated ziz/ prefix, even if some other
// bug let a row reach StateReady with a different branch name.
func TestDesktopRunnerConfirmPushRejectsNonZizBranch(t *testing.T) {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	row, err := store.Create(Row{Owner: "tg:1", Mode: ModeDesktop, Agent: Claude, Task: "x", State: StateReady,
		Device: "mac1", Dir: "/d", Branch: "main", Diff: "1 file changed"})
	if err != nil {
		t.Fatal(err)
	}
	push := &fakePush{url: "https://github.com/rauan/ziz/pull/1"}
	r := &DesktopRunner{Store: store, Push: push}
	if _, err := r.ConfirmPush(context.Background(), "tg:1", row.ID); err == nil {
		t.Fatal("pushing a non-ziz/ branch should be refused")
	}
	if push.calls != 0 {
		t.Fatalf("push must never be called for a non-ziz/ branch: %d calls", push.calls)
	}
}

// «нормальный случай → commit+push» is already covered end-to-end by
// TestDesktopRunnerHappyPathAndPush above (ziz/ branch, clean diff, push
// succeeds only after ConfirmPush).

func TestStoreWarned(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if s.Warned("tg:1", "mac1", Claude) {
		t.Fatal("should not be warned yet")
	}
	if err := s.MarkWarned("tg:1", "mac1", Claude); err != nil {
		t.Fatal(err)
	}
	if !s.Warned("tg:1", "mac1", Claude) {
		t.Fatal("should be warned now")
	}
	if s.Warned("tg:1", "mac1", Codex) {
		t.Fatal("warning for one agent must not leak to another")
	}
	s2, err := OpenStore(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if !s2.Warned("tg:1", "mac1", Claude) {
		t.Fatal("warning should survive a reload")
	}
}
