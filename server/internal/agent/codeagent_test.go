package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

type fakeCodeAgents struct {
	warned    map[string]bool
	public    bool
	publicErr error
	starts    []CodeTaskRequest
	startInfo CodeTaskInfo
	startErr  error
}

func newFakeCodeAgents() *fakeCodeAgents { return &fakeCodeAgents{warned: map[string]bool{}} }

func (f *fakeCodeAgents) key(device, agent string) string { return device + "\x00" + agent }

func (f *fakeCodeAgents) Status(ctx context.Context, handle string) (CodeAgentsStatus, error) {
	return CodeAgentsStatus{}, nil
}

func (f *fakeCodeAgents) Start(ctx context.Context, handle string, req CodeTaskRequest) (CodeTaskInfo, error) {
	f.starts = append(f.starts, req)
	if f.startErr != nil {
		return CodeTaskInfo{}, f.startErr
	}
	if f.startInfo.ID == "" {
		return CodeTaskInfo{ID: "ct1", State: "running"}, nil
	}
	return f.startInfo, nil
}

func (f *fakeCodeAgents) Task(ctx context.Context, handle, id string) (CodeTaskInfo, error) {
	return CodeTaskInfo{ID: id}, nil
}

func (f *fakeCodeAgents) Cancel(ctx context.Context, handle, id string) error { return nil }

func (f *fakeCodeAgents) Push(ctx context.Context, handle, id string) (CodeTaskInfo, error) {
	return CodeTaskInfo{ID: id, State: "done"}, nil
}

func (f *fakeCodeAgents) AllowFolder(handle, device, dir string) (string, error) { return device, nil }

func (f *fakeCodeAgents) DeviceAgentWarned(handle, device, agent string) bool {
	return f.warned[f.key(device, agent)]
}

func (f *fakeCodeAgents) MarkDeviceAgentWarned(handle, device, agent string) error {
	f.warned[f.key(device, agent)] = true
	return nil
}

func (f *fakeCodeAgents) RepoPublic(ctx context.Context, handle, repo string) (bool, error) {
	return f.public, f.publicErr
}

// Desktop mode gets a one-time access warning before the regular per-task
// "да", and only Start on the third round (warning confirmed, then task
// confirmed) — this is the задача 28 follow-up: «Первый запуск каждого
// агента на этом Mac — одноразовое предупреждение в чате, с подтверждением».
func TestCodeTaskDesktopFirstRunWarning(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := newFakeCodeAgents()
	a.SetCodeAgents(fake)
	in := json.RawMessage(`{"agent":"claude","device":"Мой Mac","dir":"/Users/r/ziz","task":"добавь тест"}`)

	out, err := a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "поставь задачу"}, in)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := out.(map[string]any)
	if !ok || m["confirmation_required"] != true {
		t.Fatalf("expected a confirmation_required response, got %#v", out)
	}
	warning, _ := m["warning"].(string)
	if !strings.Contains(warning, "Первый запуск") {
		t.Fatalf("expected a first-run warning, got %q", warning)
	}
	if len(fake.starts) != 0 || fake.warned[fake.key("Мой Mac", "claude")] {
		t.Fatalf("must not start or mark warned before the human says yes: starts=%v warned=%v", fake.starts, fake.warned)
	}

	// says "да" to the warning: must mark it warned, but still must NOT
	// start the task yet — the regular per-task confirmation is separate.
	out, err = a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "да"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if !fake.warned[fake.key("Мой Mac", "claude")] {
		t.Fatal("warning should be marked confirmed")
	}
	m, ok = out.(map[string]any)
	if !ok || m["confirmation_required"] != true {
		t.Fatalf("expected the regular per-task confirmation next, got %#v", out)
	}
	if len(fake.starts) != 0 {
		t.Fatalf("still must not start after only the warning was confirmed: %v", fake.starts)
	}

	// says "да" again, to the regular confirmation: now it starts.
	out, err = a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "да"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.starts) != 1 || fake.starts[0].Device != "Мой Mac" {
		t.Fatalf("expected Start to run once with the device, got %v", fake.starts)
	}

	// a second task, same device+agent: no warning this time.
	in2 := json.RawMessage(`{"agent":"claude","device":"Мой Mac","dir":"/Users/r/ziz","task":"другая задача"}`)
	out, err = a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "поставь ещё одну"}, in2)
	if err != nil {
		t.Fatal(err)
	}
	m, ok = out.(map[string]any)
	if !ok || m["confirmation_required"] != true {
		t.Fatalf("expected the regular confirmation, got %#v", out)
	}
	if _, hasWarning := m["warning"]; hasWarning {
		t.Fatalf("a second task on the same device/agent must not repeat the access warning: %#v", m)
	}
}

// Cursor's CLI has no sandbox («cursor-agent -p --force» runs arbitrary
// shell without asking) — desktop mode must refuse it outright, with no
// confirmation dance and no call into CodeAgents at all.
func TestCodeTaskRefusesCursorOnDesktop(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := newFakeCodeAgents()
	a.SetCodeAgents(fake)
	in := json.RawMessage(`{"agent":"cursor","device":"Мой Mac","dir":"/Users/r/ziz","task":"x"}`)
	if _, err := a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "запусти cursor"}, in); err == nil {
		t.Fatal("cursor in desktop mode should be refused")
	}
	if len(fake.starts) != 0 {
		t.Fatalf("must not start: %v", fake.starts)
	}
	// GitHub mode for cursor is unaffected.
	in2 := json.RawMessage(`{"agent":"cursor","repo":"rauan/ziz","task":"x"}`)
	out, err := a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "запусти cursor в репо"}, in2)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := out.(map[string]any); !ok || m["confirmation_required"] != true {
		t.Fatalf("cursor via GitHub should still ask for the normal confirmation: %#v", out)
	}
}

// The GitHub-mode confirmation must warn when the repo is public, since the
// task text is about to become an issue anyone can read.
func TestCodeTaskWarnsOnPublicRepo(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := newFakeCodeAgents()
	fake.public = true
	a.SetCodeAgents(fake)
	in := json.RawMessage(`{"agent":"codex","repo":"rauan/ziz","task":"x"}`)
	out, err := a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "поставь codex задачу"}, in)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := out.(map[string]any)
	if !ok || m["confirmation_required"] != true {
		t.Fatalf("expected confirmation_required, got %#v", out)
	}
	warning, _ := m["warning"].(string)
	if !strings.Contains(warning, "публичный") {
		t.Fatalf("expected a public-repo warning, got %q", warning)
	}
}

func TestCodeTaskNoWarningOnPrivateRepo(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := newFakeCodeAgents()
	fake.public = false
	a.SetCodeAgents(fake)
	in := json.RawMessage(`{"agent":"codex","repo":"rauan/ziz","task":"x"}`)
	out, err := a.toolIndex["code_task"].run(context.Background(), a, toolCtx{handle: "tg:1", userText: "поставь codex задачу"}, in)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := out.(map[string]any)
	if !ok || m["confirmation_required"] != true {
		t.Fatalf("expected confirmation_required, got %#v", out)
	}
	if _, hasWarning := m["warning"]; hasWarning {
		t.Fatalf("a private repo must not get the public-repo warning: %#v", m)
	}
}
