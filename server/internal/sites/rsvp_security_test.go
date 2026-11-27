package sites

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/sites/templates"
)

func rsvpPost(h *Handler, slug string, values url.Values, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := postRSVP(slug, values)
	req.SetPathValue("slug", slug)
	if cookie != nil {
		req.AddCookie(cookie)
		req.Header.Set("Origin", "https://ziz.example.kz")
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	return out
}
func rsvpValues(name, answer string) url.Values {
	return url.Values{"name": {name}, "answer": {answer}, "guests": {"1"}}
}

func TestRSVPCookieOwnershipRestartAndExport(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	s.now = func() time.Time { return now }
	one, _ := s.Create("owner", templates.SiteContent{Kind: templates.Event, RSVP: true})
	two, _ := s.Create("owner", templates.SiteContent{Kind: templates.Event, RSVP: true})
	h := NewHandler(NewService(s, nil, "https://ziz.example.kz"), nil)
	first := rsvpPost(h, one.Slug, rsvpValues("Аян", "yes"), nil)
	if first.Code != http.StatusOK || len(first.Result().Cookies()) != 1 {
		t.Fatalf("first status=%d", first.Code)
	}
	cookie := first.Result().Cookies()[0]
	if cookie.Name != rsvpCookieName || cookie.Path != "/i/"+one.Slug || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || !validRSVPToken(cookie.Value) {
		t.Fatalf("invalid cookie flags: %#v", cookie)
	}
	before, _ := s.RSVPs("owner", one.Slug)
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), cookie.Value) {
		t.Fatal("raw bearer token written to disk")
	}
	grantHash := rsvpHash(one.Slug, cookie.Value)
	stored, err := json.Marshal(s.disk)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stored), grantHash) {
		t.Fatal("hash not stored")
	}
	exported, err := s.Export("owner")
	if err != nil {
		t.Fatal(err)
	}
	exportedJSON, _ := json.Marshal(exported)
	if strings.Contains(string(exportedJSON), cookie.Value) || strings.Contains(string(exportedJSON), grantHash) {
		t.Fatal("export leaked token or hash")
	}
	reopened, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	reopened.now = func() time.Time { return now.Add(time.Hour) }
	h = NewHandler(NewService(reopened, nil, "https://ziz.example.kz"), nil)
	if got := rsvpPost(h, one.Slug, rsvpValues("Аян Б.", "no"), cookie); got.Code != http.StatusOK {
		t.Fatalf("update after restart: %d", got.Code)
	}
	replies, _ := reopened.RSVPs("owner", one.Slug)
	if len(replies) != 1 || replies[0].ID != before[0].ID || !replies[0].CreatedAt.Equal(before[0].CreatedAt) || replies[0].Name != "Аян Б." {
		t.Fatalf("update=%#v", replies)
	}
	// Same name and a guessed valid-length token create separate records.
	if got := rsvpPost(h, one.Slug, rsvpValues("Аян Б.", "yes"), nil); got.Code != 200 {
		t.Fatal(got.Code)
	}
	forged := &http.Cookie{Name: rsvpCookieName, Value: strings.Repeat("A", 32)}
	if got := rsvpPost(h, one.Slug, rsvpValues("Аян Б.", "yes"), forged); got.Code != 200 {
		t.Fatal(got.Code)
	}
	replies, _ = reopened.RSVPs("owner", one.Slug)
	if len(replies) != 3 || replies[0].Answer != "no" {
		t.Fatalf("forged owner affected reply: %#v", replies)
	}
	if got := rsvpPost(h, two.Slug, rsvpValues("Аян", "no"), cookie); got.Code != 200 {
		t.Fatal(got.Code)
	}
	other, _ := reopened.RSVPs("owner", two.Slug)
	if len(other) != 1 {
		t.Fatalf("cross-site rows=%d", len(other))
	}
	if got := rsvpPost(h, two.Slug, rsvpValues("Аян", "yes"), cookie); got.Code != 200 {
		t.Fatal(got.Code)
	}
	other, _ = reopened.RSVPs("owner", two.Slug)
	if len(other) != 2 || other[0].Answer != "no" {
		t.Fatal("cookie from another slug updated a response")
	}
}

func TestRSVPResetRequiresSameOrigin(t *testing.T) {
	svc := testService(t, nil)
	site, _ := svc.store.Create("owner", templates.SiteContent{Kind: templates.Event, RSVP: true})
	h := NewHandler(svc, nil)
	first := rsvpPost(h, site.Slug, rsvpValues("Аян", "yes"), nil)
	cookie := first.Result().Cookies()[0]
	missingOrigin := postRSVP(site.Slug, rsvpValues("Аян", "no"))
	missingOrigin.SetPathValue("slug", site.Slug)
	missingOrigin.AddCookie(cookie)
	missingOut := httptest.NewRecorder()
	h.ServeHTTP(missingOut, missingOrigin)
	if missingOut.Code != http.StatusForbidden {
		t.Fatal("cookie authorized without origin proof")
	}
	trusted := postRSVP(site.Slug, rsvpValues("Аян", "yes"))
	trusted.SetPathValue("slug", site.Slug)
	trusted.AddCookie(cookie)
	trusted.Header.Set("Sec-Fetch-Site", "same-origin")
	trustedOut := httptest.NewRecorder()
	h.ServeHTTP(trustedOut, trusted)
	if trustedOut.Code != http.StatusOK {
		t.Fatal("same-origin fetch metadata was rejected")
	}
	forged := postRSVP(site.Slug, rsvpValues("Аян", "no"))
	forged.SetPathValue("slug", site.Slug)
	forged.AddCookie(cookie)
	forged.Header.Set("Origin", "https://evil.example")
	denied := httptest.NewRecorder()
	h.ServeHTTP(denied, forged)
	if denied.Code != http.StatusForbidden {
		t.Fatal("cross-origin update accepted")
	}
	rows, _ := svc.RSVPs("owner", site.Slug)
	if len(rows) != 1 || rows[0].Answer != "yes" {
		t.Fatal("cross-origin update modified reply")
	}
	for _, tc := range []struct {
		origin string
		want   int
	}{{"", 403}, {"https://evil.example", 403}, {"https://ziz.example.kz", 303}} {
		req := postRSVP(site.Slug, url.Values{"rsvp_reset": {"1"}})
		req.SetPathValue("slug", site.Slug)
		req.Header.Set("Origin", tc.origin)
		req.AddCookie(cookie)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, req)
		if out.Code != tc.want {
			t.Fatalf("origin %q: %d", tc.origin, out.Code)
		}
		if tc.want == 303 {
			c := out.Result().Cookies()[0]
			if c.MaxAge >= 0 || c.Path != "/i/"+site.Slug || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode {
				t.Fatalf("reset cookie: %#v", c)
			}
		}
	}
	if out := rsvpPost(h, site.Slug, rsvpValues("Аян", "no"), nil); out.Code != 200 {
		t.Fatal(out.Code)
	}
	replies, _ := svc.RSVPs("owner", site.Slug)
	if len(replies) != 2 {
		t.Fatal("second guest was not separate")
	}
}

func TestRSVPExpiryCapAndConcurrentUpdates(t *testing.T) {
	svc := testService(t, nil)
	s := svc.store
	now := s.now()
	s.now = func() time.Time { return now }
	site, _ := s.Create("owner", templates.SiteContent{Kind: templates.Event, RSVP: true})
	_, original, token, _, err := s.saveRSVP(site.Slug, RSVP{Name: "A", Answer: "yes", Guests: 1}, "")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _, _, _, e := s.saveRSVP(site.Slug, RSVP{Name: fmt.Sprint(i), Answer: "yes", Guests: 1}, token)
			errs <- e
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, _ := s.RSVPs("owner", site.Slug)
	if len(rows) != 1 || rows[0].ID != original.ID {
		t.Fatal("parallel updates created multiple rows")
	}
	s.mu.Lock()
	for i := 1; i < 500; i++ {
		s.disk.RSVPs[site.Slug] = append(s.disk.RSVPs[site.Slug], RSVP{ID: fmt.Sprint(i), Name: "B", Answer: "yes", Guests: 1})
	}
	s.mu.Unlock()
	if _, _, _, _, err = s.saveRSVP(site.Slug, RSVP{Name: "A", Answer: "no", Guests: 1}, token); err != nil {
		t.Fatalf("valid edit at cap: %v", err)
	}
	if _, _, _, _, err = s.saveRSVP(site.Slug, RSVP{Name: "A", Answer: "yes", Guests: 1}, strings.Repeat("A", 32)); err != ErrRSVPFull {
		t.Fatalf("forged cookie at cap: %v", err)
	}
	s.mu.Lock()
	s.disk.RSVPs[site.Slug] = s.disk.RSVPs[site.Slug][:1]
	s.mu.Unlock()
	now = now.Add(rsvpEditTTL)
	if _, _, newToken, _, err := s.saveRSVP(site.Slug, RSVP{Name: "A", Answer: "yes", Guests: 1}, token); err != nil || newToken == token {
		t.Fatalf("expired token accepted: %v", err)
	}
	rows, _ = s.RSVPs("owner", site.Slug)
	if len(rows) != 2 {
		t.Fatal("expired token overwrote old reply")
	}
	if _, err := s.SetExpiry("owner", site.Slug, now); err != nil {
		t.Fatal(err)
	}
	if _, _, _, _, err = s.saveRSVP(site.Slug, RSVP{Name: "A", Answer: "yes", Guests: 1}, token); err != ErrNotFound {
		t.Fatalf("expired site accepted reply: %v", err)
	}
}

func TestLegacyMeetupTokenCannotEditAndIsErased(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir, testKey)
	site, _ := s.Create("owner", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	// Simulate persisted pre-migration state, including weak localStorage token.
	s.mu.Lock()
	s.disk.RSVPs[site.Slug] = []RSVP{{ID: "legacy", Name: "A", Options: []string{"fri"}, Token: "old-weak-token"}}
	if err := s.saveLocked(s.disk); err != nil {
		t.Fatal(err)
	}
	s.mu.Unlock()
	reopened, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(reopened.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "old-weak-token") {
		t.Fatal("legacy bearer persisted")
	}
	h := NewHandler(NewService(reopened, nil, "https://ziz.example.kz"), nil)
	req := postMeetupRSVP(site.Slug, url.Values{"name": {"A"}, "options": {"fri"}, "token": {"old-weak-token"}})
	out := httptest.NewRecorder()
	h.ServeHTTP(out, req)
	if out.Code != 200 {
		t.Fatal(out.Code)
	}
	rows, _ := reopened.RSVPs("owner", site.Slug)
	if len(rows) != 2 || rows[0].ID != "legacy" || rows[0].Token != "" {
		t.Fatal("legacy reply overwritten or token exposed")
	}
}
