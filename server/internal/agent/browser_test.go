package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/task"
)

type fakeBrowser struct {
	owner, taskID, instruction string
	site                       string
	stopped                    bool
	confirmOK, confirmed       bool
	confirmOwner               string
}

func (f *fakeBrowser) Start(_ context.Context, owner, taskID, instruction string, confirmed bool) (string, error) {
	f.owner, f.taskID, f.instruction = owner, taskID, instruction
	f.confirmed = confirmed
	return "session-1", nil
}
func (f *fakeBrowser) StartAt(ctx context.Context, owner, taskID, instruction, site string, confirmed bool) (string, error) {
	f.site = site
	return f.Start(ctx, owner, taskID, instruction, confirmed)
}
func (f *fakeBrowser) Stop(owner string) bool { f.stopped = owner == f.owner; return f.stopped }
func (f *fakeBrowser) Confirm(owner, taskID string) bool {
	return f.confirmOK && (f.confirmOwner == "" || f.confirmOwner == owner)
}

type activeBrowserError struct{ id string }

func (e activeBrowserError) Error() string             { return "browser task is already running" }
func (e activeBrowserError) ExistingSessionID() string { return e.id }

type alreadyRunningBrowser struct{}

func (alreadyRunningBrowser) Start(context.Context, string, string, string, bool) (string, error) {
	return "session-live", activeBrowserError{id: "session-live"}
}
func (alreadyRunningBrowser) StartAt(context.Context, string, string, string, string, bool) (string, error) {
	return "session-live", activeBrowserError{id: "session-live"}
}
func (alreadyRunningBrowser) Stop(string) bool            { return false }
func (alreadyRunningBrowser) Confirm(string, string) bool { return false }

func TestWebTaskStartsAndLinksToTask(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	f := &fakeBrowser{}
	a.SetBrowser(f)
	created := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "c", Name: "task_create", Input: json.RawMessage(`{"goal":"Купить билеты"}`)})
	var taskOut struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(created.Content), &taskOut); err != nil || taskOut.ID == "" {
		t.Fatalf("task create: %s %v", created.Content, err)
	}
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1", taskID: taskOut.ID}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(`{"instruction":"выбери сеанс","site":"kino.kz"}`)})
	if got.IsError || f.taskID != taskOut.ID || f.owner != "tg:1" || f.site != "https://kino.kz" || f.instruction != "выбери сеанс" {
		t.Fatalf("web_task: %+v; browser=%+v", got, f)
	}
	linked, ok := a.tasks.FindByLink(task.LinkBrowser, "session-1")
	if !ok || linked.ID != taskOut.ID {
		t.Fatalf("browser link missing: %+v %v", linked, ok)
	}
}

// TestWebTaskRequiresExplicitChatApprovalForBooking also covers
// docs/security-audit-2026-11.md #9: confirmed:true in the model's OWN
// arguments proves nothing — only tc.confirmed, set exclusively by
// Agent.RunConfirmedTool after a verified Да, may approve a resume.
func TestWebTaskRequiresExplicitChatApprovalForBooking(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeBrowser{confirmOK: true}
	a.SetBrowser(f)
	input := json.RawMessage(`{"instruction":"нажми забронировать","confirmed":true}`)
	blocked := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: input})
	if !blocked.IsError || f.owner != "" {
		t.Fatalf("a model-claimed confirmed:true without tc.confirmed was accepted: %+v", blocked)
	}
	approved, err := a.RunConfirmedTool(context.Background(), "web_task", "tg:1", "", input)
	if err != nil {
		t.Fatal(err)
	}
	if !f.confirmed {
		t.Fatalf("verified confirmation not forwarded: %+v browser=%+v", approved, f)
	}
}

// TestWebTaskConfirmRequiresBrowserAgreement covers the second,
// independent check: even with tc.confirmed true, a.browser.Confirm must
// also agree there's a live paused session to resume.
func TestWebTaskConfirmRequiresBrowserAgreement(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeBrowser{confirmOK: false}
	a.SetBrowser(f)
	input := json.RawMessage(`{"instruction":"нажми забронировать","confirmed":true}`)
	if _, err := a.RunConfirmedTool(context.Background(), "web_task", "tg:1", "", input); err == nil {
		t.Fatal("browser disagreeing there's a pending session must still refuse")
	}
	if f.owner != "" {
		t.Fatalf("browser=%+v", f)
	}
}

func TestGroupWebTaskConfirmationBelongsToRequestAuthor(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeBrowser{confirmOK: true, confirmOwner: "tg:author"}
	a.SetBrowser(f)
	message := &group.Message{Channel: "telegram", GroupID: "tgg:1", Author: group.Author{ID: "tg:other", Name: "Бек"}}
	got := a.runTool(context.Background(), toolCtx{handle: "tgg:1", group: message, author: message.Author}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(`{"instruction":"нажми забронировать","confirmed":true}`)})
	if !got.IsError || f.owner != "" {
		t.Fatalf("another participant confirmed action: %+v browser=%+v", got, f)
	}
}

func TestWebTaskReturnsActiveSessionWithoutStartingAnother(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetBrowser(alreadyRunningBrowser{})
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(`{"instruction":"открой kino.kz"}`)})
	if got.IsError || !strings.Contains(got.Content, `"session_id":"session-live"`) || !strings.Contains(got.Content, "already running") {
		t.Fatalf("duplicate web_task = %+v", got)
	}
}

func TestExplicitYesAcceptsClearConsentPrefix(t *testing.T) {
	for _, text := range []string{
		"да",
		"Да, записывай на 14:00",
		"да, бронируй",
		"подтверждаю, оформляй",
		"согласен, нажимай",
	} {
		if !explicitYes(text) {
			t.Errorf("explicitYes(%q) = false", text)
		}
	}
}

func TestExplicitYesRejectsNegationAndNonConsent(t *testing.T) {
	for _, text := range []string{
		"да нет",
		"да, нет",
		"да, не надо",
		"не надо",
		"подтверждаю, нет",
		"давай потом",
	} {
		if explicitYes(text) {
			t.Errorf("explicitYes(%q) = true", text)
		}
	}
}

func TestWebTaskRejectsOtherOwnersTask(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTasks(newTestTasks(t))
	f := &fakeBrowser{}
	a.SetBrowser(f)
	created := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "c", Name: "task_create", Input: json.RawMessage(`{"goal":"личное дело"}`)})
	var taskOut struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal([]byte(created.Content), &taskOut)
	got := a.runTool(context.Background(), toolCtx{handle: "tg:2"}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(`{"instruction":"x","task_id":"` + taskOut.ID + `"}`)})
	if !got.IsError || f.owner != "" {
		t.Fatalf("foreign task accepted: %+v", got)
	}
}
