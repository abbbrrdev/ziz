package grouphistory

import "slices"

type AuthorEntries struct {
	GroupID string  `json:"group_id"`
	Entries []Entry `json:"entries"`
}

// EntriesForAuthor returns only this author's text. It deliberately never
// exposes a neighbor's messages from the same encrypted group file.
func (s *Store) EntriesForAuthor(authorID string) ([]AuthorEntries, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []AuthorEntries{}
	for groupID := range s.enabled {
		entries, err := s.entriesLocked(groupID)
		if err != nil {
			return nil, err
		}
		own := slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return e.AuthorID != authorID })
		if len(own) > 0 {
			out = append(out, AuthorEntries{GroupID: groupID, Entries: own})
		}
	}
	return out, nil
}

// RemoveAuthor rewrites affected group files while retaining each group's
// consent state and every other participant's short retention history.
func (s *Store) RemoveAuthor(authorID string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for groupID := range s.enabled {
		entries, err := s.entriesLocked(groupID)
		if err != nil {
			return n, err
		}
		before := len(entries)
		kept := slices.DeleteFunc(entries, func(e Entry) bool { return e.AuthorID == authorID })
		if len(kept) == before {
			continue
		}
		n += before - len(kept)
		s.loaded[groupID] = kept
		if err := s.saveEntriesLocked(groupID, kept); err != nil {
			return n, err
		}
	}
	return n, nil
}
