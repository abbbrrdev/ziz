package mobileapi

import "time"

const GlobalRateLimitMax = 1000

// AllowClientIP atomically applies per-client and total hourly limits. A
// rejected client does not consume the shared allowance.
func (s *AuthStore) AllowClientIP(ip string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-RateLimitWin)
	keys := []string{"ip:" + ip, "global:auth-start"}
	limits := []int{RateLimitMax, GlobalRateLimitMax}
	kept := make([][]time.Time, len(keys))
	for i, key := range keys {
		for _, at := range s.d.Limits[key] {
			if at.After(cutoff) {
				kept[i] = append(kept[i], at)
			}
		}
		if len(kept[i]) >= limits[i] {
			return false, nil
		}
	}
	for i, key := range keys {
		s.d.Limits[key] = append(kept[i], now)
	}
	return true, s.saveLocked()
}
