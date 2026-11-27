package heroes

import "time"

// AppendMessage adds a message to the viewer's private conversation.
func (s *Store) AppendMessage(viewer, id string, m Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return ErrNotFound
	}
	if m.Role != "user" && m.Role != "assistant" {
		return ErrInvalid
	}
	if m.Text == "" || len(m.Text) > 100000 {
		return ErrInvalid
	}
	m.CreatedAt = s.now()
	d := s.clone()
	if d.Conversations[viewer] == nil {
		d.Conversations[viewer] = map[string]conversation{}
	}
	c := d.Conversations[viewer][id]
	if m.Role == "user" && declaresMinor(m.Text) {
		c.Minor = true
	}
	c.Messages = append(c.Messages, m)
	d.Conversations[viewer][id] = c
	return s.commit(d)
}
func (s *Store) History(viewer, id string) ([]Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return nil, ErrNotFound
	}
	return append([]Message{}, s.d.Conversations[viewer][id].Messages...), nil
}
func (s *Store) SetInitiative(viewer, id string, enabled bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return ErrNotFound
	}
	d := s.clone()
	if d.Conversations[viewer] == nil {
		d.Conversations[viewer] = map[string]conversation{}
	}
	c := d.Conversations[viewer][id]
	c.Disabled = !enabled
	d.Conversations[viewer][id] = c
	return s.commit(d)
}

// AllowInitiative reserves the next initiative atomically, before a caller sends.
// lastUserAt must come from trusted activity data, never from a client.
func (s *Store) AllowInitiative(viewer, id string, lastUserAt time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return false, ErrNotFound
	}
	now := s.now()
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return false, err
	}
	hour := now.In(loc).Hour()
	c := s.d.Conversations[viewer][id]
	if !h.Hero.WritesFirst || c.Disabled || hour < 10 || hour >= 21 || lastUserAt.IsZero() || lastUserAt.After(now) || now.Sub(lastUserAt) > 7*24*time.Hour || (!c.LastInitiative.IsZero() && now.Sub(c.LastInitiative) < 24*time.Hour) || (!h.LastInitiative.IsZero() && now.Sub(h.LastInitiative) < 24*time.Hour) {
		return false, nil
	}
	d := s.clone()
	if d.Conversations[viewer] == nil {
		d.Conversations[viewer] = map[string]conversation{}
	}
	c.LastInitiative = now
	d.Conversations[viewer][id] = c
	h.LastInitiative = now
	d.Heroes[id] = h
	if err := s.commit(d); err != nil {
		return false, err
	}
	return true, nil
}

// CommitInitiative atomically rechecks access, opt-out and the last user
// activity before recording a generated reply. Each reservation commits once.
func (s *Store) CommitInitiative(viewer, id string, lastUserAt time.Time, reply string) (bool, error) {
	if reply == "" || len(reply) > 100000 {
		return false, ErrInvalid
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.d.Heroes[id]
	if !ok || !visible(h, viewer) {
		return false, nil
	}
	c, ok := s.d.Conversations[viewer][id]
	if !ok || c.Disabled || !h.Hero.WritesFirst || c.LastInitiative.IsZero() || c.CommittedInitiative.Equal(c.LastInitiative) {
		return false, nil
	}
	now := s.now()
	if lastUserAt.IsZero() || lastUserAt.After(now) || now.Sub(lastUserAt) > 7*24*time.Hour {
		return false, nil
	}
	var last time.Time
	for _, m := range c.Messages {
		if m.Role == "user" && m.CreatedAt.After(last) {
			last = m.CreatedAt
		}
	}
	if !last.Equal(lastUserAt) {
		return false, nil
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return false, err
	}
	if hour := now.In(loc).Hour(); hour < 10 || hour >= 21 {
		return false, nil
	}
	d := s.clone()
	c = d.Conversations[viewer][id]
	c.Messages = append(c.Messages, Message{Role: "assistant", Text: reply, CreatedAt: now})
	c.CommittedInitiative = c.LastInitiative
	d.Conversations[viewer][id] = c
	if err := s.commit(d); err != nil {
		return false, err
	}
	return true, nil
}
