package mobileapi

import "time"

const mobileVerifyRateLimit = 30

// AllowAuthAttempt applies limits before user lookup using hashed identifiers.
// It records all dimensions atomically, so a rejected request cannot consume another quota.
func (s *AuthStore) AllowAuthAttempt(kind, ip, normalized string) (bool, error) {
	max := RateLimitMax
	if kind == "verify" {
		max = mobileVerifyRateLimit
	}
	return s.allowAuthLimits([]string{"input:" + kind + ":" + hashString(normalized), "client:" + kind + ":" + hashString(ip), "global:" + kind}, []int{max, max, GlobalRateLimitMax})
}

func (s *AuthStore) AllowCanonicalAuth(kind, owner string) (bool, error) {
	max := RateLimitMax
	if kind == "verify" {
		max = mobileVerifyRateLimit
	}
	return s.allowAuthLimits([]string{"owner:" + kind + ":" + hashString(owner)}, []int{max})
}

func (s *AuthStore) UnknownAuthHandle(input string) string { return "unknown:" + hashString(input) }

func (s *AuthStore) allowAuthLimits(keys []string, max []int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cutoff := now.Add(-RateLimitWin)
	kept := make([][]time.Time, len(keys))
	for key, timestamps := range s.d.Limits {
		filtered := timestamps[:0]
		for _, at := range timestamps {
			if at.After(cutoff) {
				filtered = append(filtered, at)
			}
		}
		if len(filtered) == 0 {
			delete(s.d.Limits, key)
		} else {
			s.d.Limits[key] = filtered
		}
	}
	for i, key := range keys {
		for _, at := range s.d.Limits[key] {
			if at.After(cutoff) {
				kept[i] = append(kept[i], at)
			}
		}
		if len(kept[i]) >= max[i] {
			return false, nil
		}
	}
	for i, key := range keys {
		s.d.Limits[key] = append(kept[i], now)
	}
	return true, s.saveLocked()
}
