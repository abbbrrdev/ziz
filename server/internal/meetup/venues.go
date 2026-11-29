package meetup

import (
	"errors"
	"strings"
)

// Venue is an immutable shortlist item from a trusted places provider.
type Venue struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Phone   string `json:"phone,omitempty"`
	URL     string `json:"url,omitempty"`
	Source  string `json:"source"`
}

func (s *Store) SetVenues(group, id, actor string, venues []Venue) error {
	if len(venues) < 1 || len(venues) > 3 {
		return errors.New("invalid venue count")
	}
	seen := map[string]bool{}
	for _, v := range venues {
		if strings.TrimSpace(v.ID) == "" || strings.TrimSpace(v.Name) == "" || seen[v.ID] || len(v.ID) > 200 || len(v.Name) > 200 || len(v.Address) > 400 {
			return errors.New("invalid venue")
		}
		seen[v.ID] = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if actor == "" || m.Organizer != actor {
		return ErrOrganizer
	}
	if !m.Closed || m.Cancelled || m.ChosenSlot == "" {
		return ErrClosed
	}
	if m.RSVPPollID != "" {
		return errors.New("attendance poll is already active")
	}
	m.Venues = append([]Venue(nil), venues...)
	m.SelectedVenue = ""
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}
func (s *Store) SelectVenue(group, id, actor, venueID string) (Venue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return Venue{}, err
	}
	if actor == "" || m.Organizer != actor {
		return Venue{}, ErrOrganizer
	}
	if !m.Closed || m.Cancelled {
		return Venue{}, ErrClosed
	}
	if m.RSVPPollID != "" {
		return Venue{}, errors.New("attendance poll is already active")
	}
	for _, v := range m.Venues {
		if v.ID == venueID {
			m.SelectedVenue = v.ID
			err = s.mutate(func() error { s.data.Meetings[id] = m; return nil })
			return v, err
		}
	}
	return Venue{}, errors.New("venue not in shortlist")
}
