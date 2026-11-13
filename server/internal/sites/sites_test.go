package sites

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	store, err := Open(t.TempDir())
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
	json := `{"kind":"wedding","style":"nope","theme":"bad","lang":"wrong","date_iso":"2026-99-45","dress_colors":["#123456","red","#abcdef"],"photos":[{"url":"http://bad.example/a.jpg"},{"url":"https://safe.example/a.jpg","alt":"ok"}],"socials":["javascript:alert(1)","https://social.example/a"]}`
	svc := testService(t, NewFiller(siteModel{toolJSON(json)}, nil))
	result, err := svc.Create(context.Background(), "tg:1", "wedding", "14 марта 2027")
	if err != nil {
		t.Fatal(err)
	}
	c := result.Site.Content
	if c.Style != "classic" || c.Theme != "ivory" || c.Lang != templates.Lang("ru") || c.DateISO != "" {
		t.Fatalf("invalid fields were retained: %#v", c)
	}
	if len(c.DressColors) != 2 || len(c.Photos) != 1 || len(c.Socials) != 1 {
		t.Fatalf("unsafe URLs/colors were retained: %#v", c)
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

	for i := 0; i < 5; i++ {
		r := postRSVP(site.Slug, url.Values{"name": {"Гость"}, "answer": {"yes"}, "guests": {"2"}})
		r.SetPathValue("slug", site.Slug)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		if out.Code != http.StatusOK {
			t.Fatalf("reply %d status %d", i, out.Code)
		}
	}
	limited := postRSVP(site.Slug, url.Values{"name": {"Шестой"}, "answer": {"yes"}, "guests": {"1"}})
	limited.SetPathValue("slug", site.Slug)
	limitedOut := httptest.NewRecorder()
	h.ServeHTTP(limitedOut, limited)
	if limitedOut.Code != http.StatusTooManyRequests {
		t.Fatalf("rate limit status %d", limitedOut.Code)
	}
	if len(notices) != 5 {
		t.Fatalf("notices = %d, want 5", len(notices))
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
