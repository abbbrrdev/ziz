package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

// textAndToolResp builds one model response carrying both a short "thought"
// text block and a tool call — задача 46 п.1: the model is asked to say one
// line before every tool call, in the same turn as the call itself.
func textAndToolResp(thought, id, name, args string) *claude.Response {
	return &claude.Response{Content: []claude.Block{
		{Type: "text", Text: thought},
		{Type: "tool_use", ID: id, Name: name, Input: json.RawMessage(args)},
	}}
}

func TestAgentDesktopRunnerAttachesThoughtToDeskJob(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		textAndToolResp("Вижу окно Finder, нажимаю кнопку «Открыть».", "1", "click", `{"ref":"@s1:e1"}`),
		textResp("Нажал."),
	}}
	hands := &fakeDeskHands{envelopes: map[string][]string{
		"snapshot": {simpleSnapshotEnvelope("Finder", elementJSON("@s1:e1", "button", "Открыть"))},
	}}
	r := NewAgentDesktopRunner(llm, "test-model")
	if _, err := r.Run(context.Background(), "открой файл", hands, Info{AgentDesktop: true}); err != nil {
		t.Fatal(err)
	}
	var got string
	for _, j := range hands.jobs {
		if j.Command == "click" {
			got = j.Thought
		}
	}
	if got != "Вижу окно Finder, нажимаю кнопку «Открыть»." {
		t.Fatalf("click Job.Thought = %q, want the model's text for that step", got)
	}
}

func TestAgentDesktopRunnerLogsStepsAndRedactsTypedText(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		textAndToolResp("Печатаю комментарий в поле.", "1", "type", `{"ref":"@s1:e1","text":"secret123"}`),
		textResp("Готово."),
	}}
	hands := &fakeDeskHands{envelopes: map[string][]string{
		"snapshot": {simpleSnapshotEnvelope("Форма", elementJSON("@s1:e1", "textfield", "Комментарий"))},
	}}
	r := NewAgentDesktopRunner(llm, "test-model")
	var buf bytes.Buffer
	r.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := r.Run(context.Background(), "заполни форму", hands, Info{AgentDesktop: true}); err != nil {
		t.Fatal(err)
	}
	logText := buf.String()
	if strings.Contains(logText, "secret123") {
		t.Fatalf("log must never contain the typed text, got: %q", logText)
	}
	if !strings.Contains(logText, "скрыто") {
		t.Fatalf("log should note the redacted input length, got: %q", logText)
	}
	if !strings.Contains(logText, "Печатаю комментарий") {
		t.Fatalf("log should include the model's thought, got: %q", logText)
	}
	if !strings.Contains(logText, "cmd=type") {
		t.Fatalf("log should name the command, got: %q", logText)
	}
	if !strings.Contains(logText, "snapshot_elements=") {
		t.Fatalf("log should include the snapshot size, got: %q", logText)
	}
	if strings.Contains(logText, `"tree"`) || strings.Contains(logText, "ref_id") {
		t.Fatalf("log must never dump the raw element tree, got: %q", logText)
	}
}

func TestAgentDesktopRunnerLogsDeclinedConfirmWithoutStdin(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		textAndToolResp("Вижу кнопку оплаты.", "1", "click", `{"ref":"@s1:e1"}`),
	}}
	hands := &fakeDeskHands{
		envelopes: map[string][]string{
			"snapshot": {simpleSnapshotEnvelope("Bank", elementJSON("@s1:e1", "button", "Оплатить"))},
		},
		confirmOK: false,
	}
	r := NewAgentDesktopRunner(llm, "test-model")
	var buf bytes.Buffer
	r.Log = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := r.Run(context.Background(), "оплати счёт", hands, Info{AgentDesktop: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Вижу кнопку оплаты") {
		t.Fatalf("log should still note the thought for a declined confirm, got: %q", buf.String())
	}
}

func TestAgentDesktopRunnerNoLogWithoutLogger(t *testing.T) {
	// Log is nil by default (NewAgentDesktopRunner) — must not panic.
	llm := &fakeLLM{responses: []*claude.Response{
		toolCallResp("1", "click", `{"ref":"@s1:e1"}`),
		textResp("Готово."),
	}}
	hands := &fakeDeskHands{envelopes: map[string][]string{
		"snapshot": {simpleSnapshotEnvelope("App", elementJSON("@s1:e1", "button", "Кнопка"))},
	}}
	r := NewAgentDesktopRunner(llm, "test-model")
	if _, err := r.Run(context.Background(), "нажми", hands, Info{AgentDesktop: true}); err != nil {
		t.Fatal(err)
	}
}
