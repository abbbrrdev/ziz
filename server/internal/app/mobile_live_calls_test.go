package app

import "testing"

func TestMobileLiveCallsSkillGate(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	const handle = "wa:1"

	if a.skillGate(handle, "live_calls") {
		t.Fatal("live calls should be disabled when globally unavailable")
	}
	a.cfg.LiveCalls = true
	if !a.skillGate(handle, "live_calls") {
		t.Fatal("live calls should be enabled by default")
	}
	if _, err := a.mobile.skills.SetEnabled(handle, "live-calls", false, a.mobileSkillDefs(handle)); err != nil {
		t.Fatal(err)
	}
	if a.skillGate(handle, "live_calls") {
		t.Fatal("live calls should respect the personal toggle")
	}
	if !a.skillGate("wa:2", "live_calls") {
		t.Fatal("personal toggle should not affect other users")
	}
}
