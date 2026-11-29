package config

import (
	"strings"
	"testing"
)

func TestMeetupConfig(t *testing.T) {
	for _, tc := range []struct {
		value            string
		enabled, invalid bool
	}{
		{"", false, false}, {"off", false, false}, {"on", true, false}, {"ON", true, false}, {"maybe", false, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("ZIZ_MEETUP", tc.value)
			var c Config
			err := loadFeatureToggles(&c)
			if tc.invalid {
				if err == nil || !strings.Contains(err.Error(), "ZIZ_MEETUP") {
					t.Fatalf("error = %v", err)
				}
				return
			}
			if err != nil || c.Meetup != tc.enabled {
				t.Fatalf("error = %v, Meetup = %v", err, c.Meetup)
			}
		})
	}
}
