package sites

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/sites/templates"
)

func meetupContent(options ...templates.ProgramItem) templates.SiteContent {
	return templates.SiteContent{Kind: templates.Meetup, Title: "Настольные игры", RSVP: true, Program: options}
}

func postMeetupRSVP(slug string, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/i/"+slug, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", slug)
	r.RemoteAddr = "203.0.113.9:1234"
	return r
}

// TestMeetupCreateDirectBypassesFillerAndKeepsIDs is задача 50's main reuse
// claim: CreateDirect must not touch the model-filling path other Kinds use,
// and ProgramItem.ID (otherwise unused) must survive normalizeContent/clip.
func TestMeetupCreateDirectBypassesFillerAndKeepsIDs(t *testing.T) {
	svc := testService(t, nil) // nil Filler: a Create/Update call would panic
	content := meetupContent(templates.ProgramItem{ID: "a", Time: "19:00", Title: "Пятница"}, templates.ProgramItem{ID: "b", Time: "15:00", Title: "Субсота"})
	result, err := svc.CreateDirect("tg:1", content)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Site.Content.Program) != 2 || result.Site.Content.Program[0].ID != "a" || result.Site.Content.Program[1].ID != "b" {
		t.Fatalf("options lost their IDs: %#v", result.Site.Content.Program)
	}
}

func TestMeetupRSVPTracksChosenOptionsAndHostOffer(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(
		templates.ProgramItem{ID: "fri", Time: "19:00", Title: "Пятница"},
		templates.ProgramItem{ID: "sat", Time: "15:00", Title: "Суббота"},
	))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	form := url.Values{"name": {"Айгерим"}, "options": {"fri", "sat"}, "can_host": {"yes"}, "host_note": {"у меня дома, Мангилик Ел 10"}}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, postMeetupRSVP(site.Site.Slug, form))
	if out.Code != http.StatusOK {
		t.Fatalf("status %d body %s", out.Code, out.Body.String())
	}
	replies, err := svc.RSVPs("tg:1", site.Site.Slug)
	if err != nil || len(replies) != 1 {
		t.Fatalf("replies=%#v err=%v", replies, err)
	}
	r := replies[0]
	if len(r.Options) != 2 || !r.CanHost || r.HostNote == "" {
		t.Fatalf("meetup fields not saved: %#v", r)
	}
}

// A server-issued cookie updates the same RSVP even after a name change.
func TestMeetupTokenDedupSurvivesNameChange(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	first := url.Values{"name": {"Аян"}, "options": {"fri"}, "token": {"tok-1"}}
	firstOut := httptest.NewRecorder()
	h.ServeHTTP(firstOut, postMeetupRSVP(site.Site.Slug, first))
	cookie := firstOut.Result().Cookies()[0]
	second := url.Values{"name": {"Аян Б."}, "options": {"fri"}, "token": {"tok-1"}, "wish": {"буду чуть позже"}}
	out := httptest.NewRecorder()
	secondReq := postMeetupRSVP(site.Site.Slug, second)
	secondReq.AddCookie(cookie)
	secondReq.Header.Set("Origin", "https://ziz.example.kz")
	h.ServeHTTP(out, secondReq)
	if out.Code != http.StatusOK {
		t.Fatalf("status %d", out.Code)
	}
	replies, err := svc.RSVPs("tg:1", site.Site.Slug)
	if err != nil || len(replies) != 1 {
		t.Fatalf("token dedup failed: %#v, %v", replies, err)
	}
	if replies[0].Name != "Аян Б." || replies[0].Wish != "буду чуть позже" {
		t.Fatalf("update did not take: %#v", replies[0])
	}
}

// At least one checked evening is required; an unknown option id (a stale
// page, or a tampered request) is rejected rather than silently dropped.
func TestMeetupRSVPRejectsNoOptionsOrUnknownOption(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	none := postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}})
	out := httptest.NewRecorder()
	h.ServeHTTP(out, none)
	if out.Code != http.StatusBadRequest {
		t.Fatalf("no options: status %d", out.Code)
	}
	bogus := postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}, "options": {"does-not-exist"}})
	out2 := httptest.NewRecorder()
	h.ServeHTTP(out2, bogus)
	if out2.Code != http.StatusBadRequest {
		t.Fatalf("unknown option: status %d", out2.Code)
	}
}

// Задача 50 requirement 2: no links in the free-text comment fields.
func TestMeetupRSVPRejectsLinksInComment(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	r := postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}, "options": {"fri"}, "wish": {"заходите на spam.example.com за призом"}})
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != http.StatusBadRequest {
		t.Fatalf("link in comment: status %d", out.Code)
	}
}

// Задача 50 requirement 2: a device-level cap on top of the shared per-slug
// one, so one browser repeatedly resubmitting can't eat the whole page's
// hourly budget by itself.
func TestMeetupPerDeviceRateLimitIsTighterThanSharedSlugLimit(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	var last *httptest.ResponseRecorder
	first := httptest.NewRecorder()
	h.ServeHTTP(first, postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}, "options": {"fri"}}))
	cookie := first.Result().Cookies()[0]
	for i := 0; i < 11; i++ {
		last = httptest.NewRecorder()
		req := postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}, "options": {"fri"}})
		req.AddCookie(cookie)
		req.Header.Set("Origin", "https://ziz.example.kz")
		h.ServeHTTP(last, req)
	}
	if last.Code != http.StatusTooManyRequests {
		t.Fatalf("11th submit from the same device: status %d, want 429", last.Code)
	}
}

// Задача 50 requirement 2: the link expires at "latest option + 24h" — an
// expired meetup page must 404 exactly like an unknown slug, not show stale
// content or accept new RSVPs.
func TestExpiredMeetupPageIs404(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	now := svc.store.now()
	if _, err := svc.SetExpiry("tg:1", site.Site.Slug, now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	get := httptest.NewRequest(http.MethodGet, "/i/"+site.Site.Slug, nil)
	get.SetPathValue("slug", site.Site.Slug)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, get)
	if out.Code != http.StatusNotFound {
		t.Fatalf("expired page status %d, want 404", out.Code)
	}
	post := postMeetupRSVP(site.Site.Slug, url.Values{"name": {"Гость"}, "options": {"fri"}})
	postOut := httptest.NewRecorder()
	h.ServeHTTP(postOut, post)
	if postOut.Code != http.StatusNotFound {
		t.Fatalf("expired page accepted a new RSVP: status %d", postOut.Code)
	}
}

func TestUpdateDirectHidesFormAndAddsOutcomeNote(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.CreateDirect("tg:1", meetupContent(templates.ProgramItem{ID: "fri", Title: "Пятница"}))
	if err != nil {
		t.Fatal(err)
	}
	content := site.Site.Content
	content.RSVP = false
	content.Notes = append(content.Notes, templates.Note{Title: "Итог", Text: "Выбрали пятницу, 19:00. Спасибо всем, кто ответил!"})
	if _, err := svc.UpdateDirect("tg:1", site.Site.Slug, content); err != nil {
		t.Fatal(err)
	}
	updated, err := svc.store.Get("tg:1", site.Site.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Content.RSVP {
		t.Fatal("RSVP form should be closed after the organizer chose a time")
	}
	if len(updated.Content.Notes) == 0 || !strings.Contains(updated.Content.Notes[len(updated.Content.Notes)-1].Text, "пятницу") {
		t.Fatalf("outcome note missing: %#v", updated.Content.Notes)
	}
}
