// Package browserbase is a policy-enforcing adapter for Browserbase's hosted
// MCP browser. Browserbase tools are intentionally never exposed directly to
// the chat model: every navigation and action crosses this package first.
package browserbase

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/usage"
)

const (
	MCPURL          = "https://mcp.browserbase.com/mcp"
	DefaultMaxSteps = 12
	DefaultDaily    = 3
	SessionTimeout  = 15 * time.Minute
)

// Client is the small, fakeable part of an MCP client that Browserbase needs.
// The official hosted server exposes start, end, navigate, act, observe and
// extract; Manager validates all names before invoking them.
type Client interface {
	CallTool(context.Context, string, json.RawMessage) (string, error)
}

// AccessChecker honours site robots.txt and the known ToS block list. It is
// injected in tests; production uses internal/watch.CheckAccess.
type AccessChecker func(context.Context, string) (allowed bool, reason string, err error)

// Confirmation displays the exact prepared external action and a server-owned
// Yes/No choice. It must not execute the action itself. taskID is what a
// later StartAt(confirmed=true) must pass back unchanged to resume this
// exact session (docs/security-audit-2026-11.md #9) — see
// internal/app/browserbase.go.
type Confirmation func(ctx context.Context, owner, taskID, summary string) error

// Fetch reads a public page without performing any actions.
type Fetch func(context.Context, string) (string, error)

type Options struct {
	SecretKey        []byte
	Client           Client
	Fetch            Fetch
	ReadOnlyFallback bool
	DataDir          string
	MaxSteps         int
	DailySessions    int
	DenyDomains      []string
	OutreachMode     string
	Usage            *usage.Recorder
	CheckAccess      AccessChecker
	AskConfirmation  Confirmation
	Now              func() time.Time
}

type Outcome struct {
	ID, Owner, TaskID, GroupID string
	Text                       string
	HandoffURL                 string
	AwaitingConfirm            bool
	// Blocked: the site needs a login, password, CAPTCHA, code or payment
	// the browser must not enter; the app offers to order directly instead.
	Blocked bool
	Err     error
}

// AlreadyRunningError lets agent.web_task return the active task id without
// replacing it with a second browser session.
type AlreadyRunningError struct{ SessionID string }

func (e *AlreadyRunningError) Error() string             { return "browserbase task is already running" }
func (e *AlreadyRunningError) ExistingSessionID() string { return e.SessionID }

var (
	ErrNoPendingConfirmation = errors.New("browserbase: нет ожидающего подтверждения")
	ErrButtonConfirmation    = errors.New("browserbase: нужно подтверждение кнопкой")
)

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err == nil {
		return fmt.Sprintf("%x", b)
	}
	return fmt.Sprintf("bb-%d", time.Now().UnixNano())
}
