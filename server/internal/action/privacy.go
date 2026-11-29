package action

import "maps"

// DeleteOwner erases pending option/confirmation payloads for an owner.
func (s *Store) DeleteOwner(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	beforeActions, beforeBatches := maps.Clone(s.disk.Actions), maps.Clone(s.disk.Batches)
	n := 0
	for id, a := range s.disk.Actions {
		if a.Owner == owner {
			delete(s.disk.Actions, id)
			n++
		}
	}
	for id, b := range s.disk.Batches {
		if b.Owner == owner {
			delete(s.disk.Batches, id)
			n++
		}
	}
	if n == 0 {
		return 0, nil
	}
	if err := s.saveLocked(); err != nil {
		s.disk.Actions, s.disk.Batches = beforeActions, beforeBatches
		return 0, err
	}
	return n, nil
}

// DeleteBatch removes a card and its choices without affecting other cards.
func (s *Store) DeleteBatch(batchID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	beforeActions, beforeBatches := maps.Clone(s.disk.Actions), maps.Clone(s.disk.Batches)
	delete(s.disk.Batches, batchID)
	for id, a := range s.disk.Actions {
		if a.BatchID == batchID {
			delete(s.disk.Actions, id)
		}
	}
	if err := s.saveLocked(); err != nil {
		s.disk.Actions, s.disk.Batches = beforeActions, beforeBatches
		return err
	}
	return nil
}
