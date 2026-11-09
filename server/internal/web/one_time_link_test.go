package web

import (
	"strings"
	"testing"
	"time"
)

func TestOneTimeLinkSignedExpiringAndSingleUse(t *testing.T) {
	key := make([]byte, 32)
	l, err := NewOneTimeLink(key, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	token, err := l.Issue("session-1")
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.Consume(token)
	if err != nil || got != "session-1" {
		t.Fatalf("consume=%q, %v", got, err)
	}
	if _, err = l.Consume(token); err == nil {
		t.Fatal("token reused")
	}
	tampered := token[:len(token)-1] + "A"
	if _, err = l.Consume(tampered); err == nil {
		t.Fatal("tampered token accepted")
	}
	other, _ := NewOneTimeLink([]byte(strings.Repeat("x", 32)), time.Minute)
	if _, err = other.Consume(token); err == nil {
		t.Fatal("wrong key accepted")
	}
	l.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	valid, _ := l.Issue("expired")
	l.now = func() time.Time { return time.Now().Add(4 * time.Minute) }
	if _, err = l.Consume(valid); err == nil {
		t.Fatal("expired token accepted")
	}
}
