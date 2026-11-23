package browser

import "testing"

func TestHeaderValueIsCaseInsensitive(t *testing.T) {
	headers := map[string]string{"authorization": "Bearer abc"}
	v, ok := headerValue(headers, "Authorization")
	if !ok || v != "Bearer abc" {
		t.Fatalf("headerValue = %q, %v", v, ok)
	}
	if _, ok := headerValue(headers, "X-Missing"); ok {
		t.Fatal("expected missing header to not be found")
	}
}

func TestHostOf(t *testing.T) {
	if got := hostOf("https://api.kino.kz/new-mediator/seances/hall-plan-prices?city_id=2"); got != "api.kino.kz" {
		t.Fatalf("hostOf = %q", got)
	}
	if got := hostOf("not a url"); got != "" {
		t.Fatalf("hostOf(invalid) = %q, want empty", got)
	}
}

func TestNoteCDPEventCapturesAuthorizationHeaderByHost(t *testing.T) {
	s := &Session{}
	s.noteCDPEvent("Network.requestWillBeSent", "req1", "https://api.kino.kz/new-mediator/seances/hall-plan-prices", map[string]string{"Authorization": "Bearer xyz", "Accept-Language": "ru"})

	got, ok := s.CapturedAuthHeader("api.kino.kz")
	if !ok || got != "Bearer xyz" {
		t.Fatalf("CapturedAuthHeader = %q, %v", got, ok)
	}
	if _, ok := s.CapturedAuthHeader("kino.kz"); ok {
		t.Fatal("must not match a different host")
	}
}

func TestNoteCDPEventIgnoresRequestsWithoutAuthHeader(t *testing.T) {
	s := &Session{}
	s.noteCDPEvent("Network.requestWillBeSent", "req1", "https://api.kino.kz/public", map[string]string{"Accept": "application/json"})
	if _, ok := s.CapturedAuthHeader("api.kino.kz"); ok {
		t.Fatal("expected no captured header")
	}
}
