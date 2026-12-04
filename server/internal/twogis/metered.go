package twogis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/places"
)

// DefaultMonthlyLimit is the request budget when ZIZ_2GIS_MONTHLY_LIMIT is
// not set — the free demo key is small, and Ziz has no money for more.
const DefaultMonthlyLimit = 1000

// CacheTTL is how long a 2GIS answer is reused.
const CacheTTL = 7 * 24 * time.Hour

const cacheContext = "twogis-cache"

// ErrLimit means this month's request budget is spent; callers go on
// without 2GIS.
var ErrLimit = errors.New("2GIS: месячный лимит запросов исчерпан")

// Metered is the only way Ziz talks to 2GIS: a last resort after the free
// sources. It caches answers for 7 days (encrypted on disk when a key is
// given), counts requests per calendar month and stops at Limit, warning
// in the log at 80%.
type Metered struct {
	Client *Client
	Path   string // cache file; "" = memory only
	Key    []byte // ZIZ_SECRET_KEY; without it the cache stays in memory
	Limit  int
	Now    func() time.Time
	Log    *slog.Logger

	mu     sync.Mutex
	loaded bool
	st     meteredState
}

type meteredState struct {
	Month    string                  `json:"month"` // "2026-12"
	Requests int                     `json:"requests"`
	Warned   bool                    `json:"warned,omitempty"`
	Cache    map[string]cachedAnswer `json:"cache,omitempty"`
}

type cachedAnswer struct {
	At     time.Time      `json:"at"`
	Places []places.Place `json:"places,omitempty"`
}

// NewMetered returns nil without a key: everything works without 2GIS.
func NewMetered(key, path string, secret []byte, limit int, log *slog.Logger) *Metered {
	if strings.TrimSpace(key) == "" {
		return nil
	}
	if limit <= 0 {
		limit = DefaultMonthlyLimit
	}
	if log == nil {
		log = slog.Default()
	}
	return &Metered{Client: New(key), Path: path, Key: secret, Limit: limit, Now: time.Now, Log: log}
}

func (m *Metered) Source() string { return "2GIS" }

// RequestsMonth is how many requests went to 2GIS this calendar month.
func (m *Metered) RequestsMonth() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.load()
	m.roll()
	return m.st.Requests
}

func (m *Metered) Search(ctx context.Context, query string, lat, lon float64, radius, limit int, now time.Time) ([]places.Place, error) {
	if m == nil || m.Client == nil || m.Client.Key == "" {
		return nil, ErrNoKey
	}
	key := fmt.Sprintf("%s|%.3f|%.3f|%d|%d", strings.ToLower(strings.TrimSpace(query)), lat, lon, radius, limit)
	m.mu.Lock()
	m.load()
	m.roll()
	if c, ok := m.st.Cache[key]; ok && m.Now().Sub(c.At) < CacheTTL {
		m.mu.Unlock()
		return staleHours(c, now), nil
	}
	if m.st.Requests >= m.Limit {
		m.mu.Unlock()
		return nil, ErrLimit
	}
	m.st.Requests++ // counted before the call: a failed request still spends the quota
	if !m.st.Warned && m.st.Requests*5 >= m.Limit*4 {
		m.st.Warned = true
		m.Log.Warn("2GIS: израсходовано 80% месячного лимита", "requests", m.st.Requests, "limit", m.Limit)
	}
	m.save()
	m.mu.Unlock()

	res, err := m.Client.Search(ctx, query, lat, lon, radius, limit, now)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.st.Cache[key] = cachedAnswer{At: m.Now(), Places: res}
	m.save()
	m.mu.Unlock()
	return res, nil
}

// staleHours drops "today's hours" cached on another day.
func staleHours(c cachedAnswer, now time.Time) []places.Place {
	out := append([]places.Place(nil), c.Places...)
	if c.At.Format("2006-01-02") != now.Format("2006-01-02") {
		for i := range out {
			out[i].Hours = ""
		}
	}
	return out
}

func (m *Metered) roll() {
	month := m.Now().Format("2006-01")
	if m.st.Month != month {
		m.st.Month, m.st.Requests, m.st.Warned = month, 0, false
	}
	for k, c := range m.st.Cache {
		if m.Now().Sub(c.At) >= CacheTTL {
			delete(m.st.Cache, k)
		}
	}
}

func (m *Metered) load() {
	if m.loaded {
		return
	}
	m.loaded = true
	if m.Path != "" && len(m.Key) > 0 {
		if err := crypt.LoadJSON(m.Path, m.Key, cacheContext, &m.st); err != nil && !errors.Is(err, os.ErrNotExist) {
			m.Log.Warn("2GIS cache unreadable, starting empty", "err", err)
			m.st = meteredState{}
		}
	}
	if m.st.Cache == nil {
		m.st.Cache = map[string]cachedAnswer{}
	}
}

func (m *Metered) save() {
	if m.Path == "" || len(m.Key) == 0 {
		return
	}
	if err := crypt.SaveJSON(m.Path, m.Key, cacheContext, m.st); err != nil {
		m.Log.Warn("2GIS cache save", "err", err)
	}
}
