package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/task"
)

type fakeBrowser struct {
	owner, taskID, instruction string
	stopped                    bool
}

func (f *fakeBrowser) Start(_ context.Context, owner, taskID, instruction string) (string, error) {
	f.owner, f.taskID, f.instruction = owner, taskID, instruction
	return "session-1", nil
}
func (f *fakeBrowser) Stop(owner string) bool { f.stopped = owner == f.owner; return f.stopped }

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
	if got.IsError || f.taskID != taskOut.ID || f.owner != "tg:1" || f.instruction != "Открой сайт https://kino.kz. выбери сеанс" {
		t.Fatalf("web_task: %+v; browser=%+v", got, f)
	}
	linked, ok := a.tasks.FindByLink(task.LinkBrowser, "session-1")
	if !ok || linked.ID != taskOut.ID {
		t.Fatalf("browser link missing: %+v %v", linked, ok)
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
