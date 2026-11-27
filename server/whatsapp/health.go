package main

import (
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

// HealthStatus returns the connection state and time of the last WhatsApp event.
func (c *channel) HealthStatus() (connected bool, loggedOut bool, lastEvent time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connected, c.loggedOut, c.lastEvent
}

func (c *channel) recordEvent(evt any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lastEvent = time.Now()
	switch evt.(type) {
	case *events.Connected:
		c.connected = true
		c.loggedOut = false
	case *events.Disconnected:
		c.connected = false
	case *events.LoggedOut:
		c.connected = false
		c.loggedOut = true
	}
}

func (c *channel) markDisconnected() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.connected = false
}
