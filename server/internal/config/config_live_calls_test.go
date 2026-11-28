package config

import (
	"strings"
	"testing"
)

func TestLiveCallsConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		value   string
		enabled bool
		wantErr bool
	}{
		{name: "default", value: ""},
		{name: "off", value: "off"},
		{name: "on", value: "on", enabled: true},
		{name: "case insensitive", value: "ON", enabled: true},
		{name: "invalid", value: "maybe", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ZIZ_LIVE_CALLS", tc.value)
			var c Config
			err := loadCalls(&c)
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "ZIZ_LIVE_CALLS") {
					t.Fatalf("loadCalls error = %v, want ZIZ_LIVE_CALLS error", err)
				}
				return
			}
			if err != nil || c.LiveCalls != tc.enabled {
				t.Fatalf("loadCalls = %v, LiveCalls = %v; want %v", err, c.LiveCalls, tc.enabled)
			}
		})
	}
}
