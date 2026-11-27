package main

import (
	"go.mau.fi/whatsmeow/types/events"
	"testing"
)

func TestHealthStatus(t *testing.T) {
	c := &channel{}
	connected, loggedOut, last := c.HealthStatus()
	if connected || loggedOut || !last.IsZero() {
		t.Fatal("initial status")
	}
	c.recordEvent(&events.Connected{})
	connected, loggedOut, last = c.HealthStatus()
	if !connected || loggedOut || last.IsZero() {
		t.Fatal("connected status")
	}
	c.recordEvent(&events.Disconnected{})
	connected, loggedOut, _ = c.HealthStatus()
	if connected || loggedOut {
		t.Fatal("disconnected status")
	}
	c.recordEvent(&events.LoggedOut{})
	connected, loggedOut, _ = c.HealthStatus()
	if connected || !loggedOut {
		t.Fatal("logged out status")
	}
	c.recordEvent(&events.Connected{})
	connected, loggedOut, _ = c.HealthStatus()
	if !connected || loggedOut {
		t.Fatal("reconnected status")
	}
}
