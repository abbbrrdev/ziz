package mobileapi

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// ErrSkillUnavailable is returned by SetEnabled when a skill that is off at
// the server/config level is asked to turn on for one person — "выключенный
// навык глобально включить нельзя" (docs/tasks/48-mobile-api.md point 5).
var ErrSkillUnavailable = errors.New("Этот навык пока недоступен")

// SkillDef describes one of Ziz's real capabilities, assembled by
// internal/app from the live config and that person's connections (Google,
// etc.) — see (*app).mobileSkillDefs. GloballyEnabled is false when the
// underlying ZIZ_* feature flag is off; a person can only toggle a skill
// that is globally available.
type SkillDef struct {
	ID              string
	Title           string
	Subtitle        string
	Icon            string
	Color           string
	Section         string // "catalog" | "community"
	GloballyEnabled bool
}

type skillsDisk struct {
	// Overrides[handle][skillID] is this person's own choice, layered over
	// GloballyEnabled. Only skills a person has touched appear here — most
	// people never do, so most never get an entry.
	Overrides map[string]map[string]bool `json:"overrides"`
}

// SkillsStore persists each person's personal on/off choice for a skill,
// layered over the global feature flags reported by SkillDef.GloballyEnabled.
// The switches themselves are low-sensitivity, but the map is keyed by
// handle (a phone number/Telegram id) — encrypted for consistency with
// every other file under data/mobile/ and to keep that identifier off disk
// in the open (docs/security-audit-2026-11.md №12).
type SkillsStore struct {
	mu   sync.Mutex
	path string
	dir  string
	key  []byte
	d    skillsDisk
}

// OpenSkillsStore creates or opens data/mobile/skills.json.
func OpenSkillsStore(dataDir string, key []byte) (*SkillsStore, error) {
	if err := crypt.RequireKey(key, "mobile/skills.json"); err != nil {
		return nil, err
	}
	dir := filepath.Join(dataDir, "mobile")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &SkillsStore{path: filepath.Join(dir, "skills.json"), dir: dir, key: append([]byte(nil), key...), d: skillsDisk{Overrides: map[string]map[string]bool{}}}
	backupDir := crypt.PreEncryptBackupDir(dataDir, time.Now())
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "mobile-skills", backupDir, &s.d); err != nil {
		return nil, fmt.Errorf("mobile/skills.json: %w", err)
	}
	if s.d.Overrides == nil {
		s.d.Overrides = map[string]map[string]bool{}
	}
	return s, nil
}

func (s *SkillsStore) saveLocked() error {
	return crypt.SaveJSON(s.path, s.key, "mobile-skills", s.d)
}

// enabledLocked is a skill's effective state for handle: the person's own
// choice if they ever set one, otherwise whatever the server reports.
func (s *SkillsStore) enabledLocked(handle string, def SkillDef) bool {
	if v, ok := s.d.Overrides[handle][def.ID]; ok {
		return v && def.GloballyEnabled
	}
	return def.GloballyEnabled
}

// Enabled reports def's effective state for handle — the single-skill form
// of Build, used by internal/agent's per-message prompt/tool gating
// (agent.SkillGate) so it doesn't need a whole rendered list just to check
// one id.
func (s *SkillsStore) Enabled(handle string, def SkillDef) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.enabledLocked(handle, def)
}

// Build renders defs for handle as the mobile Skill list.
func (s *SkillsStore) Build(handle string, defs []SkillDef) []Skill {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Skill, len(defs))
	for i, def := range defs {
		out[i] = Skill{
			ID: def.ID, Title: def.Title, Subtitle: def.Subtitle, Icon: def.Icon, Color: def.Color,
			Section: def.Section, Enabled: s.enabledLocked(handle, def),
		}
	}
	return out
}

// SetEnabled applies handle's personal choice for skillID, provided it is
// still globally available when turning it on. It returns the skill's new
// state for the response body.
func (s *SkillsStore) SetEnabled(handle, skillID string, enabled bool, defs []SkillDef) (Skill, error) {
	var def *SkillDef
	for i := range defs {
		if defs[i].ID == skillID {
			def = &defs[i]
			break
		}
	}
	if def == nil {
		return Skill{}, errors.New("неизвестный навык")
	}
	if enabled && !def.GloballyEnabled {
		return Skill{}, ErrSkillUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.d.Overrides[handle] == nil {
		s.d.Overrides[handle] = map[string]bool{}
	}
	s.d.Overrides[handle][skillID] = enabled
	if err := s.saveLocked(); err != nil {
		return Skill{}, err
	}
	return Skill{ID: def.ID, Title: def.Title, Subtitle: def.Subtitle, Icon: def.Icon, Color: def.Color, Section: def.Section, Enabled: enabled}, nil
}

// DeleteOwner forgets handle's personal skill choices.
func (s *SkillsStore) DeleteOwner(handle string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.d.Overrides[handle]; !ok {
		return 0, nil
	}
	delete(s.d.Overrides, handle)
	return 1, s.saveLocked()
}
