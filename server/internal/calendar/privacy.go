package calendar

import "slices"

// Export returns local calendar events but never its bearer ICS token.
func (st *Store) Export(handle string) []Event {
	st.mu.Lock()
	defer st.mu.Unlock()
	h, ok := st.s[handle]
	if !ok {
		return nil
	}
	return slices.Clone(h.Events)
}

// DeleteAll invalidates the ICS token and removes every local event.
func (st *Store) DeleteAll(handle string) (int, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	h, ok := st.s[handle]
	if !ok {
		return 0, nil
	}
	n := len(h.Events) + 1
	delete(st.s, handle)
	return n, st.save()
}
