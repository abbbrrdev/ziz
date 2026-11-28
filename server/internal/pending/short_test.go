package pending

import (
	"encoding/json"
	"testing"
	"time"
)

func TestShortActionExpiresExactlyAtDeadline(t *testing.T) {
	s := openTest(t)
	start := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return start }
	a, _, err := s.CreateShort("owner", "live_call_offer", "call-1", json.RawMessage(`{"time":"20:30"}`), "Время 20:30", 60*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !a.ExpiresAt.Equal(start.Add(time.Minute)) {
		t.Fatalf("expiry %v", a.ExpiresAt)
	}
	s.now = func() time.Time { return start.Add(time.Minute) }
	if _, err = s.Resolve(a.ID, "owner", true); err != ErrExpired {
		t.Fatalf("late decision: %v", err)
	}
	if _, _, err = s.CreateShort("owner", "live_call_offer", "call-1", nil, "условие", 0); err == nil {
		t.Fatal("zero TTL accepted")
	}
	if _, _, err = s.CreateShort("owner", "live_call_offer", "call-1", nil, "условие", TTL+time.Second); err == nil {
		t.Fatal("TTL too long")
	}
}
func TestShortActionIsBoundToOwnerAndResolvedOnce(t *testing.T) {
	s := openTest(t)
	a, _, err := s.CreateShort("owner", "live_call_offer", "call-1", json.RawMessage(`{"time":"20:30"}`), "Время 20:30", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(a.ID, "other", true); err != ErrForbidden {
		t.Fatalf("owner bypass: %v", err)
	}
	if _, err = s.Resolve(a.ID, "owner", true); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(a.ID, "owner", true); err != ErrResolved {
		t.Fatalf("replay: %v", err)
	}
}
