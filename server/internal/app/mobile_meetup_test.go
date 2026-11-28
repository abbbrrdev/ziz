package app

import "testing"

func TestMobileMeetupSkillGate(t *testing.T) {
	a, _ := newMobileChatTestApp(t, &scriptedMobileLLM{})
	const handle = "wa:1"
	if a.skillGate(handle, "meetup") {
		t.Fatal("meetup should be globally disabled")
	}
	a.cfg.Meetup = true
	if !a.skillGate(handle, "meetup") {
		t.Fatal("meetup should be enabled by default")
	}
	if _, err := a.mobile.skills.SetEnabled(handle, "meetup", false, a.mobileSkillDefs(handle)); err != nil {
		t.Fatal(err)
	}
	if a.skillGate(handle, "meetup") {
		t.Fatal("personal toggle ignored")
	}
	if !a.skillGate("wa:2", "meetup") {
		t.Fatal("toggle affected another user")
	}
}
