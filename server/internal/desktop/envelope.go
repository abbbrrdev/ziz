package desktop

import "encoding/json"

// Envelope is agent-desktop's JSON output for every command — see задача 44
// and https://github.com/vercel-labs/agent-desktop. Ziz's server never
// parses more of it than it needs to drive the tool-calling loop; the rest
// travels through Result.Envelope to the model as-is.
type Envelope struct {
	Version string          `json:"version"`
	OK      bool            `json:"ok"`
	Command string          `json:"command"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   *EnvelopeError  `json:"error,omitempty"`
}

type EnvelopeError struct {
	Code        string       `json:"code"`
	Message     string       `json:"message"`
	Disposition *Disposition `json:"disposition,omitempty"`
}

type Disposition struct {
	Retry string `json:"retry,omitempty"` // safe | unsafe | backoff
}

// Error codes that change the runner's control flow (задача 44, п.3). The
// rest (PERM_DENIED, ELEMENT_NOT_FOUND, APP_NOT_FOUND, ...) are surfaced to
// the model as plain tool errors without special handling.
const (
	ErrStaleRef        = "STALE_REF"
	ErrAmbiguousTarget = "AMBIGUOUS_TARGET"
)

// RetrySafe reports whether agent-desktop says the failed command may be
// retried as is. Per their docs: "Retry a failed command only when
// error.disposition.retry is safe."
func (e *EnvelopeError) RetrySafe() bool {
	return e != nil && e.Disposition != nil && e.Disposition.Retry == "safe"
}

// ParseEnvelope decodes a desk Result's raw envelope. A decode failure is
// reported as its own EnvelopeError rather than a Go error, so callers that
// always expect *some* envelope (even a synthetic one) don't need a second
// error-handling path.
func ParseEnvelope(raw json.RawMessage) Envelope {
	var e Envelope
	if len(raw) == 0 {
		return Envelope{OK: false, Error: &EnvelopeError{Code: "INTERNAL", Message: "компьютер не вернул ответ agent-desktop"}}
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		return Envelope{OK: false, Error: &EnvelopeError{Code: "INTERNAL", Message: "не удалось разобрать ответ agent-desktop: " + err.Error()}}
	}
	return e
}

// treeNode is one element of a snapshot's accessibility tree (data.tree).
// Bounds is populated only when the snapshot was requested with
// --include-bounds (ask.go's point_at path; the main runner loop doesn't
// need it and skips the flag to keep snapshots smaller).
type treeNode struct {
	Role             string     `json:"role"`
	Name             string     `json:"name"`
	Value            string     `json:"value,omitempty"`
	RefID            string     `json:"ref_id,omitempty"`
	AvailableActions []string   `json:"available_actions,omitempty"`
	Bounds           *Bounds    `json:"bounds,omitempty"`
	Children         []treeNode `json:"children,omitempty"`
}

type Bounds struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Center returns the midpoint of b, where agent-desktop's own pointer
// commands would click.
func (b Bounds) Center() (x, y float64) {
	return b.X + b.Width/2, b.Y + b.Height/2
}

type snapshotData struct {
	App        string   `json:"app"`
	SnapshotID string   `json:"snapshot_id"`
	RefCount   int      `json:"ref_count"`
	Complete   bool     `json:"complete"`
	Tree       treeNode `json:"tree"`
}

// parseSnapshot decodes a successful snapshot envelope's data field.
func parseSnapshot(e Envelope) (snapshotData, bool) {
	if !e.OK || e.Command != "snapshot" || len(e.Data) == 0 {
		return snapshotData{}, false
	}
	var s snapshotData
	if json.Unmarshal(e.Data, &s) != nil {
		return snapshotData{}, false
	}
	return s, true
}

// flatten returns every node that carries a ref — the only ones a command
// can target — in depth-first order, up to limit nodes (0 = unlimited).
// limit exists so an enormous accessibility tree (a loaded web page, a
// spreadsheet) can't blow up the prompt; see ZIZ_DESKTOP_SNAPSHOT_MAX_NODES.
func flatten(root treeNode, limit int) []treeNode {
	var out []treeNode
	var walk func(n treeNode)
	walk = func(n treeNode) {
		if limit > 0 && len(out) >= limit {
			return
		}
		if n.RefID != "" {
			out = append(out, n)
		}
		for _, c := range n.Children {
			if limit > 0 && len(out) >= limit {
				return
			}
			walk(c)
		}
	}
	walk(root)
	return out
}
