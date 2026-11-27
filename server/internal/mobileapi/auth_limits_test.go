package mobileapi

import (
	"fmt"
	"testing"
	"time"
)

func TestClientAndGlobalAuthLimitsAreIndependent(t *testing.T) {
	s, now := newTestAuthStore(t)
	for i := 0; i < RateLimitMax; i++ {
		if ok, err := s.AllowClientIP("198.51.100.1"); err != nil || !ok {
			t.Fatalf("client %d: %v %v", i, ok, err)
		}
	}
	if ok, _ := s.AllowClientIP("198.51.100.1"); ok {
		t.Fatal("client limit bypassed")
	}
	if ok, err := s.AllowClientIP("198.51.100.2"); err != nil || !ok {
		t.Fatalf("second client blocked: %v %v", ok, err)
	}
	s.mu.Lock()
	s.d.Limits["global:auth-start"] = make([]time.Time, GlobalRateLimitMax)
	for i := range s.d.Limits["global:auth-start"] {
		s.d.Limits["global:auth-start"][i] = *now
	}
	s.mu.Unlock()
	if ok, err := s.AllowClientIP(fmt.Sprint("198.51.100.3")); err != nil || ok {
		t.Fatalf("global limit: %v %v", ok, err)
	}
	*now = now.Add(RateLimitWin + time.Second)
	if ok, err := s.AllowClientIP("198.51.100.1"); err != nil || !ok {
		t.Fatalf("window expiry: %v %v", ok, err)
	}
}
