package livecalls

import (
	"strings"
	"testing"
	"time"
)

func TestPrepareRequiresEvidenceAndShowsExactConsent(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	r := CallRequest{Business: "Арай", BusinessPhone: "+77001234567", Booking: Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия", Phone: "+77007654321", PhoneConsent: true}}
	e := NewEvidence()
	if _, _, err := Prepare(e, "alice", "Позвони", r, now); err == nil {
		t.Fatal("unverified business accepted")
	}
	raw, card, err := Prepare(e, "alice", "Ресторан Арай, +77001234567", r, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{r.Business, r.BusinessPhone, r.Booking.Date, r.Booking.Time, "4", r.Booking.Name, r.Booking.Phone, "разрешаю передать"} {
		if !strings.Contains(card, s) {
			t.Fatalf("missing %q in card %q", s, card)
		}
	}
	if len(raw) == 0 {
		t.Fatal("empty pending payload")
	}
	r.Booking.PhoneConsent = false
	raw, card, err = Prepare(e, "alice", "Ресторан Арай, +77001234567", r, now)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(card, r.Booking.Phone) || strings.Contains(string(raw), r.Booking.Phone) {
		t.Fatal("unapproved phone persisted")
	}
}
