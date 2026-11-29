package meetup

import (
	"errors"
	"testing"
	"time"
)

func TestVenueSelectionIsScopedAndOrganizerOnly(t *testing.T) {
	s := newStore(t)
	var err error
	now := time.Now()
	m, err := s.Create(Input{GroupID: "g", Organizer: "owner", Activity: "football", District: "center", Slots: []Slot{{ID: "1", StartsAt: now.Add(72 * time.Hour)}, {ID: "2", StartsAt: now.Add(73 * time.Hour)}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Vote("g", m.ID, "voter", "1", now); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Close("g", m.ID, m.Deadline); err != nil {
		t.Fatal(err)
	}
	places := []Venue{{ID: "trusted", Name: "Площадка", Source: "2GIS"}}
	if err = s.SetVenues("g", m.ID, "other", places); !errors.Is(err, ErrOrganizer) {
		t.Fatalf("wrong author: %v", err)
	}
	if err = s.SetVenues("g", m.ID, "owner", places); err != nil {
		t.Fatal(err)
	}
	if _, err = s.SelectVenue("g", m.ID, "owner", "invented"); err == nil {
		t.Fatal("accepted invented venue")
	}
	if _, err = s.SelectVenue("g", m.ID, "other", "trusted"); !errors.Is(err, ErrOrganizer) {
		t.Fatalf("wrong author: %v", err)
	}
	if _, err = s.SelectVenue("g", m.ID, "owner", "trusted"); err != nil {
		t.Fatal(err)
	}
}
