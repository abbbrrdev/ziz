package meetup

import (
	"errors"
	"strings"
	"unicode"
)

// SetVoterName records the platform-supplied display name only after that
// identity has voted in this meeting. It must not receive a model-supplied name.
// Names live inside the same encrypted store as votes and are copied on read.
func (s *Store) SetVoterName(group, id, person, name string) error {
	name = strings.Join(strings.Fields(name), " ")
	if person == "" || name == "" || len([]rune(name)) > 40 {
		return errors.New("invalid voter name")
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && r != ' ' && r != '-' && r != '\'' && r != '’' {
			return errors.New("invalid voter name")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.get(group, id)
	if err != nil {
		return err
	}
	if m.Closed || m.Cancelled {
		return ErrClosed
	}
	if _, ok := m.Votes[person]; !ok {
		return errors.New("person has not voted")
	}
	if m.VoterNames == nil {
		m.VoterNames = make(map[string]string)
	}
	m.VoterNames[person] = name
	return s.mutate(func() error { s.data.Meetings[id] = m; return nil })
}
