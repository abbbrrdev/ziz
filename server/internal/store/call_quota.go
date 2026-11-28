package store

// ReserveCallToday atomically counts a call attempt against the user's quota
// for day (a local YYYY-MM-DD). It returns true only after the reservation is
// saved. An attempt remains counted even if starting the call later fails.
// A non-positive limit permits no calls.
func (st *Store) ReserveCallToday(handle, day string, limit int) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if limit <= 0 {
		return false, nil
	}
	u, existed := st.s.Users[handle]
	if !existed {
		u = st.userLocked(handle, 0)
	}
	count := u.CallsDaily[day]
	// Preserve counts written by older versions of the store.
	if u.CallsDate == day && u.CallsCount > count {
		count = u.CallsCount
	}
	if count >= limit {
		return false, nil
	}
	oldDate, oldCount, oldDaily := u.CallsDate, u.CallsCount, u.CallsDaily
	u.CallsDaily = make(map[string]int, len(oldDaily)+1)
	for date, n := range oldDaily {
		u.CallsDaily[date] = n
	}
	if oldDate != "" && oldCount > u.CallsDaily[oldDate] {
		u.CallsDaily[oldDate] = oldCount
	}
	u.CallsDaily[day] = count + 1
	u.CallsDate, u.CallsCount = day, count+1
	if err := st.saveLocked(); err != nil {
		if existed {
			u.CallsDate, u.CallsCount, u.CallsDaily = oldDate, oldCount, oldDaily
		} else {
			delete(st.s.Users, handle)
		}
		return false, err
	}
	return true, nil
}
