package config

import (
	"strings"
	"testing"
)

func TestValidateListeners(t *testing.T) {
	for _, tc := range []struct {
		name, http, desktop, health string
		conflict                    bool
	}{
		{"same loopback", "127.0.0.1:5000", "127.0.0.1:5000", "127.0.0.1:5004", true},
		{"ipv4 wildcard", "0.0.0.0:5000", "127.0.0.1:5000", "127.0.0.1:5004", true},
		{"ipv6 wildcard dual stack", "[::]:5000", "127.0.0.1:5000", "127.0.0.1:5004", true},
		{"empty host wildcard", ":5000", "[::1]:5000", "127.0.0.1:5004", true},
		{"localhost ipv6", "localhost:5000", "[::1]:5000", "127.0.0.1:5004", true},
		{"different interfaces", "127.0.0.1:5000", "127.0.0.2:5000", "127.0.0.1:5004", false},
		{"different families", "0.0.0.0:5000", "[::1]:5000", "127.0.0.1:5004", false},
		{"different ports", "127.0.0.1:5000", "127.0.0.1:5001", "127.0.0.1:5004", false},
		{"ephemeral ports", "127.0.0.1:0", "127.0.0.1:0", "127.0.0.1:5004", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := &Config{HTTPAddr: tc.http, DesktopAddr: tc.desktop, PublicAddr: "127.0.0.1:5002", TunnelAddr: "127.0.0.1:5003", HealthAddr: tc.health}
			err := validateListeners(c)
			if (err != nil) != tc.conflict {
				t.Fatalf("got %v, conflict %v", err, tc.conflict)
			}
			if err != nil && (!strings.Contains(err.Error(), "ZIZ_HTTP_ADDR") || !strings.Contains(err.Error(), "ZIZ_DESKTOP_ADDR")) {
				t.Fatalf("missing env names: %v", err)
			}
		})
	}
}

func TestHealthLoopbackOnly(t *testing.T) {
	for _, addr := range []string{":8792", "0.0.0.0:8792", "[::]:8792", "192.0.2.1:8792"} {
		c := &Config{HTTPAddr: "127.0.0.1:8787", PublicAddr: "127.0.0.1:8790", TunnelAddr: "127.0.0.1:8791", HealthAddr: addr}
		if err := validateListeners(c); err == nil || !strings.Contains(err.Error(), "ZIZ_HEALTH_ADDR") {
			t.Errorf("%s: %v", addr, err)
		}
	}
}

func TestProtectedListenersRequireLoopbackIP(t *testing.T) {
	for _, name := range []string{"health", "tunnel"} {
		for _, addr := range []string{"localhost:8792", "[::1%lo0]:8792", "192.0.2.1:8792", ":8792"} {
			t.Run(name+"/"+addr, func(t *testing.T) {
				c := &Config{HTTPAddr: "127.0.0.1:8787", PublicAddr: "127.0.0.1:8790", TunnelAddr: "127.0.0.1:8791", HealthAddr: "127.0.0.1:8792"}
				env := "ZIZ_HEALTH_ADDR"
				if name == "health" {
					c.HealthAddr = addr
				} else {
					c.TunnelAddr = addr
					env = "ZIZ_TUNNEL_ADDR"
				}
				if err := validateListeners(c); err == nil || !strings.Contains(err.Error(), env) {
					t.Fatalf("got %v", err)
				}
			})
		}
	}
}

func TestLoadRejectsDesktopHealthConflict(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "sk-test")
	t.Setenv("ZIZ_CHANNEL", "telegram")
	t.Setenv("TELEGRAM_BOT_TOKEN", "123:abc")
	t.Setenv("ZIZ_DESKTOP_ADDR", "0.0.0.0:8788")
	t.Setenv("ZIZ_HEALTH_ADDR", "127.0.0.1:8788")
	_, err := Load("does-not-exist.env")
	if err == nil || !strings.Contains(err.Error(), "ZIZ_DESKTOP_ADDR") || !strings.Contains(err.Error(), "ZIZ_HEALTH_ADDR") {
		t.Fatalf("got %v", err)
	}
}
