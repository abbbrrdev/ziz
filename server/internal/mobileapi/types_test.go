package mobileapi

import (
	"encoding/json"
	"testing"
)

// TestChoiceOptionUnmarshalsOldBareStringShape is the regression test for a
// real outage risk: Message.Options/RichPayload.Options used to be a bare
// []string before Label/Value split apart. The journal is one encrypted
// blob per person decoded in a single json.Unmarshal (Journal.readLocked) —
// without this fallback, one pre-existing "choices" entry anywhere in
// someone's history would fail to decode the entire file, breaking every
// future read and write (Append reads first) for that person.
func TestChoiceOptionUnmarshalsOldBareStringShape(t *testing.T) {
	var opts []ChoiceOption
	if err := json.Unmarshal([]byte(`["18:00","19:00 у бара"]`), &opts); err != nil {
		t.Fatalf("old []string shape must still decode: %v", err)
	}
	want := []ChoiceOption{{Label: "18:00", Value: "18:00"}, {Label: "19:00 у бара", Value: "19:00 у бара"}}
	if len(opts) != len(want) || opts[0] != want[0] || opts[1] != want[1] {
		t.Fatalf("opts = %#v, want %#v", opts, want)
	}

	// The new object shape must still round-trip normally.
	opts = nil
	if err := json.Unmarshal([]byte(`[{"label":"Del Papa","value":"Del Papa, ул. Кенесары 42"}]`), &opts); err != nil {
		t.Fatalf("new shape must decode: %v", err)
	}
	if len(opts) != 1 || opts[0].Label != "Del Papa" || opts[0].Value != "Del Papa, ул. Кенесары 42" {
		t.Fatalf("opts = %#v", opts)
	}
}
