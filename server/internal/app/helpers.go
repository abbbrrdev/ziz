package app

import (
	"context"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/helpers"
)

// helperManager implements agent.HelperActions (задача 24): it builds the
// public /h/<slug> URL itself, the same idea as internal/sites.Result.URL,
// so the model never constructs a link by hand. It needs no dispatcher —
// only the proactive check-in ticker does, see helpers_checkin.go.
type helperManager struct {
	publicURL func() string
	perUser   func() int
	now       func() time.Time
	store     *helpers.Store
}

func newHelperManager(a *app) *helperManager {
	return &helperManager{
		publicURL: func() string { return a.cfg.PublicURL },
		perUser:   func() int { return a.cfg.HelpersPerUser },
		now:       a.now,
		store:     a.helpers,
	}
}

func (m *helperManager) CreateFromTemplate(_ context.Context, owner string, kind helpers.Kind) (helpers.Helper, string, error) {
	for _, t := range helpers.StarterTemplates() {
		if t.Kind != kind {
			continue
		}
		h := helpers.Helper{Owner: owner, Kind: t.Kind, Name: t.Name, Icon: t.Icon, Goal: t.Goal,
			Instructions: t.Instructions, CheckinTimes: t.CheckinTimes, Weekdays: t.Weekdays}
		created, err := m.store.Create(h, m.perUser())
		if err != nil {
			return helpers.Helper{}, "", err
		}
		return created, m.URL(created.Slug), nil
	}
	return helpers.Helper{}, "", fmt.Errorf("[internal note — do not quote, reply in the user's language] unknown template %q", kind)
}

func (m *helperManager) CreateCustom(_ context.Context, owner, name, icon, goal, instructions string, checkinTimes []string, weekdays []int) (helpers.Helper, string, error) {
	h, err := helpers.ValidateCustom(name, icon, goal, instructions, checkinTimes, weekdays)
	if err != nil {
		return helpers.Helper{}, "", err
	}
	h.Owner = owner
	created, err := m.store.Create(h, m.perUser())
	if err != nil {
		return helpers.Helper{}, "", err
	}
	return created, m.URL(created.Slug), nil
}

func (m *helperManager) List(owner string) []helpers.Helper { return m.store.List(owner) }

func (m *helperManager) URL(slug string) string { return m.publicURL() + "/h/" + slug }

func (m *helperManager) SetPaused(owner, id string, paused bool) error {
	return m.store.SetPaused(owner, id, paused)
}

func (m *helperManager) Delete(owner, id string) error { return m.store.Delete(owner, id) }

func (m *helperManager) Log(owner, id, text string, done bool) (helpers.Entry, error) {
	return m.store.AddEntry(owner, id, text, done, m.now())
}
