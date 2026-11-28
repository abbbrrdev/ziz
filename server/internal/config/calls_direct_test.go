package config

import "testing"

func TestCallsDirectRequiresExplicitOn(t *testing.T) {
	for _, tc := range []struct {
		value   string
		want    bool
		invalid bool
	}{
		{"", false, false}, {"off", false, false}, {"on", true, false}, {"yes", false, true},
	} {
		t.Run(tc.value, func(t *testing.T) {
			t.Setenv("ZIZ_CALLS_DIRECT", tc.value)
			c := new(Config)
			err := loadCalls(c)
			if (err != nil) != tc.invalid {
				t.Fatalf("err=%v", err)
			}
			if err == nil && c.CallsDirect != tc.want {
				t.Fatalf("direct=%v", c.CallsDirect)
			}
		})
	}
}
