package voice

import (
	"testing"
	"time"
)

func TestOwnerHoldLimits(t *testing.T) {
	now := time.Unix(100, 0)
	h := newFilteredOwnerHold(now)
	if h.repeat(now.Add(14*time.Second)) || !h.repeat(now.Add(15*time.Second)) || h.repeat(now.Add(29*time.Second)) || !h.repeat(now.Add(30*time.Second)) {
		t.Fatal("wrong repeat rate")
	}
	if !h.resolve(now.Add(59*time.Second)) || h.resolve(now.Add(60*time.Second)) || h.repeat(now.Add(60*time.Second)) {
		t.Fatal("wrong deadline")
	}
}
