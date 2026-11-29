package meetup

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVoterNamesRequireVoteAndStayPrivate(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, err := s.Create(input(now), now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetVoterName(m.GroupID, m.ID, "tg:2", "Алия"); err == nil {
		t.Fatal("accepted name without vote")
	}
	if err = s.Vote(m.GroupID, m.ID, "tg:2", "first", now); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", strings.Repeat("А", 41), "Алия\n@everyone", "Алия <script>"} {
		if err = s.SetVoterName(m.GroupID, m.ID, "tg:2", name); err == nil {
			t.Fatalf("accepted invalid name %q", name)
		}
	}
	if err = s.SetVoterName("other", m.ID, "tg:2", "Алия"); err == nil {
		t.Fatal("cross-group name accepted")
	}
	if err = s.SetVoterName(m.GroupID, m.ID, "tg:2", "Алия"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("Алия")) {
		t.Fatal("name is not encrypted")
	}
	got, ok := s.Get(m.GroupID, m.ID)
	if !ok || got.VoterNames["tg:2"] != "Алия" {
		t.Fatalf("name missing: %+v", got.VoterNames)
	}
	got.VoterNames["tg:2"] = "changed"
	again, _ := s.Get(m.GroupID, m.ID)
	if again.VoterNames["tg:2"] != "Алия" {
		t.Fatal("name map was not copied")
	}
	if err = s.RemoveVote(m.GroupID, m.ID, "tg:2", now); err != nil {
		t.Fatal(err)
	}
	again, _ = s.Get(m.GroupID, m.ID)
	if len(again.VoterNames) != 0 {
		t.Fatal("name survived vote withdrawal")
	}
}

func TestVoterNamesRemovedByDeletionAndReschedule(t *testing.T) {
	s := newStore(t)
	now := time.Now()
	m, err := s.Create(input(now), now)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"tg:2", "tg:3"} {
		if err = s.Vote(m.GroupID, m.ID, v, "first", now); err != nil {
			t.Fatal(err)
		}
		if err = s.SetVoterName(m.GroupID, m.ID, v, "Алия"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.DeleteOwner("tg:2"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(m.GroupID, m.ID)
	if _, ok := got.VoterNames["tg:2"]; ok {
		t.Fatal("name survived data deletion")
	}
	if err = s.Reschedule(m.GroupID, m.ID, m.Organizer, m.Slots, now); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(m.GroupID, m.ID)
	if len(got.VoterNames) != 0 {
		t.Fatal("names survived reschedule")
	}
}
