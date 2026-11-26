package agent

import (
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/ticketon"
)

type ticketonCachedSessions struct {
	mu     sync.Mutex
	owners map[string]ticketonOwnerSessions
}
type ticketonOwnerSessions struct {
	updated  time.Time
	names    map[int]string
	sessions map[int][]ticketon.Session
}

func (c *ticketonCachedSessions) update(owner string, movies []ticketon.Movie, eventID int, sessions []ticketon.Session) {
	if owner == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.owners == nil {
		c.owners = make(map[string]ticketonOwnerSessions)
	}
	now := time.Now()
	for key, v := range c.owners {
		if now.Sub(v.updated) > 30*time.Minute {
			delete(c.owners, key)
		}
	}
	v := c.owners[owner]
	if v.names == nil {
		v.names = make(map[int]string)
		v.sessions = make(map[int][]ticketon.Session)
	}
	for _, m := range movies {
		v.names[m.EventID] = m.Name
	}
	if eventID > 0 {
		v.sessions[eventID] = append([]ticketon.Session(nil), sessions...)
	}
	v.updated = now
	c.owners[owner] = v
}
func (c *ticketonCachedSessions) validate(owner, name string, eventID, sessionID, hallID, venueID int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.owners[owner]
	if !ok || time.Since(v.updated) > 30*time.Minute {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] session data expired: call ticketon_movies and ticketon_sessions again for the chosen film and date, then use the returned IDs")
	}
	for _, s := range v.sessions[eventID] {
		if s.ID == sessionID && s.HallID == hallID && s.VenueID == venueID && (name == "" || normalizeTitle(v.names[eventID]) == normalizeTitle(name)) {
			return nil
		}
	}
	type candidate struct {
		EventID int              `json:"event_id"`
		Session ticketon.Session `json:"session"`
	}
	var matches []candidate
	for id, sessions := range v.sessions {
		if name != "" && normalizeTitle(v.names[id]) == normalizeTitle(name) {
			for _, s := range sessions {
				matches = append(matches, candidate{id, s})
			}
		}
	}
	data, _ := json.Marshal(matches)
	return fmt.Errorf("[internal note — do not quote, reply in the user's language] these IDs do not match Ticketon's returned sessions; use the chosen time and cinema to select the exact IDs from these verified sessions: %s. If absent, call ticketon_movies and ticketon_sessions again; never guess IDs", data)
}
