// Package codeagent lets Ziz hand a coding task to an external AI coding
// agent (OpenAI Codex, Claude Code, Cursor) instead of doing it itself —
// задача 28. Two ways to run a task:
//
//   - GitHubRunner: create a GitHub issue and mention the agent (@codex,
//     @claude, @cursor) so the agent's own GitHub integration picks it up
//     and opens a PR. No agent API key needed — only the person's GitHub
//     connector (internal/connector).
//   - DesktopRunner: run the agent's CLI (claude -p / codex exec /
//     cursor-agent) on the person's own computer through internal/desktop,
//     in a throwaway branch inside a folder the person explicitly
//     whitelisted; a human reviews the diff before anything is pushed.
//
// Either way Ziz never merges or pushes without an explicit "да" in chat.
package codeagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Agent is one of the coding agents Ziz can hand a task to.
type Agent string

const (
	Codex  Agent = "codex"
	Claude Agent = "claude"
	Cursor Agent = "cursor"
)

// mentions is how each agent's GitHub integration is triggered: a literal
// @-mention in an issue or comment. See docs/architecture/code-agents.md for
// the sources behind this (OpenAI/Anthropic/Cursor docs, checked 2026-11).
var mentions = map[Agent]string{Codex: "@codex", Claude: "@claude", Cursor: "@cursor"}

// installHints points at where the person connects the agent's GitHub
// integration, shown when Ziz can't tell whether it's already connected.
var installHints = map[Agent]string{
	Codex:  "в ChatGPT (Settings → Connectors → GitHub, chatgpt.com/codex) должен быть подключён этот репозиторий",
	Claude: "в репозитории должно быть установлено приложение GitHub App «Claude» (github.com/apps/claude)",
	Cursor: "в Cursor (Settings → Integrations → GitHub, cursor.com/dashboard) должен быть подключён этот репозиторий",
}

func ParseAgent(s string) (Agent, error) {
	a := Agent(strings.ToLower(strings.TrimSpace(s)))
	if _, ok := mentions[a]; !ok {
		return "", fmt.Errorf("агент %q пока не подключён к Ziz (из коробки — codex, claude, cursor)", s)
	}
	return a, nil
}

// Mode is which of the two ways a task runs.
type Mode string

const (
	ModeGitHub  Mode = "github"
	ModeDesktop Mode = "desktop"
)

// State is a task's place in its lifecycle.
type State string

const (
	StateRunning   State = "running" // github: waiting for the agent to react; desktop: CLI is running
	StateReady     State = "ready"   // desktop only: diff is ready, waiting for a "да" to push
	StateDone      State = "done"    // github: PR found; desktop: pushed, PR opened
	StateFailed    State = "failed"
	StateCancelled State = "cancelled"
)

func (s State) Terminal() bool { return s == StateDone || s == StateFailed || s == StateCancelled }

// Task is what the person asked for.
type Task struct {
	Owner  string // chat handle
	Agent  Agent
	Text   string // the task itself, in the person's words
	Repo   string // github mode: "owner/repo"
	Device string // desktop mode: internal/desktop device id
	Dir    string // desktop mode: folder inside that device's whitelist
}

// Result is a task's current state, enough to show the person.
type Result struct {
	ID      string
	Mode    Mode
	Agent   Agent
	State   State
	PRURL   string
	Branch  string
	Diff    string
	Summary string
	Error   string
}

// Runner is the common shape of both ways to run a task (задача 28: «два
// адаптера под интерфейс codeagent.Runner»).
type Runner interface {
	Start(ctx context.Context, t Task) (Result, error)
	Status(ctx context.Context, owner, id string) (Result, error)
	Cancel(ctx context.Context, owner, id string) error
}

func mention(a Agent) string { return mentions[a] }
func installHint(a Agent) string {
	if h, ok := installHints[a]; ok {
		return h
	}
	return "проверь, что у агента есть доступ к этому репозиторию"
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "ct" + hex.EncodeToString(b)
}

var errNotFound = errors.New("задача не найдена")
