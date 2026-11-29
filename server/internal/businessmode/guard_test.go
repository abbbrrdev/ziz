package businessmode

import (
	"strings"
	"testing"
)

func TestRefundRepliesTriggerHandoff(t *testing.T) {
	for _, tc := range []struct{ input, trigger string }{
		{"верните деньги", "передаю администратору"},
		{"I want a refund", "transfer you to"},
		{"қайтар ақша", "әкімшіге жолдаймын"},
	} {
		reply, ok := FixedReply(Profile{Name: "Salon"}, tc.input)
		if !ok || !strings.Contains(strings.ToLower(reply), tc.trigger) {
			t.Errorf("FixedReply(%q) = %q, %v, want handoff marker %q", tc.input, reply, ok, tc.trigger)
		}
	}
}
