package sites

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/sites/templates"
)

type siteModel struct{ response *claude.Response }

func (m siteModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	return m.response, nil
}

func toolJSON(raw string) *claude.Response {
	return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", Name: "site_content", Input: json.RawMessage(raw)}}}
}

func testService(t *testing.T, filler *Filler) *Service {
	t.Helper()
	store, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC) }
	return NewService(store, filler, "https://ziz.example.kz")
}

func TestInvalidModelJSONUsesSafeDefaults(t *testing.T) {
	svc := testService(t, NewFiller(siteModel{toolJSON(`{`)}, nil))
	result, err := svc.Create(context.Background(), "tg:1", "wedding", "сделай приглашение")
	if err != nil {
		t.Fatal(err)
	}
	if string(result.Site.Content.Kind) != "wedding" || result.Site.Content.Style != "classic" || result.Site.Content.Theme != "ivory" {
		t.Fatalf("unsafe default: %#v", result.Site.Content)
	}
	if result.Site.Content.DateISO != "" || len(result.Missing) == 0 {
		t.Fatalf("missing facts must remain empty and be requested: %#v", result)
	}
}

func TestContentValidationDropsUnsafeFields(t *testing.T) {
	// Photos are never a URL (even https:), only an opaque id this server
	// generated for a chat upload (задача 23 review item 5) — an external
	// https: photo URL must be dropped exactly like the http: one.
	json := `{"kind":"wedding","style":"nope","theme":"bad","lang":"wrong","date_iso":"2026-99-45","dress_colors":["#123456","red","#abcdef"],"photos":[{"url":"http://bad.example/a.jpg"},{"url":"https://safe.example/a.jpg","alt":"ok"},{"url":"photo_AAAAAAAAAAAAAAAA","alt":"keep"}],"socials":["javascript:alert(1)","https://social.example/a"]}`
	svc := testService(t, NewFiller(siteModel{toolJSON(json)}, nil))
	result, err := svc.Create(context.Background(), "tg:1", "wedding", "14 марта 2027")
	if err != nil {
		t.Fatal(err)
	}
	c := result.Site.Content
	if c.Style != "classic" || c.Theme != "ivory" || c.Lang != templates.Lang("ru") || c.DateISO != "" {
		t.Fatalf("invalid fields were retained: %#v", c)
	}
	if len(c.DressColors) != 2 || len(c.Socials) != 1 {
		t.Fatalf("unsafe colors/socials were retained: %#v", c)
	}
	if len(c.Photos) != 1 || c.Photos[0].URL != "photo_AAAAAAAAAAAAAAAA" || c.Photos[0].Alt != "keep" {
		t.Fatalf("external photo URLs were retained instead of dropped: %#v", c.Photos)
	}
}

func TestSiteHTTPXSSHoneypotAndRateLimit(t *testing.T) {
	svc := testService(t, nil)
	content := templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), Title: `<script>alert("x")</script>`, RSVP: true}
	site, err := svc.store.Create("tg:1", content)
	if err != nil {
		t.Fatal(err)
	}
	var notices []string
	h := NewHandler(svc, func(_ context.Context, _ string, text string) { notices = append(notices, text) })

	get := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug, nil)
	get.SetPathValue("slug", site.Slug)
	get.RemoteAddr = "203.0.113.9:1234"
	getOut := httptest.NewRecorder()
	h.ServeHTTP(getOut, get)
	if getOut.Code != http.StatusOK || strings.Contains(getOut.Body.String(), `<script>alert`) || !strings.Contains(getOut.Body.String(), `&lt;script&gt;`) {
		t.Fatalf("XSS render status=%d body=%s", getOut.Code, getOut.Body.String())
	}
	if csp := getOut.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "form-action 'self'") {
		t.Fatalf("CSP = %q", csp)
	}

	hp := postRSVP(site.Slug, url.Values{"name": {"бот"}, "answer": {"yes"}, "guests": {"1"}, "website": {"filled"}})
	hp.SetPathValue("slug", site.Slug)
	hpOut := httptest.NewRecorder()
	h.ServeHTTP(hpOut, hp)
	if hpOut.Code != http.StatusOK {
		t.Fatalf("honeypot status %d", hpOut.Code)
	}
	if replies, err := svc.RSVPs("tg:1", site.Slug); err != nil || len(replies) != 0 {
		t.Fatalf("honeypot saved %#v, %v", replies, err)
	}

	// Owner notifications: the first 5 replies in a window are sent one by
	// one; the rest only bump a pending summary (flushed later by a timer).
	for i := 0; i < 5; i++ {
		r := postRSVP(site.Slug, url.Values{"name": {"Гость"}, "answer": {"yes"}, "guests": {"2"}})
		r.SetPathValue("slug", site.Slug)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != http.StatusOK {
			t.Fatalf("reply %d status %d", i, out.Code)
		}
	}
	if len(notices) != 5 {
		t.Fatalf("notices = %d, want 5", len(notices))
	}
	// The shared per-slug limit is 30 RSVPs/hour across clients. 5 of
	// the 30 were already spent by the loop above.
	for i := 0; i < 25; i++ {
		r := postRSVP(site.Slug, url.Values{"name": {fmt.Sprintf("Гость%d", i)}, "answer": {"yes"}, "guests": {"1"}})
		r.SetPathValue("slug", site.Slug)
		r.RemoteAddr = fmt.Sprintf("203.0.113.%d:1234", 20+i)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != http.StatusOK {
			t.Fatalf("reply %d status %d", 5+i, out.Code)
		}
	}
	limited := postRSVP(site.Slug, url.Values{"name": {"Тридцать первый"}, "answer": {"yes"}, "guests": {"1"}})
	limited.SetPathValue("slug", site.Slug)
	limited.RemoteAddr = "203.0.113.200:1234"
	limitedOut := httptest.NewRecorder()
	h.ServeHTTP(limitedOut, limited)
	if limitedOut.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit status %d", limitedOut.Code)
	}
	if limitedOut.Header().Get("Retry-After") == "" {
		t.Fatal("rate-limited response must set Retry-After")
	}
	if len(notices) != 5 {
		t.Fatalf("notices = %d, want 5 (later replies must only be batched)", len(notices))
	}
}

func postRSVP(slug string, form url.Values) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/i/"+slug, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.RemoteAddr = "203.0.113.9:1234"
	return r
}

func TestQRSVG(t *testing.T) {
	svg, err := qrSVG("https://ziz.example.kz/i/abCDef012345")
	if err != nil || !strings.Contains(svg, "viewBox=\"0 0 45 45\"") || !strings.Contains(svg, "<path") {
		t.Fatalf("svg=%q err=%v", svg, err)
	}
	if _, err := qrSVG(strings.Repeat("x", 107)); err == nil {
		t.Fatal("long URL must fail")
	}
}

func TestHiddenAndUnknownSitesAreNotPublic(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	for _, slug := range []string{"unknown", site.Slug} {
		if slug == site.Slug {
			if _, err := svc.Hide("tg:1", slug); err != nil {
				t.Fatal(err)
			}
		}
		r := httptest.NewRequest(http.MethodGet, "/i/"+slug, nil)
		r.SetPathValue("slug", slug)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != http.StatusNotFound {
			t.Fatalf("slug %q status %d, want 404", slug, out.Code)
		}
	}
}

// TestUnknownSiteShowsBrandedNotFoundPage checks the pretty 404 (задача 24/26
// review): a visitor must see Ziz's own styled "страница не найдена" page,
// never Go's bare "404 page not found".
func TestUnknownSiteShowsBrandedNotFoundPage(t *testing.T) {
	h := NewHandler(testService(t, nil), nil)
	r := httptest.NewRequest(http.MethodGet, "/i/does-not-exist", nil)
	r.SetPathValue("slug", "does-not-exist")
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", out.Code)
	}
	body := out.Body.String()
	if strings.Contains(body, "404 page not found") {
		t.Fatalf("expected our own branded page, got Go's bare 404: %s", body)
	}
	if !strings.Contains(body, "Ziz") {
		t.Fatalf("expected the Ziz brand footer: %s", body)
	}
}

// A page without RSVP enabled must answer POST exactly like an unknown slug
// (задача 23 review item 3) — a scanner must not be able to tell RSVP-off
// sites apart from sites that don't exist.
func TestPostToNonRSVPSiteIs404(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), RSVP: false})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	r := postRSVP(site.Slug, url.Values{"name": {"Гость"}, "answer": {"yes"}, "guests": {"1"}})
	r.SetPathValue("slug", site.Slug)
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	if out.Code != http.StatusNotFound {
		t.Fatalf("status %d, want 404", out.Code)
	}
	if replies, err := svc.RSVPs("tg:1", site.Slug); err != nil || len(replies) != 0 {
		t.Fatalf("RSVP saved on a non-RSVP site: %#v, %v", replies, err)
	}
}

// Review item 1 "дедуп": the same name (trimmed/lowercased) updates the
// existing reply instead of adding a second guest.
func TestRSVPDedupUpdatesExistingReplyInsteadOfAdding(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), RSVP: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Submit(site.Slug, RSVP{Name: "  Иван ", Answer: "yes", Guests: 2}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Submit(site.Slug, RSVP{Name: "иван", Answer: "no", Guests: 1}); err != nil {
		t.Fatal(err)
	}
	replies, err := svc.RSVPs("tg:1", site.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if len(replies) != 1 {
		t.Fatalf("replies = %#v, want exactly 1 (dedup by normalized name)", replies)
	}
	if replies[0].Answer != "no" || replies[0].Guests != 1 {
		t.Fatalf("dedup must keep the stable id but update the answer: %#v", replies[0])
	}
}

// Review item 1 "потолок 500 ответов": once a site reaches 500 RSVPs, a new
// reply is rejected with 409 and the owner is notified exactly once, even
// over repeated overflow attempts.
func TestRSVPCapReturns409AndNotifiesOwnerOnce(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), RSVP: true})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 500; i++ {
		if _, _, err := svc.store.AddRSVP(site.Slug, RSVP{Name: fmt.Sprintf("Гость%d", i), Answer: "yes", Guests: 1}); err != nil {
			t.Fatalf("seed reply %d: %v", i, err)
		}
	}
	var notices []string
	h := NewHandler(svc, func(_ context.Context, _ string, text string) { notices = append(notices, text) })

	for i := 0; i < 2; i++ {
		r := postRSVP(site.Slug, url.Values{"name": {fmt.Sprintf("Опоздавший%d", i)}, "answer": {"yes"}, "guests": {"1"}})
		r.SetPathValue("slug", site.Slug)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != http.StatusConflict {
			t.Fatalf("overflow reply %d status %d, want 409", i, out.Code)
		}
	}
	if len(notices) != 1 {
		t.Fatalf("notices = %d, want exactly 1 (notify-once even across repeated overflow)", len(notices))
	}
}

// Review item 2: Create/Update/Hide/AddRSVP must only replace the in-memory
// state after a successful write. A failing writer must leave the
// previously stored content untouched.
func TestStoreWriteFailureLeavesInMemoryStateUnchanged(t *testing.T) {
	store, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	site, err := store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), Title: "Original"})
	if err != nil {
		t.Fatal(err)
	}
	store.writeFile = func(string, []byte, os.FileMode) error { return errors.New("disk full") }
	if _, err := store.Update("tg:1", site.Slug, templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), Title: "Changed"}); err == nil {
		t.Fatal("expected the failing writer's error to propagate")
	}
	got, err := store.Get("tg:1", site.Slug)
	if err != nil {
		t.Fatal(err)
	}
	if got.Content.Title != "Original" {
		t.Fatalf("in-memory state changed despite a failed write: %#v", got.Content)
	}
}

// Review item 4: a patch must only touch the fields the model explicitly
// returned, and must still reject a fact that was not actually mentioned in
// the person's own request — "поменяй цвет" must not erase the date, and an
// invented phone number must not be accepted.
func TestUpdatePatchKeepsUnrelatedFactsAndRejectsInventedPhone(t *testing.T) {
	svc := testService(t, nil)
	original := templates.SiteContent{
		Kind: kindNamed("wedding"), Style: "classic", Theme: "ivory", Lang: templates.Lang("ru"),
		DateISO: "2027-03-14", Phone: "+77001234567",
	}
	site, err := svc.store.Create("tg:1", original)
	if err != nil {
		t.Fatal(err)
	}
	patch := `{"theme":"sage","phone":"+77009998877"}`
	svc.filler = NewFiller(siteModel{toolJSON(patch)}, nil)
	result, err := svc.Update(context.Background(), "tg:1", site.Slug, "поменяй цвет на зелёный")
	if err != nil {
		t.Fatal(err)
	}
	c := result.Site.Content
	if c.Theme != "sage" {
		t.Fatalf("the requested cosmetic change was not applied: %#v", c)
	}
	if c.DateISO != "2027-03-14" {
		t.Fatalf("an unrelated patch request erased the date: %#v", c)
	}
	if c.Phone != "+77001234567" {
		t.Fatalf("an invented phone number was accepted: %#v", c)
	}
	found := false
	for _, r := range result.Rejected {
		if r == "телефон" {
			found = true
		}
	}
	if !found {
		t.Fatalf("rejected must list телефон: %#v", result.Rejected)
	}
}

// Review item 8: a corrupt data/sites.json must not prevent the assistant
// from starting — it is isolated, and the store starts empty and usable.
func TestOpenRecoversFromCorruptStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sites.json")
	if err := os.WriteFile(path, []byte("{not valid json"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if !store.RecoveredCorrupt() {
		t.Fatal("Open must report that it recovered a corrupt store")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	preserved := false
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sites.json.corrupt-") {
			preserved = true
		}
	}
	if !preserved {
		t.Fatalf("corrupt file was not preserved for recovery: %v", entries)
	}
	if _, err := store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")}); err != nil {
		t.Fatalf("store must stay usable after recovering from corruption: %v", err)
	}
}

// Review item 9: at startup, a public URL too long for the QR byte-mode
// capacity must disable QR rather than fail 404s later; the result must
// then carry no qr_url for the model to offer.
func TestServiceDisablesQRForLongPublicURL(t *testing.T) {
	store, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, nil, "https://"+strings.Repeat("x", 120)+".example.kz")
	if svc.QREnabled() {
		t.Fatal("QR must be disabled when the public URL cannot fit the QR capacity")
	}
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	if r := svc.result(site, nil, nil, 0); r.QRURL != "" {
		t.Fatalf("qr_url must be empty when QR is disabled, got %q", r.QRURL)
	}
	var notified bool
	svc.SetQRNotify(func(context.Context, string, []byte) { notified = true })
	if _, err := svc.Create(context.Background(), "tg:2", "event", "текст"); err != nil {
		t.Fatal(err)
	}
	if notified {
		t.Fatal("QRNotify must not fire when QR is disabled")
	}
}

// Review item 11: Create must push a real, decodable PNG through QRNotify
// — the model is never handed the QR as a link to paste.
func TestCreateSendsQRPNGThroughNotify(t *testing.T) {
	svc := testService(t, nil)
	var (
		gotOwner string
		gotPNG   []byte
	)
	svc.SetQRNotify(func(_ context.Context, owner string, png []byte) {
		gotOwner, gotPNG = owner, png
	})
	result, err := svc.Create(context.Background(), "tg:1", "event", "текст")
	if err != nil {
		t.Fatal(err)
	}
	if gotOwner != "tg:1" {
		t.Fatalf("QRNotify owner = %q, want tg:1", gotOwner)
	}
	if len(gotPNG) == 0 {
		t.Fatal("QRNotify got no PNG bytes")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(gotPNG))
	if err != nil || format != "png" || cfg.Width == 0 || cfg.Height == 0 {
		t.Fatalf("QRNotify bytes are not a valid PNG: cfg=%#v format=%s err=%v", cfg, format, err)
	}
	if result.QRURL == "" {
		t.Fatal("result.QRURL should still be set when QR is enabled")
	}
}

// Review item 10: ZIZ_SITES_PER_USER (default enforced by Service.perUser)
// blocks a new site once the owner's active count is reached, but only for
// that owner.
func TestCreateEnforcesPerUserLimit(t *testing.T) {
	svc := testService(t, nil)
	svc.SetPerUserLimit(2)
	for i := 0; i < 2; i++ {
		if _, err := svc.Create(context.Background(), "tg:1", "event", "текст"); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	if _, err := svc.Create(context.Background(), "tg:1", "event", "текст"); err == nil {
		t.Fatal("must enforce the per-owner active site limit")
	}
	if _, err := svc.Create(context.Background(), "tg:2", "event", "текст"); err != nil {
		t.Fatalf("the limit must be per owner, not global: %v", err)
	}
}

func TestSetUnlimitedOwnersExemptsFromPerUserLimit(t *testing.T) {
	svc := testService(t, nil)
	svc.SetPerUserLimit(2)
	svc.SetUnlimitedOwners(map[string]bool{"tg:1": true})
	for i := 0; i < 5; i++ {
		if _, err := svc.Create(context.Background(), "tg:1", "event", "текст"); err != nil {
			t.Fatalf("create %d for an unlimited owner: %v", i, err)
		}
	}
	// Still enforced for everyone not on the list.
	for i := 0; i < 2; i++ {
		if _, err := svc.Create(context.Background(), "tg:2", "event", "текст"); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	if _, err := svc.Create(context.Background(), "tg:2", "event", "текст"); err == nil {
		t.Fatal("tg:2 is not unlimited, must still be capped")
	}
}

func TestSetRedirectSendsPublicPageElsewhere(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetRedirect("tg:1", site.Slug, "https://example.com/mockup"); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	req := httptest.NewRequest("GET", "/i/"+site.Slug, nil)
	req.SetPathValue("slug", site.Slug)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://example.com/mockup" {
		t.Fatalf("status=%d location=%q", rec.Code, rec.Header().Get("Location"))
	}
	// Wrong owner cannot repoint someone else's site.
	if _, err := svc.SetRedirect("tg:2", site.Slug, "https://evil.example"); !errors.Is(err, ErrOwner) {
		t.Fatalf("err = %v, want ErrOwner", err)
	}
}

// Review item 7: every /i/* response (page, QR, thank-you, photo) must set
// nosniff, no-referrer and a CSP with frame-ancestors 'none'.
func TestPublicEndpointsSetSecurityHeaders(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), RSVP: true})
	if err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	photoID, err := svc.RememberPhoto("tg:1", png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := svc.attachPhotos(site, site.Content, photoID)
	if err != nil {
		t.Fatal(err)
	}
	site, err = svc.store.Update("tg:1", site.Slug, content)
	if err != nil {
		t.Fatal(err)
	}

	check := func(t *testing.T, name string, header http.Header) {
		t.Helper()
		if header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options = %q", name, header.Get("X-Content-Type-Options"))
		}
		if header.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: Referrer-Policy = %q", name, header.Get("Referrer-Policy"))
		}
		if !strings.Contains(header.Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s: CSP = %q", name, header.Get("Content-Security-Policy"))
		}
	}

	h := NewHandler(svc, func(context.Context, string, string) {})

	get := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug, nil)
	get.SetPathValue("slug", site.Slug)
	getOut := httptest.NewRecorder()
	h.ServeHTTP(getOut, get)
	check(t, "page", getOut.Header())

	qr := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug+"/qr.svg", nil)
	qr.SetPathValue("slug", site.Slug)
	qrOut := httptest.NewRecorder()
	h.ServeQR(qrOut, qr)
	check(t, "qr", qrOut.Header())

	photo := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug+"/p/"+photoID+".jpg", nil)
	photo.SetPathValue("slug", site.Slug)
	photo.SetPathValue("photoID", photoID)
	photoOut := httptest.NewRecorder()
	h.ServePhoto(photoOut, photo)
	check(t, "photo", photoOut.Header())
	if photoOut.Code != http.StatusOK {
		t.Fatalf("photo status %d", photoOut.Code)
	}

	thanks := postRSVP(site.Slug, url.Values{"name": {"Гость"}, "answer": {"yes"}, "guests": {"1"}})
	thanks.SetPathValue("slug", site.Slug)
	thanksOut := httptest.NewRecorder()
	h.ServeHTTP(thanksOut, thanks)
	check(t, "thank-you", thanksOut.Header())
}

// Review item 5: the full photo path — decode what the person sent in chat,
// strip EXIF/GPS by re-encoding through a decoded image.Image (the stdlib
// JPEG decoder never retains the APP1 Exif segment, and the encoder never
// writes one back), resize to the 1600px cap, store under data/sites/<id>,
// and serve it back. This fixture embeds a fake EXIF APP1 marker with a
// GPS-looking string in the *input* JPEG and asserts it is gone from the
// bytes actually stored and served.
// Regression: photoToken used \bphoto_[A-Za-z0-9_-]{8,64}\b. Go's \b is
// defined against \w ([0-9A-Za-z_]); when a generated id happened to end in
// "-" (valid in this charset but not \w), the trailing \b failed and the
// extracted token was silently one character short of the real id, so the
// durable pending photo was never attached. This pins an id ending in "-".
func TestAttachPhotosMatchesIDEndingInHyphen(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	const id = "photo_AAAAAAAAAAAAAAA-" // deliberately ends in '-'
	if err := writePendingPhoto(svc.pendingPath("tg:1", id), []byte("jpeg-bytes")); err != nil {
		t.Fatal(err)
	}

	content, _, err := svc.attachPhotos(site, site.Content, "[Фото для мини-сайта: "+id+"]")
	if err != nil {
		t.Fatal(err)
	}
	if len(content.Photos) != 1 || content.Photos[0].URL != id {
		t.Fatalf("attachPhotos did not capture the full id ending in '-': %#v", content.Photos)
	}
}

func TestPendingPhotoSurvivesRestartAndUncaptionedUpdateAttachesIt(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, nil, "https://ziz.example.kz")
	site, err := store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc.RememberPhoto("tg:1", png, "image/png") // no caption at messenger ingress
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(svc.pendingPath("tg:1", id)); err != nil {
		t.Fatalf("pending photo was not persisted: %v", err)
	}

	// A fresh Service has no process memory from the upload. The natural text
	// must still use the latest waiting photo instead of requiring its id.
	reopened, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	restarted := NewService(reopened, nil, "https://ziz.example.kz")
	result, err := restarted.Update(context.Background(), "tg:1", site.Slug, "Добавь фото в приглашение")
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Site.Content.Photos) != 1 || result.Site.Content.Photos[0].URL != id {
		t.Fatalf("uncaptioned pending photo was not attached: %#v", result.Site.Content.Photos)
	}
	if result.PhotosAdded != 1 {
		t.Fatalf("PhotosAdded = %d, want 1", result.PhotosAdded)
	}
	if _, ok := restarted.Photo(site.Slug, id); !ok {
		t.Fatal("attached photo is not available from the site after restart")
	}
	if _, err := os.Stat(restarted.pendingPath("tg:1", id)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("claimed pending photo remains on disk: %v", err)
	}
}

func TestUncaptionedUpdateAttachesRecentPhotosInSendingOrderUpToSiteLimit(t *testing.T) {
	svc := testService(t, nil)
	now := time.Now()
	svc.now = func() time.Time { return now }
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}

	oldID, err := svc.RememberPhoto("tg:1", png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	oldPath := svc.pendingPath("tg:1", oldID)
	oldAt := now.Add(-pendingPhotoAttachWindow - time.Second)
	if err := os.Chtimes(oldPath, oldAt, oldAt); err != nil {
		t.Fatal(err)
	}

	var ids []string
	for i := 0; i < maxSitePhotos+2; i++ {
		id, err := svc.RememberPhoto("tg:1", png, "image/png")
		if err != nil {
			t.Fatalf("RememberPhoto %d: %v", i, err)
		}
		at := now.Add(-pendingPhotoAttachWindow + time.Duration(i+1)*time.Second)
		if err := os.Chtimes(svc.pendingPath("tg:1", id), at, at); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}

	result, err := svc.Update(context.Background(), "tg:1", site.Slug, "Добавь фото в приглашение")
	if err != nil {
		t.Fatal(err)
	}
	if result.PhotosAdded != maxSitePhotos {
		t.Fatalf("PhotosAdded = %d, want %d", result.PhotosAdded, maxSitePhotos)
	}
	if len(result.Site.Content.Photos) != maxSitePhotos {
		t.Fatalf("attached %d photos, want %d", len(result.Site.Content.Photos), maxSitePhotos)
	}
	for i, photo := range result.Site.Content.Photos {
		if photo.URL != ids[i] {
			t.Fatalf("photo %d = %q, want %q (sending order)", i, photo.URL, ids[i])
		}
	}
	for _, id := range ids[maxSitePhotos:] {
		if _, err := os.Stat(svc.pendingPath("tg:1", id)); err != nil {
			t.Fatalf("overflow photo %q must remain pending: %v", id, err)
		}
	}
	if _, err := os.Stat(oldPath); err != nil {
		t.Fatalf("photo older than 30 minutes must remain pending: %v", err)
	}
}

func TestPendingPhotoTTLCleansExpiredFilesAtStartup(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(store, nil, "https://ziz.example.kz")
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc.RememberPhoto("tg:1", png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	path := svc.pendingPath("tg:1", id)
	expired := time.Now().Add(-pendingPhotoTTL - time.Minute)
	if err := os.Chtimes(path, expired, expired); err != nil {
		t.Fatal(err)
	}

	reopened, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	_ = NewService(reopened, nil, "https://ziz.example.kz")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired pending photo survived startup cleanup: %v", err)
	}
}

func TestPendingPhotoLimitIsPerOwner(t *testing.T) {
	svc := testService(t, nil)
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxPendingPhotos; i++ {
		if _, err := svc.RememberPhoto("tg:1", png, "image/png"); err != nil {
			t.Fatalf("photo %d: %v", i, err)
		}
	}
	if _, err := svc.RememberPhoto("tg:1", png, "image/png"); err == nil {
		t.Fatalf("owner accepted more than %d pending photos", maxPendingPhotos)
	}
	if _, err := svc.RememberPhoto("tg:2", png, "image/png"); err != nil {
		t.Fatalf("limit leaked into another owner: %v", err)
	}
}

func TestRememberPhotoStripsEXIFAndGPS(t *testing.T) {
	// 4x4 JPEG with a forged APP1 "Exif" segment spliced in right after the
	// SOI marker (0xFFD8), containing both the "Exif" tag and a GPS-looking
	// payload that must not survive the round trip.
	const inputWithFakeEXIF = "/9j/4QA5RXhpZgAARkFLRS1HUFMtQ09PUkRJTkFURVMtNTEuMSw3MS40LVNIT1VMRC1OT1QtU1VSVklWRf/bAIQAAwICAwICAwMDAwQDAwQFCAUFBAQFCgcHBggMCgwMCwoLCw0OEhANDhEOCwsQFhARExQVFRUMDxcYFhQYEhQVFAEDBAQFBAUJBQUJFA0LDRQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQUFBQU/8AAEQgABAAEAwEiAAIRAQMRAf/EAaIAAAEFAQEBAQEBAAAAAAAAAAABAgMEBQYHCAkKCxAAAgEDAwIEAwUFBAQAAAF9AQIDAAQRBRIhMUEGE1FhByJxFDKBkaEII0KxwRVS0fAkM2JyggkKFhcYGRolJicoKSo0NTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uHi4+Tl5ufo6erx8vP09fb3+Pn6AQADAQEBAQEBAQEBAAAAAAAAAQIDBAUGBwgJCgsRAAIBAgQEAwQHBQQEAAECdwABAgMRBAUhMQYSQVEHYXETIjKBCBRCkaGxwQkjM1LwFWJy0QoWJDThJfEXGBkaJicoKSo1Njc4OTpDREVGR0hJSlNUVVZXWFlaY2RlZmdoaWpzdHV2d3h5eoKDhIWGh4iJipKTlJWWl5iZmqKjpKWmp6ipqrKztLW2t7i5usLDxMXGx8jJytLT1NXW19jZ2uLj5OXm5+jp6vLz9PX29/j5+v/aAAwDAQACEQMRAD8AsfD39n7wV/wi9r/xLP1HoPauk/4Z+8Ff9Az9R/hXR/D3/kV7X/PYV0lfmWKzTHe3n++lu+rO7Ic6zL+ysN/tE/gj9p9j/9k="

	raw, err := base64.StdEncoding.DecodeString(inputWithFakeEXIF)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte("Exif")) || !bytes.Contains(raw, []byte("51.1,71.4")) {
		t.Fatal("test fixture itself does not contain the EXIF/GPS marker it is supposed to test for")
	}

	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	photoID, err := svc.RememberPhoto("tg:1", raw, "image/jpeg")
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := svc.attachPhotos(site, site.Content, photoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.Update("tg:1", site.Slug, content); err != nil {
		t.Fatal(err)
	}
	stored, err := os.ReadFile(filepath.Join(svc.store.mediaDir, site.ID, photoID+".jpg"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(stored, []byte("Exif")) || bytes.Contains(stored, []byte("51.1,71.4")) || bytes.Contains(stored, []byte("GPS")) {
		t.Fatalf("stored photo still contains EXIF/GPS bytes (%d bytes)", len(stored))
	}
	// And it must still be the re-encoded JPEG ServePhoto will actually serve.
	served, ok := svc.Photo(site.Slug, photoID)
	if !ok || !bytes.Equal(served, stored) {
		t.Fatalf("Service.Photo did not return the same stripped bytes written to disk")
	}
}

// Review item 5: a hidden site's photo must 404, exactly like its page and
// QR already do — a scanner must not be able to fetch gallery images for a
// site the owner took down.
func TestHiddenSitePhotoIs404(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru")})
	if err != nil {
		t.Fatal(err)
	}
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAIAAACQd1PeAAAAEUlEQVR4nAAEAPv/Av8AAAMAAwkBAvk/Y+MAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	photoID, err := svc.RememberPhoto("tg:1", png, "image/png")
	if err != nil {
		t.Fatal(err)
	}
	content, _, err := svc.attachPhotos(site, site.Content, photoID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.store.Update("tg:1", site.Slug, content); err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)

	// Published: the photo is reachable.
	okReq := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug+"/p/"+photoID+".jpg", nil)
	okReq.SetPathValue("slug", site.Slug)
	okReq.SetPathValue("photoID", photoID)
	okOut := httptest.NewRecorder()
	h.ServePhoto(okOut, okReq)
	if okOut.Code != http.StatusOK {
		t.Fatalf("published site photo status = %d, want 200", okOut.Code)
	}

	if _, err := svc.Hide("tg:1", site.Slug); err != nil {
		t.Fatal(err)
	}

	hiddenReq := httptest.NewRequest(http.MethodGet, "/i/"+site.Slug+"/p/"+photoID+".jpg", nil)
	hiddenReq.SetPathValue("slug", site.Slug)
	hiddenReq.SetPathValue("photoID", photoID)
	hiddenOut := httptest.NewRecorder()
	h.ServePhoto(hiddenOut, hiddenReq)
	if hiddenOut.Code != http.StatusNotFound {
		t.Fatalf("hidden site photo status = %d, want 404", hiddenOut.Code)
	}
}
