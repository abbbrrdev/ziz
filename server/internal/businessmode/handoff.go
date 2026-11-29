package businessmode

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/rauan/ziz/internal/crypt"
)

var ErrHandedOff = errors.New("conversation is assigned to a human")

type HandoffState struct {
	OwnerID      int64 `json:"owner_id"`
	ChatID       int64 `json:"chat_id"`
	HandedOff    bool  `json:"handed_off"`
	Ununderstood int   `json:"ununderstood"`
}

type HandoffStore struct {
	mu       sync.Mutex
	path     string
	key      []byte
	profiles *Store
	states   map[string]map[int64]HandoffState
}

// OpenHandoffs keeps conversation state separate from personal conversations.
func OpenHandoffs(dir string, key []byte, profiles *Store) (*HandoffStore, error) {
	if profiles == nil {
		return nil, errors.New("company profile store is required")
	}
	if err := crypt.RequireKey(key, "business_handoffs.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &HandoffStore{path: filepath.Join(dir, "business_handoffs.json"), key: append([]byte(nil), key...), profiles: profiles, states: map[string]map[int64]HandoffState{}}
	if err := crypt.LoadJSON(s.path, s.key, "business-handoffs", &s.states); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.states == nil {
		s.states = map[string]map[int64]HandoffState{}
	}
	return s, nil
}

func (s *HandoffStore) authorized(owner int64, connection string, chat int64) bool {
	if owner == 0 || strings.TrimSpace(connection) == "" || chat == 0 {
		return false
	}
	_, ok := s.profiles.Get(owner, connection)
	return ok
}

func (s *HandoffStore) update(owner int64, connection string, chat int64, f func(*HandoffState)) (HandoffState, error) {
	if !s.authorized(owner, connection, chat) {
		return HandoffState{}, errors.New("company or conversation not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	states := s.states[connection]
	if states == nil {
		states = map[int64]HandoffState{}
		s.states[connection] = states
	}
	previous, existed := states[chat]
	state := previous
	state.OwnerID, state.ChatID = owner, chat
	f(&state)
	states[chat] = state
	if err := crypt.SaveJSON(s.path, s.key, "business-handoffs", s.states); err != nil {
		if existed {
			states[chat] = previous
		} else {
			delete(states, chat)
		}
		return HandoffState{}, err
	}
	return state, nil
}

// Ununderstood increments the consecutive count; two failures trigger handoff.
func (s *HandoffStore) Ununderstood(owner int64, connection string, chat int64) (HandoffState, error) {
	return s.update(owner, connection, chat, func(st *HandoffState) {
		st.Ununderstood++
		if st.Ununderstood >= 2 {
			st.HandedOff = true
		}
	})
}

func (s *HandoffStore) Understood(owner int64, connection string, chat int64) (HandoffState, error) {
	return s.update(owner, connection, chat, func(st *HandoffState) { st.Ununderstood = 0 })
}

func (s *HandoffStore) Handoff(owner int64, connection string, chat int64) (HandoffState, error) {
	return s.update(owner, connection, chat, func(st *HandoffState) { st.HandedOff = true })
}

// Resume requires the verified company owner's identity, not a client identity.
func (s *HandoffStore) Resume(owner int64, connection string, chat int64) (HandoffState, error) {
	return s.update(owner, connection, chat, func(st *HandoffState) { st.HandedOff = false; st.Ununderstood = 0 })
}

func (s *HandoffStore) State(owner int64, connection string, chat int64) (HandoffState, error) {
	if !s.authorized(owner, connection, chat) {
		return HandoffState{}, errors.New("company or conversation not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.states[connection][chat], nil
}

// WithActive serializes the complete send operation against a handoff. The
// callback must not call back into HandoffStore.
func (s *HandoffStore) WithActive(owner int64, connection string, chat int64, send func() error) error {
	if !s.authorized(owner, connection, chat) || send == nil {
		return errors.New("company or conversation not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.states[connection][chat].HandedOff {
		return ErrHandedOff
	}
	return send()
}

// DeleteCompany must be called before deleting the associated profile.
func (s *HandoffStore) DeleteCompany(owner int64, connection string) error {
	if !s.authorized(owner, connection, 1) {
		return errors.New("company not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.states[connection]
	if !ok {
		return nil
	}
	delete(s.states, connection)
	if err := crypt.SaveJSON(s.path, s.key, "business-handoffs", s.states); err != nil {
		s.states[connection] = old
		return err
	}
	return nil
}
