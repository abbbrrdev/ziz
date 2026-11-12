package app

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// callcenter is one entry of data/callcenters.json — the hand-maintained
// list of organisations' call-centre numbers hold_for_me may dial by name
// («дозвонись в Kaspi»). The file is NOT shipped with defaults: short
// service numbers (9999, 1414…) don't route through a SIP trunk, and
// guessing full city numbers would be worse than asking — see
// deploy/callcenters.example.json for the format.
type callcenter struct {
	Name    string   `json:"name"`              // «Kaspi»
	Phone   string   `json:"phone"`             // full number the trunk can dial, +7…
	Aliases []string `json:"aliases,omitempty"` // «каспи», «kaspi bank»
}

// loadCallcenters reads data/callcenters.json; a missing file is simply an
// empty list (the model then needs an explicit number).
func loadCallcenters(dataDir string, log *slog.Logger) []callcenter {
	b, err := os.ReadFile(filepath.Join(dataDir, "callcenters.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		log.Warn("callcenters: read", "err", err)
		return nil
	}
	var list []callcenter
	if err := json.Unmarshal(b, &list); err != nil {
		log.Warn("callcenters: parse", "err", err)
		return nil
	}
	return list
}

// findCallcenter matches an organisation name against the list, case- and
// substring-insensitively («дозвонись в каспи» → «Kaspi»).
func findCallcenter(list []callcenter, query string) (callcenter, bool) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return callcenter{}, false
	}
	for _, c := range list {
		for _, name := range append([]string{c.Name}, c.Aliases...) {
			n := strings.ToLower(strings.TrimSpace(name))
			if n != "" && (strings.Contains(q, n) || strings.Contains(n, q)) {
				return c, true
			}
		}
	}
	return callcenter{}, false
}
