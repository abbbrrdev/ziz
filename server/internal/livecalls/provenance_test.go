package livecalls

import (
	"github.com/rauan/ziz/internal/places"
	"testing"
	"time"
)

func TestEvidenceOwnedAndExpires(t *testing.T) {
	e := NewEvidence()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return now }
	p := places.Place{Name: "Кафе Арай", Kind: "кафе", Phones: []string{"+77001234567"}}
	e.RememberPlaces("alice", "2GIS", []places.Place{p})
	if !e.FromPlaces("alice", p.Name, p.Phones[0]) {
		t.Fatal("verified place missing")
	}
	if e.FromPlaces("bob", p.Name, p.Phones[0]) || e.FromPlaces("alice", "Другое", p.Phones[0]) || e.FromPlaces("alice", p.Name, "+77009999999") {
		t.Fatal("forged evidence accepted")
	}
	now = now.Add(evidenceTTL)
	if e.FromPlaces("alice", p.Name, p.Phones[0]) {
		t.Fatal("expired evidence accepted")
	}
}
func TestExplicitBusinessNumber(t *testing.T) {
	if !FromUser("Позвони в ресторан Арай, номер +7 700 123 45 67", "Арай", "+77001234567") {
		t.Fatal("explicit business rejected")
	}
	for _, text := range []string{"Позвони соседу Арай +77001234567", "Позвони другу Арай, он работает в ресторане, +77001234567", "Позвони в ресторан Арай", "Ресторан Арай: +77009999999", "Ресторан Арай: +770012345678"} {
		if FromUser(text, "Арай", "+77001234567") {
			t.Fatalf("invalid evidence %q", text)
		}
	}
}
