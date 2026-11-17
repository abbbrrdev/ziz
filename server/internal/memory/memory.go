// Package memory keeps Ziz's opt-in long-term personal conversation memory.
// Its complete on-disk state is AES-GCM encrypted; ordinary chat history in
// store remains unchanged and is deliberately not read here.
package memory

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxChunkRunes = 780

// Record is one side of a personal exchange to put into the long-term index.
type Record struct {
	Role string
	Text string
	At   time.Time
}

// Entry is one searchable, dated conversation chunk. Vector is never exposed
// to the model; it is only used for local brute-force cosine ranking.
type Entry struct {
	ID      string
	Text    string
	At      time.Time
	Channel string
	Vector  []float32

	legacyVector bool
}

// Fact is a durable person fact along with the conversation sentence from
// which it came. Source is kept encrypted with the rest of the memory.
type Fact struct {
	Text   string    `json:"text"`
	Source string    `json:"source"`
	At     time.Time `json:"at"`
}

// Export is the readable portion of one encrypted memory file. Embedding
// vectors are implementation detail, not personal content, so they are not
// included in a data-subject export.
type Export struct {
	Entries []Entry `json:"entries,omitempty"`
	Facts   []Fact  `json:"facts,omitempty"`
}

// Result is a safe model-facing search match. Its date is what the model can
// cite in a reply; the transport identifier is intentionally not included.
type Result struct {
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	Score   float64   `json:"-"`
}

// Embedder turns text into vectors. A failure never prevents keyword search
// or persistence: the caller still gets a durable chunk without a vector.
type Embedder interface {
	Embed(context.Context, []string) ([][]float32, error)
}

type userMemory struct {
	Version int     `json:"version"`
	Entries []Entry `json:"entries,omitempty"`
	Facts   []Fact  `json:"facts,omitempty"`
}

// Store is an encrypted, per-user index. Each user gets a separate opaque
// filename, so changing one person's memory never rewrites another's file.
type Store struct {
	mu         sync.Mutex
	dir        string
	legacyPath string
	key        []byte
	retention  time.Duration
	embedder   Embedder
	now        func() time.Time
	generation map[string]uint64
}

// Open creates or opens data/memory/. Memory refuses plaintext state: a
// server configured without ZIZ_SECRET_KEY must not start this feature. A
// legacy data/memory.json is migrated to individual user files on open.
func Open(dir string, key []byte, retentionDays int, embedder Embedder) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("memory needs ZIZ_SECRET_KEY")
	}
	if retentionDays < 1 {
		return nil, errors.New("memory retention must be at least one day")
	}
	s := &Store{
		dir:        memoryDir(dir),
		legacyPath: legacyMemoryPath(dir),
		key:        slices.Clone(key),
		retention:  time.Duration(retentionDays) * 24 * time.Hour,
		embedder:   embedder,
		now:        time.Now,
		generation: map[string]uint64{},
	}
	if err := s.open(); err != nil {
		return nil, err
	}
	return s, nil
}

// Index adds chunks first, then makes a best-effort embedding pass. Keeping
// these steps separate means an unavailable embedder cannot lose searchable
// keyword text; Backfill can embed those chunks later.
func (s *Store) Index(ctx context.Context, handle, channel string, records ...Record) error {
	return s.index(ctx, handle, channel, records, 0, false)
}

// BeginIndex obtains a generation that makes an asynchronous IndexIfCurrent
// harmless if the person asks to forget their memory before it starts writing.
func (s *Store) BeginIndex(handle string) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation[handle]
}

// IndexIfCurrent is Index for a background job. It drops work queued before a
// Forget call, preventing an old goroutine from restoring erased content.
func (s *Store) IndexIfCurrent(ctx context.Context, handle, channel string, generation uint64, records ...Record) error {
	return s.index(ctx, handle, channel, records, generation, true)
}

func (s *Store) index(ctx context.Context, handle, channel string, records []Record, generation uint64, guarded bool) error {
	if strings.TrimSpace(handle) == "" {
		return errors.New("memory handle is required")
	}
	chunks := makeChunks(records)
	if len(chunks) == 0 {
		return nil
	}
	s.mu.Lock()
	if guarded && s.generation[handle] != generation {
		s.mu.Unlock()
		return nil
	}
	u, found, dirty, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if !found {
		u.Version = memoryFileVersion
	}
	changed := s.pruneUser(&u, s.now()) || dirty
	for _, text := range chunks {
		at := records[0].At
		if at.IsZero() {
			at = s.now()
		}
		u.Entries = append(u.Entries, Entry{ID: newID(), Text: text, At: at.UTC(), Channel: channel})
		changed = true
	}
	if changed {
		err = s.saveUserLocked(s.pathFor(handle), u)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	// Embedding failures are deliberately silent: text is already stored and a
	// periodic Backfill will make a later attempt.
	_ = s.backfillPath(ctx, s.pathFor(handle))
	return nil
}

func (s *Store) embed(ctx context.Context, chunks []string) ([][]float32, error) {
	if s.embedder == nil {
		return nil, nil
	}
	return s.embedder.Embed(ctx, chunks)
}

// Backfill retries vector generation for entries written while the embedder
// was unavailable. It is safe to invoke periodically and never removes text.
func (s *Store) Backfill(ctx context.Context) error {
	s.mu.Lock()
	paths, err := s.userPathsLocked()
	s.mu.Unlock()
	if err != nil {
		return err
	}
	for _, path := range paths {
		if err := s.backfillPath(ctx, path); err != nil {
			return err
		}
	}
	return nil
}

// Remember stores a fact with source and date. The fact is separate from the
// old store.User.Facts so existing state needs no migration.
func (s *Store) Remember(handle, text, source string, at time.Time) error {
	text, source = strings.TrimSpace(text), strings.TrimSpace(source)
	if handle == "" || text == "" {
		return errors.New("memory fact and handle are required")
	}
	if at.IsZero() {
		at = s.now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, dirty, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil {
		return err
	}
	if !found {
		u.Version = memoryFileVersion
	}
	_ = s.pruneUser(&u, s.now()) || dirty
	if i := slices.IndexFunc(u.Facts, func(f Fact) bool { return strings.EqualFold(f.Text, text) }); i >= 0 {
		u.Facts[i] = Fact{Text: text, Source: source, At: at.UTC()}
	} else {
		u.Facts = append(u.Facts, Fact{Text: text, Source: source, At: at.UTC()})
	}
	return s.saveUserLocked(s.pathFor(handle), u)
}

// Facts returns a person's unexpired durable facts, including their source
// date, never any other user's facts.
func (s *Store) Facts(handle string) []Fact {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, dirty, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil || !found {
		return nil
	}
	if s.pruneUser(&u, s.now()) || dirty {
		_ = s.saveUserLocked(s.pathFor(handle), u)
	}
	return slices.Clone(u.Facts)
}

func (s *Store) Export(handle string) (Export, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, dirty, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil || !found {
		return Export{}, err
	}
	if s.pruneUser(&u, s.now()) || dirty {
		if err := s.saveUserLocked(s.pathFor(handle), u); err != nil {
			return Export{}, err
		}
	}
	entries := slices.Clone(u.Entries)
	for i := range entries {
		entries[i].Vector = nil
	}
	return Export{Entries: entries, Facts: slices.Clone(u.Facts)}, nil
}

// Forget removes an exact fact and the indexed conversation chunks containing
// its fact/source. It is intentionally scoped to one person.
func (s *Store) Forget(handle, text string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, _, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil || !found {
		return false, err
	}
	i := slices.IndexFunc(u.Facts, func(f Fact) bool { return strings.EqualFold(strings.TrimSpace(f.Text), strings.TrimSpace(text)) })
	if i < 0 {
		return false, nil
	}
	fact := u.Facts[i]
	u.Facts = slices.Delete(u.Facts, i, i+1)
	u.Entries = removeRelated(u.Entries, fact)
	s.generation[handle]++
	return true, s.saveUserLocked(s.pathFor(handle), u)
}

// ForgetLatest implements an unambiguous immediate «забудь это»: it removes
// the most recently recorded durable fact and its indexed source.
func (s *Store) ForgetLatest(handle string) (Fact, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, _, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil || !found || len(u.Facts) == 0 {
		return Fact{}, false, err
	}
	i, fact := len(u.Facts)-1, u.Facts[len(u.Facts)-1]
	for n := len(u.Facts) - 2; n >= 0; n-- {
		if u.Facts[n].At.After(fact.At) {
			i, fact = n, u.Facts[n]
		}
	}
	u.Facts = slices.Delete(u.Facts, i, i+1)
	u.Entries = removeRelated(u.Entries, fact)
	s.generation[handle]++
	return fact, true, s.saveUserLocked(s.pathFor(handle), u)
}

// ForgetAll immediately destroys every long-term fact and index entry for one
// person without touching anybody else's encrypted memory.
func (s *Store) ForgetAll(handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.generation[handle]++
	return s.removeUserLocked(s.pathFor(handle))
}

// Search combines cosine similarity with token overlap. It performs a linear
// scan by design: one person's history is small and there is no vector DB.
func (s *Store) Search(ctx context.Context, handle, query string, since time.Time, limit int) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("memory query is required")
	}
	if limit < 1 {
		limit = 5
	}
	if limit > 5 {
		limit = 5
	}
	queryVector, embedErr := s.embed(ctx, []string{query})
	s.mu.Lock()
	defer s.mu.Unlock()
	u, found, dirty, err := s.loadUserLocked(s.pathFor(handle))
	if err != nil || !found {
		return nil, err
	}
	if s.pruneUser(&u, s.now()) || dirty {
		if err := s.saveUserLocked(s.pathFor(handle), u); err != nil {
			return nil, err
		}
	}
	var out []Result
	for _, e := range u.Entries {
		if !since.IsZero() && e.At.Before(since) {
			continue
		}
		keyword := keywordScore(query, e.Text)
		vector := 0.0
		if embedErr == nil && len(queryVector) == 1 {
			vector = cosine(queryVector[0], e.Vector)
		}
		score := keyword
		if vector > 0 && keyword > 0 {
			score = 0.55*vector + 0.45*keyword
		} else if vector > 0 {
			score = vector
		}
		if score > 0 {
			out = append(out, Result{Text: e.Text, At: e.At, Channel: e.Channel, Score: score})
		}
	}
	slices.SortFunc(out, func(a, b Result) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return b.At.Compare(a.At)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// DiskBytes reports the combined encrypted index size, never its contents.
func (s *Store) DiskBytes() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	paths, err := s.userPathsLocked()
	if err != nil {
		return 0
	}
	var size int64
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil {
			size += info.Size()
		}
	}
	return size
}

func (s *Store) pruneUser(u *userMemory, now time.Time) bool {
	cutoff := now.Add(-s.retention)
	beforeEntries, beforeFacts := len(u.Entries), len(u.Facts)
	u.Entries = slices.DeleteFunc(u.Entries, func(e Entry) bool { return e.At.Before(cutoff) })
	u.Facts = slices.DeleteFunc(u.Facts, func(f Fact) bool { return f.At.Before(cutoff) })
	return beforeEntries != len(u.Entries) || beforeFacts != len(u.Facts)
}

func removeRelated(entries []Entry, fact Fact) []Entry {
	needles := []string{strings.ToLower(strings.TrimSpace(fact.Text)), strings.ToLower(strings.TrimSpace(fact.Source))}
	return slices.DeleteFunc(entries, func(e Entry) bool {
		text := strings.ToLower(e.Text)
		for _, needle := range needles {
			if needle != "" && strings.Contains(text, needle) {
				return true
			}
		}
		return false
	})
}
