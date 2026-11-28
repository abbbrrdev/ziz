package pending

// ForgetOwner removes actions owned by a person, including photo actions they
// proposed in a group, and returns the corresponding card IDs for removal.
func (s *Store) ForgetOwner(owner string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var batches []string
	for id, a := range s.disk.Actions {
		if a.Owner == owner || (a.Kind == "photo_action" && a.TaskID == owner) {
			if a.BatchID != "" {
				batches = append(batches, a.BatchID)
			}
			delete(s.disk.Actions, id)
		}
	}
	if len(batches) == 0 {
		return batches, s.saveLocked()
	}
	return batches, s.saveLocked()
}

// ScrubPhoto removes extracted data as soon as a decision has been made;
// the decision remains to reject replays.
func (s *Store) ScrubPhoto(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.disk.Actions[id]
	if !ok || a.Kind != "photo_action" {
		return nil
	}
	a.Args = nil
	a.Summary = "photo action"
	s.disk.Actions[id] = a
	return s.saveLocked()
}
