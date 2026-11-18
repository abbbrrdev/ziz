package desktop

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// historyEntry is one line of a device's short conversation history
// (задача "desktop ux round 2" п.2) — a clarifying answer like «Город
// Астана» arrives as its own independent /desktop/ask or /desktop/task
// request with no memory of what was asked; keeping the last few lines per
// device lets the classifier (Asker.Decide) and the planner
// (AgentDesktopRunner) reconnect it to the original request.
type historyEntry struct {
	text string
	at   time.Time
}

const (
	historyMaxEntries = 6
	historyMaxAge     = 10 * time.Minute
)

// trimHistory drops entries older than historyMaxAge and keeps only the
// last historyMaxEntries — a short memory on purpose, just enough to
// resolve "Город Астана" after Ziz's own "какой город?".
func trimHistory(h []historyEntry) []historyEntry {
	cut := time.Now().Add(-historyMaxAge)
	i := 0
	for i < len(h) && h[i].at.Before(cut) {
		i++
	}
	h = h[i:]
	if len(h) > historyMaxEntries {
		h = h[len(h)-historyMaxEntries:]
	}
	return h
}

// remember appends one line to a device's short conversation history.
func (h *Hub) remember(id, line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.conn(id)
	c.history = trimHistory(append(c.history, historyEntry{text: line, at: time.Now()}))
}

// recentContext renders a device's last few minutes of conversation as
// plain text for a prompt, oldest first; "" when there's nothing recent
// enough to matter.
func (h *Hub) recentContext(id string) string {
	h.mu.Lock()
	c := h.conn(id)
	entries := trimHistory(c.history)
	c.history = entries
	h.mu.Unlock()
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Недавний разговор на этом компьютере (от старых к новым):\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "- %s\n", e.text)
	}
	return b.String()
}

type stepCounterKey struct{}

// WithStepCounter attaches a counter a Runner may update with its current
// step number (задача "desktop ux round 2" п.6) — kept out of the Runner
// interface itself so OpenAIRunner/DispatchRunner/tests don't need to
// change shape; a Runner that never updates it just leaves the log's
// "steps" at 0.
func WithStepCounter(ctx context.Context, n *int) context.Context {
	return context.WithValue(ctx, stepCounterKey{}, n)
}

func stepCounterFrom(ctx context.Context) *int {
	n, _ := ctx.Value(stepCounterKey{}).(*int)
	return n
}
