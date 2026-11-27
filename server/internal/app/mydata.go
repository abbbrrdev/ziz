package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/rich"
)

const myDataConfirmWindow = 15 * time.Minute

// myDataManager owns the app-level privacy boundary: agent may request an
// export or erasure, but it never receives OAuth credentials or raw stores.
type myDataManager struct {
	a       *app
	r       router
	rich    *richManager
	now     func() time.Time
	mu      sync.Mutex
	pending map[string]dataDeletePending
}

type dataDeletePending struct {
	token   string
	expires time.Time
}

func (a *app) startMyData(r router, rm *richManager) {
	if a.exports == nil {
		return
	}
	m := &myDataManager{a: a, r: r, rich: rm, now: a.now, pending: map[string]dataDeletePending{}}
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

func (m *myDataManager) RequestDelete(ctx context.Context, owner string) (string, error) {
	if m.rich == nil {
		return "", errors.New("[internal note — do not quote, reply in the user's language] deletion confirmation is not available right now")
	}
	// plan is Russian regardless of owner's language on purpose: it's also
	// the tool-result the model sees when it calls my_data(delete_all) —
	// see internal/agent/mydata.go — and the model is told not to repeat
	// it (the direct send below already shows the real message). The
	// direct send itself uses sentPlan, in the owner's own language.
	plan := "Будут удалены: история и факты, память, документы и сайты, напоминания, подключения, задачи и наблюдатели, записи групп только от твоего имени, онбординг и лист ожидания, логи обращений и usage, вход и история в мобильном приложении. Google-доступ будет отозван. Данные других людей и сообщения других участников групп не затронутся."
	lang := m.a.userLang(owner)
	sentPlan := i18n.T(lang, "mydata.delete_plan")
	if err := m.r.Send(ctx, owner, sentPlan); err != nil {
		return "", err
	}
	token, err := newMyDataConfirmToken()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.pending[owner] = dataDeletePending{token: token, expires: m.now().Add(myDataConfirmWindow)}
	m.mu.Unlock()
	choices := rich.Choices{Title: i18n.T(lang, "mydata.delete_confirm_title"), Confirmation: true, Buttons: []rich.Choice{
		{Label: i18n.T(lang, "mydata.delete_confirm_yes"), Value: "mydata_delete:" + token},
		{Label: i18n.T(lang, "mydata.delete_confirm_no"), Value: "mydata_cancel:" + token},
	}}
	if err := m.rich.AskChoice(ctx, owner, nil, choices); err != nil {
		m.mu.Lock()
		delete(m.pending, owner)
		m.mu.Unlock()
		return "", err
	}
	return plan, nil
}

func newMyDataConfirmToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (m *myDataManager) ConfirmDelete(owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.pending[owner]
	return ok && pending.expires.After(m.now())
}

func (m *myDataManager) takeConfirmation(owner, token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	pending, ok := m.pending[owner]
	delete(m.pending, owner)
	return ok && pending.token == token && pending.expires.After(m.now())
}

func (m *myDataManager) cancelConfirmation(owner, token string) bool {
	m.mu.Lock()
	pending, ok := m.pending[owner]
	if !ok || pending.token != token || !pending.expires.After(m.now()) {
		m.mu.Unlock()
		return false
	}
	delete(m.pending, owner)
	m.mu.Unlock()
	return true
}

// HandleText makes the named privacy commands reliable without requiring a
// model call. A destructive operation accepts only a resolved server button.
func (m *myDataManager) HandleText(ctx context.Context, owner, text string) bool {
	// normalized is matched against these exact Russian phrases only —
	// deliberately not translated, per instructions: the same actions
	// exist as the my_data model tool (internal/agent/mydata.go), so a
	// request in any other language still works, just without this fast
	// path. Only the responses below are translated.
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	lang := m.a.userLang(owner)
	if token, approved, ok := myDataConfirmation(text); ok {
		if !approved && m.cancelConfirmation(owner, token) {
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.cancelled"))
			return true
		}
		if approved && m.takeConfirmation(owner, token) {
			if _, err := m.erase(ctx, owner); err != nil {
				_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.delete_failed"))
				return true
			}
			_ = m.r.Send(ctx, owner, i18n.T(lang, "mydata.delete_done"))
			return true
		}
	}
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
		if _, err := m.RequestDelete(ctx, owner); err != nil {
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

func myDataConfirmation(text string) (token string, approved, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "[Нажал «") {
		return "", false, false
	}
	_, value, found := strings.Cut(text, "] ")
	if !found {
		return "", false, false
	}
	if token, found = strings.CutPrefix(value, "mydata_delete:"); found && token != "" {
		return token, true, true
	}
	if token, found = strings.CutPrefix(value, "mydata_cancel:"); found && token != "" {
		return token, false, true
	}
	return "", false, false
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

func (m *myDataManager) Delete(ctx context.Context, owner, confirmation string) (string, error) {
	token, approved, ok := myDataConfirmation(confirmation)
	if !ok || !approved || !m.takeConfirmation(owner, token) {
		return "", errors.New("[internal note — do not quote, reply in the user's language] deletion confirmation has expired")
	}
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
	if browserbase.ForgetOwner(m.a.cfg.DataDir, owner) != nil {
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
	if m.a.boardgamesStore != nil {
		remove("board game meetups", func() (int, error) { return m.a.boardgamesStore.DeleteAll(owner) })
	}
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
