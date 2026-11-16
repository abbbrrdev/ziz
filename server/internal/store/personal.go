package store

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
