package pending

import "maps"

// ForgetMeetupGroup removes personal booking confirmations belonging to a
// deleted group and returns their card batches for removal.
func (s *Store) ForgetMeetupGroup(group string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := maps.Clone(s.disk.Actions)
	var batches []string
	changed := false
	for id, a := range s.disk.Actions {
		if group != "" && a.Kind == "meetup_booking" && a.TaskID == group {
			if a.BatchID != "" {
				batches = append(batches, a.BatchID)
			}
			delete(s.disk.Actions, id)
			changed = true
		}
	}
	if changed {
		if err := s.saveLocked(); err != nil {
			s.disk.Actions = before
			return nil, err
		}
		return batches, nil
	}
	return batches, nil
}
func (s *Store) ScrubMeetup(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.disk.Actions[id]
	if !ok || a.Kind != "meetup_booking" {
		return nil
	}
	a.Args = nil
	a.Summary = "meetup booking"
	s.disk.Actions[id] = a
	return s.saveLocked()
}

// MeetupGroupBatches lists cards before deleting records, so failed card
// deletion can be retried without losing their identifiers.
func (s *Store) MeetupGroupBatches(group string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var batches []string
	for _, a := range s.disk.Actions {
		if group != "" && a.Kind == "meetup_booking" && a.TaskID == group && a.BatchID != "" {
			batches = append(batches, a.BatchID)
		}
	}
	return batches
}
