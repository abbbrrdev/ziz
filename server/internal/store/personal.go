package store

import "slices"

// Personal returns a snapshot without creating a new user record. It is used
// by a person's data export, where observing an empty account must not leave
// a new record behind.
func (st *Store) Personal(handle string) (User, []Reminder, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	u, ok := st.s.Users[handle]
	if !ok {
		return User{}, nil, false
	}
	copyUser := *u
	copyUser.Facts, copyUser.History = slices.Clone(u.Facts), slices.Clone(u.History)
	var reminders []Reminder
	for _, r := range st.s.Reminders {
		if r.Handle == handle {
			reminders = append(reminders, r)
		}
	}
	return copyUser, reminders, true
}

// DeletePersonal removes every state.json row belonging to one person,
// including delivered reminders retained for the normal seven-day cleanup.
func (st *Store) DeletePersonal(handle string) (int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	removed := 0
	if _, ok := st.s.Users[handle]; ok {
		delete(st.s.Users, handle)
		removed++
	}
	before := len(st.s.Reminders)
	st.s.Reminders = slices.DeleteFunc(st.s.Reminders, func(r Reminder) bool { return r.Handle == handle })
	removed += before - len(st.s.Reminders)
	if removed == 0 {
		return 0, nil
	}
	return removed, st.saveLocked()
}

// ClearHistory erases handle's conversation history — the turns the agent
// builds its context from (see agent.historyMessages) — without touching
// facts, reminders or anything else about the user. Unlike ForgetPersonal,
// it leaves remembered facts alone: this is "start the conversation over",
// not "forget everything about me".
func (st *Store) ClearHistory(handle string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	u.History = nil
	return st.saveLocked()
}

// ForgetPersonal removes the old short chat history and legacy facts for one
// person. Long-term encrypted memory lives in internal/memory and is cleared
// by its own store before this method is called.
func (st *Store) ForgetPersonal(handle string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	u.History = nil
	u.Facts = nil
	return st.saveLocked()
}
