package business

import (
	"errors"
	"slices"
	"strings"
	"time"
)

func (s *Store) SaveDraft(d Draft) (Draft, error) {
	d.Text = strings.TrimSpace(d.Text)
	if d.OwnerID == 0 || d.ConnectionID == "" || d.ChatID == 0 || d.Text == "" {
		return Draft{}, errors.New("business draft is incomplete")
	}
	if d.ID == "" {
		d.ID = newID()
	}
	if d.Status == "" {
		d.Status = StatusPending
	}
	if d.CreatedAt.IsZero() {
		d.CreatedAt = s.now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Drafts = append(s.disk.Drafts, d)
	return d, s.saveLocked()
}

func (s *Store) Draft(id string) (Draft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.disk.Drafts {
		if d.ID == id {
			return d, true
		}
	}
	return Draft{}, false
}

// ClaimDraft makes a send idempotent while the network request is in flight.
func (s *Store) ClaimDraft(id string, ownerID int64) (Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Drafts {
		d := &s.disk.Drafts[i]
		if d.ID != id {
			continue
		}
		if d.OwnerID != ownerID {
			return Draft{}, errors.New("business draft belongs to another owner")
		}
		if d.Status != StatusPending {
			return Draft{}, errors.New("business draft is no longer pending")
		}
		d.Status = StatusSending
		if err := s.saveLocked(); err != nil {
			return Draft{}, err
		}
		return *d, nil
	}
	return Draft{}, errors.New("business draft not found")
}

func (s *Store) SetDraftStatus(id, status string) error {
	switch status {
	case StatusPending, StatusSent, StatusSkipped:
	default:
		return errors.New("invalid business draft status")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Drafts {
		if s.disk.Drafts[i].ID == id {
			s.disk.Drafts[i].Status = status
			return s.saveLocked()
		}
	}
	return errors.New("business draft not found")
}

func (s *Store) EditDraft(id string, ownerID int64, text string) (Draft, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return Draft{}, errors.New("empty business draft")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Drafts {
		d := &s.disk.Drafts[i]
		if d.ID != id {
			continue
		}
		if d.OwnerID != ownerID || d.Status != StatusPending {
			return Draft{}, errors.New("business draft cannot be edited")
		}
		d.Text = text
		return *d, s.saveLocked()
	}
	return Draft{}, errors.New("business draft not found")
}

func (s *Store) PendingDrafts(ownerID int64, onlyUnpresented bool) []Draft {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Draft
	for _, d := range s.disk.Drafts {
		if d.OwnerID == ownerID && d.Status == StatusPending && (!onlyUnpresented || !d.Presented) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b Draft) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out
}

func (s *Store) MarkPresented(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for i := range s.disk.Drafts {
		if slices.Contains(ids, s.disk.Drafts[i].ID) {
			s.disk.Drafts[i].Presented, changed = true, true
		}
	}
	if !changed {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) LatestPending(ownerID int64) (Draft, bool) {
	drafts := s.PendingDrafts(ownerID, false)
	if len(drafts) == 0 {
		return Draft{}, false
	}
	return drafts[len(drafts)-1], true
}

func (s *Store) SetEditing(ownerID int64, draftID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.disk.Drafts {
		if d.ID == draftID && d.OwnerID == ownerID && d.Status == StatusPending {
			return s.setAwayLocked(ownerID, time.Time{}, draftID)
		}
	}
	return errors.New("business draft cannot be edited")
}

func (s *Store) EditingDraft(ownerID int64) (Draft, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.disk.Away {
		if a.OwnerID != ownerID || !a.Until.IsZero() || a.DraftID == "" {
			continue
		}
		for _, d := range s.disk.Drafts {
			if d.ID == a.DraftID && d.Status == StatusPending {
				return d, true
			}
		}
	}
	return Draft{}, false
}

func (s *Store) ClearEditing(ownerID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.Away)
	s.disk.Away = slices.DeleteFunc(s.disk.Away, func(a away) bool { return a.OwnerID == ownerID && a.Until.IsZero() && a.DraftID != "" })
	if before == len(s.disk.Away) {
		return nil
	}
	return s.saveLocked()
}

func (s *Store) SetAway(ownerID int64, until time.Time) error {
	if ownerID == 0 || until.IsZero() {
		return errors.New("business away needs owner and deadline")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setAwayLocked(ownerID, until, "")
}

func (s *Store) setAwayLocked(ownerID int64, until time.Time, draftID string) error {
	for i := range s.disk.Away {
		current := &s.disk.Away[i]
		if current.OwnerID == ownerID && ((until.IsZero() && current.Until.IsZero()) || (!until.IsZero() && !current.Until.IsZero())) {
			current.Until, current.DraftID = until, draftID
			return s.saveLocked()
		}
	}
	s.disk.Away = append(s.disk.Away, away{OwnerID: ownerID, Until: until, DraftID: draftID})
	return s.saveLocked()
}

func (s *Store) AwayUntil(ownerID int64) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.disk.Away {
		if a.OwnerID == ownerID && !a.Until.IsZero() && a.Until.After(s.now()) {
			return a.Until, true
		}
	}
	return time.Time{}, false
}

func (s *Store) DueAway() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var out []int64
	for _, a := range s.disk.Away {
		if !a.Until.IsZero() && !a.Until.After(now) {
			out = append(out, a.OwnerID)
		}
	}
	if len(out) > 0 {
		s.disk.Away = slices.DeleteFunc(s.disk.Away, func(a away) bool { return !a.Until.IsZero() && !a.Until.After(now) })
		_ = s.saveLocked()
	}
	return out
}

// OwnerConnection returns the latest enabled connection for a verified owner.
func (s *Store) OwnerConnection(ownerID int64) (Connection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.disk.Connections) - 1; i >= 0; i-- {
		c := s.disk.Connections[i]
		if c.UserID == ownerID && c.Enabled {
			return c, true
		}
	}
	return Connection{}, false
}
