package app

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/platonus"
	"github.com/rauan/ziz/internal/store"
)

// platonusCheckInterval is long compared to other proactive checks (gov,
// birthdays tick every minute) because each check launches a real headless
// Chromium and logs in — much heavier than reading a JSON file.
const platonusCheckInterval = 4 * time.Hour

// platonusManager implements agent.PlatonusAccount and also drives the
// periodic check in startPlatonus/watchPlatonus/tickPlatonus below. Kept as
// its own type (not methods directly on *app) so the agent-facing interface
// stays narrow and app.go doesn't need to know about internal/browser.
type platonusManager struct {
	store     *platonus.Store
	binary    string
	dataDir   string
	secretKey []byte
}

func newPlatonusManager(dataDir string, key []byte, binary string) (*platonusManager, error) {
	s, err := platonus.Open(dataDir, key)
	if err != nil {
		return nil, err
	}
	return &platonusManager{store: s, binary: binary, dataDir: dataDir, secretKey: key}, nil
}

// session opens a short-lived Chromium dedicated to Platonus, keyed
// separately from any web_task session for the same owner so the two
// features never share (or fight over) one Chrome profile.
func (m *platonusManager) session(ctx context.Context, owner string) (*browser.Session, error) {
	return browser.Start(ctx, m.binary, m.dataDir, "platonus:"+owner, m.secretKey)
}

func (m *platonusManager) Connect(ctx context.Context, owner, url, email, password string) (string, error) {
	sess, err := m.session(ctx, owner)
	if err != nil {
		return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't open browser: %w", err)
	}
	defer sess.Close()
	if err := platonus.Login(ctx, sess, url, email, password); err != nil {
		return "", err
	}
	text, hash, err := platonus.Snapshot(ctx, sess)
	if err != nil {
		return "", err
	}
	summary := summarizeSnapshot(text)
	if _, err := m.store.Set(ctx, owner, url, email, password); err != nil {
		return "", err
	}
	if _, err := m.store.MarkChecked(owner, hash, summary, time.Now()); err != nil {
		return "", err
	}
	return "[internal note — do not quote, reply in the user's language] Platonus connected. " + summary, nil
}

func (m *platonusManager) Status(owner string) (string, bool) {
	c, ok := m.store.Status(owner)
	if !ok {
		return "", false
	}
	if c.LastSummary == "" {
		return "[internal note — do not quote, reply in the user's language] connected, first check hasn't happened yet", true
	}
	return c.LastSummary, true
}

func (m *platonusManager) Disconnect(owner string) (bool, error) {
	return m.store.Clear(owner)
}

// check logs in with cred's saved password and records the result. changed
// reports whether the page looks different from the last check — the only
// signal worth waking the person up for (see platonus.Snapshot on why this
// isn't parsed into specific grades/exams yet).
func (m *platonusManager) check(ctx context.Context, cred platonus.Credential) (changed bool, summary string, err error) {
	sess, err := m.session(ctx, cred.Owner)
	if err != nil {
		return false, "", err
	}
	defer sess.Close()
	if err := platonus.Login(ctx, sess, cred.URL, cred.Email, cred.Password); err != nil {
		return false, "", err
	}
	text, hash, err := platonus.Snapshot(ctx, sess)
	if err != nil {
		return false, "", err
	}
	summary = summarizeSnapshot(text)
	changed, err = m.store.MarkChecked(cred.Owner, hash, summary, time.Now())
	return changed, summary, err
}

func summarizeSnapshot(text string) string {
	const max = 240
	r := []rune(text)
	if len(r) <= max {
		return text
	}
	return string(r[:max]) + "…"
}

// startPlatonus is separate from the other startX goroutines for the same
// reason startGovDocuments is (internal/app/gov.go): its own small file
// instead of enlarging central wiring.
func (a *app) startPlatonus(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	if a.platonus == nil {
		return
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.watchPlatonus(ctx, d)
	}()
}

func (a *app) watchPlatonus(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(platonusCheckInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickPlatonus(ctx, d)
	}
}

func (a *app) tickPlatonus(ctx context.Context, d *dispatcher) {
	if a.platonus == nil {
		return
	}
	now := a.now()
	local := now.In(a.cfg.Location)
	for _, cred := range a.platonus.store.All() {
		if !a.allowPlatonusNudge(cred.Owner, local) {
			continue
		}
		changed, summary, err := a.platonus.check(ctx, cred)
		if err != nil {
			a.log.Warn("platonus: check", "owner", cred.Owner, "err", err)
			continue
		}
		if !changed {
			continue
		}
		text := i18n.T(a.userLang(cred.Owner), "platonus.update_notice", summary)
		if err := d.out.Send(ctx, cred.Owner, text); err != nil {
			a.log.Warn("platonus: send", "owner", cred.Owner, "err", err)
			continue
		}
		if err := a.store.AppendHistory(cred.Owner, store.Turn{Role: "assistant", Text: text, At: now}); err != nil {
			a.log.Warn("platonus: save history", "owner", cred.Owner, "err", err)
		}
		if err := a.store.MarkProactiveSent(cred.Owner, local.Format(time.DateOnly)); err != nil {
			a.log.Warn("platonus: mark proactive sent", "owner", cred.Owner, "err", err)
		}
	}
}

func (a *app) allowPlatonusNudge(owner string, local time.Time) bool {
	u := a.store.User(owner, 0)
	if !u.ProactiveEnabled() || mail.QuietHours(local) {
		return false
	}
	return a.store.AllowProactive(owner, local.Format(time.DateOnly), a.cfg.ProactiveMaxDay)
}
