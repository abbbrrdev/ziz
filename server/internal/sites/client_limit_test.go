package sites

import (
	"fmt"
	"github.com/rauan/ziz/internal/sites/templates"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestRSVPClientLimitDoesNotExhaustSharedLimit(t *testing.T) {
	svc := testService(t, nil)
	site, err := svc.store.Create("tg:1", templates.SiteContent{Kind: kindNamed("event"), Style: "classic", Theme: "studio", Lang: templates.Lang("ru"), RSVP: true})
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, nil)
	submit := func(ip string, i int) int {
		req := postRSVP(site.Slug, url.Values{"name": {fmt.Sprint(i)}, "answer": {"yes"}, "guests": {"1"}})
		req.RemoteAddr = ip + ":1000"
		req.SetPathValue("slug", site.Slug)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 15; i++ {
		if status := submit("198.51.100.1", i); status != http.StatusOK {
			t.Fatalf("request %d: %d", i, status)
		}
	}
	for i := 0; i < 20; i++ {
		if status := submit("198.51.100.1", i); status != http.StatusTooManyRequests {
			t.Fatalf("blocked client: %d", status)
		}
	}
	if status := submit("198.51.100.2", 100); status != http.StatusOK {
		t.Fatalf("another client blocked: %d", status)
	}
}
