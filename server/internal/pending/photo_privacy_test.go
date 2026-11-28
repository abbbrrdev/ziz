package pending

import (
	"encoding/json"
	"testing"
)

func TestPhotoPrivacyScrubAndForget(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Create("group", "photo_action", "person", json.RawMessage(`{"secret":"private"}`), "private")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.BindBatch(a.ID, "batch"); err != nil {
		t.Fatal(err)
	}
	batches, err := s.ForgetOwner("person")
	if err != nil || len(batches) != 1 || batches[0] != "batch" {
		t.Fatalf("batches=%v error=%v", batches, err)
	}
	if _, ok := s.Get(a.ID); ok {
		t.Fatal("group action survived owner erasure")
	}
	b, _, err := s.Create("person", "photo_action", "person", json.RawMessage(`{"secret":"private"}`), "private")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Resolve(b.ID, "person", true); err != nil {
		t.Fatal(err)
	}
	if err = s.ScrubPhoto(b.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(b.ID)
	if len(got.Args) != 0 || got.Summary == "private" {
		t.Fatalf("data not scrubbed: %+v", got)
	}
	if _, err = s.Resolve(b.ID, "person", true); err != ErrResolved {
		t.Fatalf("replay: %v", err)
	}
}
