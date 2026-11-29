package business

import (
	"errors"
	"slices"
)

// DeleteCompanyMessages removes this connection's messages and drafts while
// keeping the Telegram connection itself for a later company setup. Legacy
// exclusions are owner+chat scoped, so shared conversations are preserved.
func (s *Store) DeleteCompanyMessages(owner int64, connection string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.connectionLocked(connection)
	if !ok || owner == 0 || c.UserID != owner {
		return errors.New("business connection not found")
	}
	oldMessages, oldDrafts := s.disk.Messages, s.disk.Drafts
	oldExclusions, oldAway := s.disk.Exclusions, s.disk.Away
	chats, shared, draftIDs := map[int64]bool{}, map[int64]bool{}, map[string]bool{}
	for _, m := range oldMessages {
		if m.ConnectionID == connection {
			chats[m.ChatID] = true
		} else if c, ok := s.connectionLocked(m.ConnectionID); ok && c.UserID == owner {
			shared[m.ChatID] = true
		}
	}
	for _, d := range oldDrafts {
		if d.ConnectionID == connection && d.OwnerID == owner {
			chats[d.ChatID] = true
			draftIDs[d.ID] = true
		} else if d.OwnerID == owner {
			shared[d.ChatID] = true
		}
	}
	s.disk.Messages = slices.DeleteFunc(slices.Clone(oldMessages), func(m Message) bool { return m.ConnectionID == connection })
	s.disk.Drafts = slices.DeleteFunc(slices.Clone(oldDrafts), func(d Draft) bool { return d.ConnectionID == connection && d.OwnerID == owner })
	s.disk.Exclusions = slices.DeleteFunc(slices.Clone(oldExclusions), func(e exclusion) bool { return e.OwnerID == owner && chats[e.ChatID] && !shared[e.ChatID] })
	s.disk.Away = slices.DeleteFunc(slices.Clone(oldAway), func(a away) bool { return a.OwnerID == owner && a.DraftID != "" && draftIDs[a.DraftID] })
	if err := s.saveLocked(); err != nil {
		s.disk.Messages = oldMessages
		s.disk.Drafts = oldDrafts
		s.disk.Exclusions = oldExclusions
		s.disk.Away = oldAway
		return err
	}
	return nil
}
