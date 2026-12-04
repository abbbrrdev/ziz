package group

import (
	"errors"
	"strings"
)

// SetCollectionMembers adds only channel-identified participants. The creator
// explicitly selects this roster; absence of a roster means membership unknown.
func (s *Store) SetCollectionMembers(groupID, id, creator string, members []Author, complete bool) (Collection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed || c.CreatorID != creator {
			return Collection{}, errors.New("состав может задать только создатель открытого сбора")
		}
		old := cloneCollection(*c)
		if complete {
			current := make(map[string]bool, len(members))
			for _, member := range members {
				current[member.ID] = true
			}
			kept := c.Participants[:0]
			for _, participant := range c.Participants {
				if participant.AuthorID != "" && current[participant.AuthorID] {
					kept = append(kept, participant)
				}
			}
			c.Participants = kept
		}
		if len(members) > 100 {
			complete = false
		}
		c.MembersComplete = complete
		for _, member := range members {
			name := strings.TrimSpace(member.Name)
			if member.ID == "" || containsPaymentData(name) {
				continue
			}
			if name == "" {
				name = "участник"
			}
			found := -1
			for j, p := range c.Participants {
				if p.AuthorID == member.ID {
					found = j
					break
				}
			}
			if found < 0 {
				for j, p := range c.Participants {
					if p.AuthorID == "" && name != "участник" && strings.EqualFold(p.Name, name) {
						found = j
						break
					}
				}
			}
			if found >= 0 {
				c.Participants[found].AuthorID = member.ID
			} else if len(c.Participants) < 100 {
				c.Participants = append(c.Participants, CollectionParticipant{Name: name, AuthorID: member.ID})
			}
		}
		if err := s.saveLocked(); err != nil {
			*c = old
			return Collection{}, err
		}
		return cloneCollection(*c), nil
	}
	return Collection{}, errors.New("сбор не найден")
}

// BindCollectionRecipient requires the creator to explicitly identify an
// authenticated channel participant, not just a mutable display name.
func (s *Store) BindCollectionRecipient(groupID, id, creator string, recipient Author) (Collection, error) {
	if recipient.ID == "" {
		return Collection{}, errors.New("получатель не определён")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed || c.CreatorID != creator {
			return Collection{}, errors.New("получателя назначает создатель открытого сбора")
		}
		old := *c
		c.RecipientID = recipient.ID
		if name := strings.TrimSpace(recipient.Name); name != "" && !containsPaymentData(name) {
			c.RecipientName = name
		}
		if err := s.saveLocked(); err != nil {
			*c = old
			return Collection{}, err
		}
		return cloneCollection(*c), nil
	}
	return Collection{}, errors.New("сбор не найден")
}

// OpenCollections returns copies with member identities for scheduling.
func (s *Store) OpenCollections() []Collection {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Collection
	for _, c := range s.disk.Collections {
		if !c.Closed {
			out = append(out, cloneCollection(c))
		}
	}
	return out
}

// ObserveGroupMember retains channel-authenticated identities for an incomplete
// roster; it does not retain message text.
func (s *Store) ObserveGroupMember(groupID string, author Author) error {
	name := strings.TrimSpace(author.Name)
	if groupID == "" || author.ID == "" || name == "" || containsPaymentData(name) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.KnownMembers == nil {
		s.disk.KnownMembers = map[string]map[string]Author{}
	}
	if s.disk.KnownMembers[groupID] == nil {
		s.disk.KnownMembers[groupID] = map[string]Author{}
	}
	members := s.disk.KnownMembers[groupID]
	if previous, ok := members[author.ID]; ok && previous == author {
		return nil
	}
	old, existed := members[author.ID]
	members[author.ID] = author
	if err := s.saveLocked(); err != nil {
		if existed {
			members[author.ID] = old
		} else {
			delete(members, author.ID)
		}
		return err
	}
	return nil
}
func (s *Store) KnownGroupMembers(groupID string) []Author {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Author
	for _, a := range s.disk.KnownMembers[groupID] {
		out = append(out, a)
	}
	return out
}

// MarkCollectionMember records a recipient's declaration for a channel-proven ID.
func (s *Store) MarkCollectionMember(groupID, id, recipient string, member Author) (Collection, error) {
	if member.ID == "" {
		return Collection{}, errors.New("участник не определён")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Collections {
		c := &s.disk.Collections[i]
		if c.GroupID != groupID || c.ID != id {
			continue
		}
		if c.Closed || recipient == "" || recipient != c.RecipientID {
			return Collection{}, errors.New("отметить другого может только получатель")
		}
		old := cloneCollection(*c)
		for j := range c.Participants {
			if c.Participants[j].AuthorID == member.ID {
				c.Participants[j].Paid = true
				if err := s.saveLocked(); err != nil {
					*c = old
					return Collection{}, err
				}
				return cloneCollection(*c), nil
			}
		}
		name := strings.TrimSpace(member.Name)
		if name == "" || containsPaymentData(name) {
			name = "участник"
		}
		for j := range c.Participants {
			if name != "участник" && c.Participants[j].AuthorID == "" && strings.EqualFold(c.Participants[j].Name, name) {
				c.Participants[j].AuthorID = member.ID
				c.Participants[j].Paid = true
				if err := s.saveLocked(); err != nil {
					*c = old
					return Collection{}, err
				}
				return cloneCollection(*c), nil
			}
		}
		if len(c.Participants) >= 100 {
			return Collection{}, errors.New("слишком много участников")
		}
		c.Participants = append(c.Participants, CollectionParticipant{Name: name, AuthorID: member.ID, Paid: true})
		if err := s.saveLocked(); err != nil {
			*c = old
			return Collection{}, err
		}
		return cloneCollection(*c), nil
	}
	return Collection{}, errors.New("сбор не найден")
}
