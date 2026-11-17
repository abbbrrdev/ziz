package browserbase

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/usage"
)

// dailyLimits persists only SHA-256 owner hashes and counts. It deliberately
// never retains browser prompts, URLs, form values, or handles.
type dailyLimits struct {
	mu   sync.Mutex
	path string
	now  func() time.Time
	days map[string]map[string]int
}

func openDailyLimits(dir string, now func() time.Time) (*dailyLimits, error) {
	if now == nil {
		now = time.Now
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &dailyLimits{path: filepath.Join(dir, "browserbase-limits.json"), now: now, days: map[string]map[string]int{}}
	b, err := os.ReadFile(l.path)
	if errors.Is(err, os.ErrNotExist) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &l.days); err != nil {
		return nil, err
	}
	if l.days == nil {
		l.days = map[string]map[string]int{}
	}
	return l, nil
}

func (l *dailyLimits) acquire(owner string, maximum int) (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	day := l.now().Format(time.DateOnly)
	hash := usage.HashUser(owner)
	if l.days[day] == nil {
		l.days[day] = map[string]int{}
	}
	if l.days[day][hash] >= maximum {
		return nil, errors.New("дневной лимит облачного браузера исчерпан; попробуй завтра")
	}
	l.days[day][hash]++
	l.pruneLocked(day)
	if err := l.saveLocked(); err != nil {
		l.days[day][hash]--
		return nil, err
	}
	return func() { l.release(day, hash) }, nil
}

func (l *dailyLimits) release(day, hash string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if counts := l.days[day]; counts != nil && counts[hash] > 0 {
		counts[hash]--
		if counts[hash] == 0 {
			delete(counts, hash)
		}
		if len(counts) == 0 {
			delete(l.days, day)
		}
		_ = l.saveLocked()
	}
}

func (l *dailyLimits) forget(owner string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	hash := usage.HashUser(owner)
	changed := false
	for day, counts := range l.days {
		if _, ok := counts[hash]; ok {
			delete(counts, hash)
			changed = true
		}
		if len(counts) == 0 {
			delete(l.days, day)
		}
	}
	if !changed {
		return nil
	}
	return l.saveLocked()
}

// ForgetOwner removes an owner's pseudonymous session counters even when the
// Browserbase feature is currently disabled. This prevents an old limit file
// from becoming residual personal data after a full erasure.
func ForgetOwner(dataDir, owner string) error {
	if owner == "" {
		return nil
	}
	limits, err := openDailyLimits(dataDir, time.Now)
	if err != nil {
		return err
	}
	return limits.forget(owner)
}

func (l *dailyLimits) pruneLocked(today string) {
	cutoff := l.now().AddDate(0, 0, -2).Format(time.DateOnly)
	for day := range l.days {
		if day < cutoff && day != today {
			delete(l.days, day)
		}
	}
}

func (l *dailyLimits) saveLocked() error {
	b, err := json.Marshal(l.days)
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}
