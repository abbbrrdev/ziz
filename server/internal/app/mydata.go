package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
)

// myDataManager owns the app-level privacy boundary: agent may request an
// export or erasure, but it never receives OAuth credentials or raw stores.
// Deletion confirmation (docs/security-audit-2026-11.md #9) is the common
// pending-action mechanism (confirm.go) — RequestDelete only sends the
// detailed plan and names a short card summary; it holds no token or state
// of its own, unlike the ad-hoc confirm/cancel-token map this used to keep.
type myDataManager struct {
	a   *app
	r   router
	now func() time.Time
}

func (a *app) startMyData(r router) {
	if a.exports == nil {
		return
	}
	m := &myDataManager{a: a, r: r, now: a.now}
	a.myData = m
	a.agent.SetMyData(m)
}

func (m *myDataManager) Summary(_ context.Context, owner string) (string, error) {
	user, reminders, known := m.a.store.Personal(owner)
	facts := len(user.Facts)
	if m.a.memory != nil {
		facts += len(m.a.memory.Facts(owner))
	}
	docs, sites := 0, 0
	if m.a.docStore != nil {
		docs = len(m.a.docStore.List(owner))
	}
	if m.a.sites != nil {
		sites = len(m.a.sites.List(owner))
	}
	services := m.connectedServices(owner)
	if len(services) == 0 {
		services = []string{"none"}
	}
	since := "no saved date yet"
	if known {
		first := user.FirstSeen
		if first.IsZero() && len(user.History) > 0 {
			first = user.History[0].At
		}
		for _, turn := range user.History[1:] {
			if !turn.At.IsZero() && (first.IsZero() || turn.At.Before(first)) {
				first = turn.At
			}
		}
		if !first.IsZero() {
			since = "since " + first.In(m.a.cfg.Location).Format("02.01.2006")
		}
	}
	return fmt.Sprintf("[internal note — do not quote, reply in the user's language] I know: %d facts, %d documents, %d sites, %d reminders. Connected services: %s. We've been talking %s.", facts, docs, sites, len(reminders), strings.Join(services, ", "), since), nil
}

func (m *myDataManager) connectedServices(owner string) []string {
	services := []string{}
	if m.a.google != nil && m.a.google.Connected(owner) {
		scopes := m.a.google.Scopes(owner)
		labels := []string{}
		if hasGoogleMail(scopes) {
			labels = append(labels, "mail")
		}
		if containsScope(scopes, google.ScopeCalendarEvents) {
			labels = append(labels, "calendar")
		}
		if len(labels) == 0 {
			labels = append(labels, "access")
		}
		services = append(services, "Google connected ("+strings.Join(labels, ", ")+")")
	}
	if m.a.connectors != nil && len(m.a.connectors.List(owner)) > 0 {
		services = append(services, "external MCP")
	}
	if m.a.devices != nil && len(m.a.devices.For(owner)) > 0 {
		services = append(services, "Ziz Desktop")
	}
	return services
}

func hasGoogleMail(scopes []string) bool {
	return containsScope(scopes, google.ScopeGmailReadonly) || containsScope(scopes, google.ScopeGmailCompose) || containsScope(scopes, google.ScopeGmailSend)
}

// RequestDelete sends the detailed plan as its own message (localized,
// since it's a real message to the person) and returns a short summary —
// the confirmation card's entire visible text (confirm.go,
// docs/security-audit-2026-11.md #9), so it must stay well under
// rich.Choices.Validate's 160-rune title limit, unlike the plan itself.
func (m *myDataManager) RequestDelete(ctx context.Context, owner string) (string, error) {
	lang := m.a.userLang(owner)
	if err := m.r.Send(ctx, owner, i18n.T(lang, "mydata.delete_plan")); err != nil {
		return "", err
	}
	return i18n.T(lang, "mydata.delete_confirm_title"), nil
}

// HandleText makes the named privacy commands reliable without requiring a
// model call to even recognize them — "удали все мои данные" still goes
// through the same pending-action confirmation as the my_data model tool.
func (m *myDataManager) HandleText(ctx context.Context, owner, text string) bool {
	// normalized is matched against these exact Russian phrases only —
	// deliberately not translated, per instructions: the same actions
	// exist as the my_data model tool (internal/agent/mydata.go), so a
	// request in any other language still works, just without this fast
	// path. Only the responses below are translated.
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	lang := m.a.userLang(owner)
	switch normalized {
	case "мои данные", "что ты обо мне знаешь":
		// Not m.Summary(ctx, owner): that one is model-facing (tagged
		// "[internal note...]" for the my_data tool, internal/agent/mydata.go)
		// — sending it straight to the person would leak the tag itself.
		_ = m.r.Send(ctx, owner, m.directSummary(owner, lang))
		return true
	case "выгрузи мои данные":
		if err := m.Export(ctx, owner); err != nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.export_failed"))
		}
		return true
	case "удали все мои данные":
		summary, err := m.RequestDelete(ctx, owner)
		if err == nil && m.a.confirm != nil {
			err = m.a.confirm.Propose(ctx, owner, nil, "my_data", summary, "", json.RawMessage(agent.MyDataDeleteAllArgs))
		}
		if err != nil || m.a.confirm == nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.delete_confirm_failed"))
		}
		return true
	case "удали мои документы":
		n, err := m.DeleteDocuments(ctx, owner)
		if err != nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.documents_delete_failed"))
		} else {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.documents_deleted", n))
		}
		return true
	case "удали мои сайты":
		n, err := m.DeleteSites(ctx, owner)
		if err != nil {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.sites_delete_failed"))
		} else {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.sites_deleted", n))
		}
		return true
	default:
		return false
	}
}

// ownerDataEraser is the subset of *docstore.Store / *sites.Service that
// erasing a person's data needs — mirrors internal/agent's own per-feature
// Actions interfaces (e.g. SitesActions in internal/agent/sites.go) so this
// use case depends on behavior, not on either store's full concrete API, and
// a test can fake it without constructing a real docstore/sites Service
// (sites needs an LLM-backed Filler and its own JSON store).
type ownerDataEraser interface {
	DeleteAll(owner string) (int, error)
	DeletePendingPhotos(owner string) error
}

func (m *myDataManager) DeleteDocuments(_ context.Context, owner string) (int, error) {
	if m.a.docStore == nil {
		return 0, nil
	}
	return eraseOwnerData(m.a.docStore, owner)
}

func (m *myDataManager) DeleteSites(_ context.Context, owner string) (int, error) {
	if m.a.sites == nil {
		return 0, nil
	}
	return eraseOwnerData(m.a.sites, owner)
}

// eraseOwnerData holds the erasure logic shared by DeleteDocuments and
// DeleteSites: DeleteAll's error wins over DeletePendingPhotos's unless
// DeleteAll succeeded. Split out so it can be unit-tested against a fake
// ownerDataEraser instead of a real docstore/sites Service.
func eraseOwnerData(s ownerDataEraser, owner string) (int, error) {
	n, err := s.DeleteAll(owner)
	if pendingErr := s.DeletePendingPhotos(owner); err == nil {
		err = pendingErr
	}
	return n, err
}

// Delete performs the real erasure. By the time this is called, the only
// path in is Agent.RunConfirmedTool, strictly after a verified Да consumed
// the matching pending action exactly once (confirm.go,
// docs/security-audit-2026-11.md #9) — no confirmation token to check here.
func (m *myDataManager) Delete(ctx context.Context, owner string) (string, error) {
	return m.erase(ctx, owner)
}

func (m *myDataManager) erase(ctx context.Context, owner string) (string, error) {
	removed := []string{}
	failed := false
	remove := func(label string, fn func() (int, error)) {
		n, err := fn()
		if err != nil {
			failed = true
			return
		}
		if n > 0 {
			removed = append(removed, label)
		}
	}
	if m.a.webBrowser != nil {
		if err := m.a.webBrowser.ForgetOwner(owner); err != nil {
			failed = true
		}
	}
	if m.a.browserForget != nil && m.a.browserForget(owner) != nil {
		failed = true
	}
	if browserbase.ForgetOwner(m.a.cfg.DataDir, owner, m.a.cfg.SecretKey) != nil {
		failed = true
	}
	if m.a.photoPairs != nil {
		m.a.photoPairs.Forget(owner)
	}
	if photos, ok := m.a.photos.(interface{ ForgetOwner(string) }); ok {
		photos.ForgetOwner(owner)
	}
	if m.a.memory != nil {
		if err := m.a.memory.ForgetAll(owner); err != nil {
			failed = true
		} else {
			removed = append(removed, "memory")
		}
	}
	remove("history and reminders", func() (int, error) { return m.a.store.DeletePersonal(owner) })
	remove("documents", func() (int, error) { return m.DeleteDocuments(ctx, owner) })
	remove("sites", func() (int, error) { return m.DeleteSites(ctx, owner) })
	if m.a.calendar != nil && m.a.calendar.Local != nil {
		remove("calendar", func() (int, error) { return m.a.calendar.Local.DeleteAll(owner) })
	}
	if m.a.google != nil {
		if err := m.a.google.Disconnect(ctx, owner); err != nil {
			failed = true
		} else {
			removed = append(removed, "Google connection")
		}
	}
	if m.a.mailWatch != nil && m.a.mailWatch.Forget(owner) != nil {
		failed = true
	}
	if m.a.classroomWatch != nil && m.a.classroomWatch.Forget(owner) != nil {
		failed = true
	}
	m.deleteOwnedStores(ctx, owner, remove, &failed)
	if failed {
		return "", errors.New("one or more stores could not be erased")
	}
	if len(removed) == 0 {
		removed = []string{"saved data"}
	}
	m.a.log.Info("user data deleted", "stores", len(removed))
	return "[internal note — do not quote, reply in the user's language] Deleted: " + strings.Join(removed, ", ") + ". Next time we'll start with a clean slate.", nil
}

func (m *myDataManager) deleteOwnedStores(ctx context.Context, owner string, remove func(string, func() (int, error)), failed *bool) {
	if m.a.agent != nil {
		m.a.agent.ForgetLiveCallEvidence(owner)
	}
	if m.a.callLog != nil {
		if err := m.a.callLog.DeleteOwner(owner); err != nil {
			*failed = true
		}
	}
	if m.a.helpers != nil {
		remove("helpers", func() (int, error) { return m.a.helpers.DeleteAll(owner) })
	}
	if m.a.watches != nil {
		remove("watchers", func() (int, error) { return m.a.watches.DeleteAll(owner) })
	}
	if m.a.tasks != nil {
		remove("tasks", func() (int, error) { return m.a.tasks.DeleteAll(owner) })
	}
	if m.a.recipes != nil {
		remove("recipes", func() (int, error) { return m.a.recipes.DeleteAll(owner) })
	}
	if m.a.rfqs != nil {
		remove("requests for quotes", func() (int, error) { return m.a.rfqs.DeleteAll(owner) })
	}
	if m.a.tickets != nil {
		remove("support tickets", func() (int, error) { return m.a.tickets.DeleteAll(owner) })
	}
	if m.a.people != nil {
		remove("contacts", func() (int, error) { return m.a.people.DeleteAll(owner) })
	}
	if m.a.govDocs != nil {
		remove("government documents", func() (int, error) { return m.a.govDocs.RemoveAll(owner) })
	}
	if m.a.platonus != nil {
		remove("Platonus", func() (int, error) {
			removed, err := m.a.platonus.store.Clear(owner)
			if removed {
				return 1, err
			}
			return 0, err
		})
	}
	if m.a.elders != nil {
		remove("connections with relatives", func() (int, error) { return m.a.elders.ForgetHelper(owner) })
	}
	if m.a.connectors != nil {
		remove("external connections", func() (int, error) { return m.a.disconnectOwnerConnectors(ctx, owner) })
	}
	if m.a.codeTasks != nil {
		remove("development tasks", func() (int, error) { return m.a.codeTasks.DeleteAll(owner) })
	}
	if m.a.devices != nil {
		remove("Ziz Desktop", func() (int, error) { return m.a.devices.ForgetHandle(owner) })
	}
	if m.a.outreach != nil {
		remove("outreach logs", func() (int, error) { return m.a.outreach.DeleteAll(owner) })
	}
	if m.a.meetup != nil {
		remove("meetups", func() (int, error) { return m.a.meetup.forgetOwner(owner) })
	}
	if m.a.boardgamesStore != nil {
		remove("board game meetups", func() (int, error) { return m.a.boardgamesStore.DeleteAll(owner) })
	}
	remove("heroes", func() (int, error) { return m.a.deleteHeroData(owner) })
	if m.a.mobile != nil {
		remove("app tokens", func() (int, error) { return m.a.mobile.auth.DeleteOwner(owner) })
		remove("app journal", func() (int, error) { return m.a.mobile.journal.DeleteOwner(owner) })
		remove("app skill settings", func() (int, error) { return m.a.mobile.skills.DeleteOwner(owner) })
		remove("telegram username for app", func() (int, error) { return m.a.mobile.usernames.DeleteOwner(owner) })
		if m.a.mobile.push != nil {
			remove("push tokens", func() (int, error) { return m.a.mobile.push.DeleteOwner(owner) })
		}
	}
	if m.a.groupHistory != nil {
		remove("group history", func() (int, error) { return m.a.groupHistory.RemoveAuthor(owner) })
	}
	if m.a.usage != nil {
		remove("usage accounting", func() (int, error) { return m.a.usage.DeleteUser(owner) })
	}
	if m.a.onboarding != nil {
		remove("onboarding and waitlist", func() (int, error) { return 1, m.a.onboarding.DeleteUser(owner) })
	}
	if m.a.pending != nil {
		remove("pending actions", func() (int, error) {
			batches, err := m.a.pending.ForgetOwner(owner)
			if err != nil {
				return 0, err
			}
			if m.a.actions != nil {
				for _, id := range batches {
					if err := m.a.actions.DeleteBatch(id); err != nil {
						return 0, err
					}
				}
			}
			return len(batches), nil
		})
	}
	if m.a.actions != nil {
		remove("pending cards", func() (int, error) { return m.a.actions.DeleteOwner(owner) })
	}
	if m.a.exports != nil {
		remove("archives", func() (int, error) { return m.a.exports.DeleteOwner(owner) })
	}
	m.deleteBusiness(owner, remove, failed)
	if m.a.statements != nil {
		_, err := m.a.statements.store.Forget(owner)
		if err != nil {
			*failed = true
		} else {
			m.a.statements.mu.Lock()
			delete(m.a.statements.pending, owner)
			m.a.statements.mu.Unlock()
		}
	}
}

func (m *myDataManager) deleteBusiness(owner string, remove func(string, func() (int, error)), failed *bool) {
	if m.a.business == nil {
		return
	}
	id, err := telegramOwnerID(owner)
	if err != nil {
		return
	}
	m.a.business.mu.Lock()
	if timer := m.a.business.timer[id]; timer != nil {
		timer.Stop()
		delete(m.a.business.timer, id)
	}
	m.a.business.mu.Unlock()
	remove("Telegram Business", func() (int, error) { return m.a.business.store.RemoveOwner(id) })
}

func telegramOwnerID(owner string) (int64, error) {
	if !strings.HasPrefix(owner, "tg:") {
		return 0, errors.New("not a telegram owner")
	}
	return strconv.ParseInt(strings.TrimPrefix(owner, "tg:"), 10, 64)
}
