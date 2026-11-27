package usage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/rauan/ziz/internal/crypt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

type Options struct {
	SecretKey     []byte
	Enabled       bool
	Location      *time.Location
	DailyLimitUSD float64
	Logger        *slog.Logger
	Now           func() time.Time
}

type RecordResult struct {
	Event        Event
	LimitCrossed bool
	DailyCostUSD float64
}

type Recorder struct {
	key     []byte
	dataDir string
	dir     string
	enabled bool
	loc     *time.Location
	limit   float64
	log     *slog.Logger
	now     func() time.Time

	mu          sync.Mutex
	warnedPrice map[string]bool
	onLimit     func(Event, float64)
}

func Open(dataDir string, opts Options) (*Recorder, error) {
	if err := crypt.RequireKey(opts.SecretKey, "usage"); err != nil {
		return nil, err
	}
	if dataDir == "" {
		dataDir = "data"
	}
	dir := filepath.Join(dataDir, "usage")
	if opts.Enabled {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("usage: create dir: %w", err)
		}
	}
	loc := opts.Location
	if loc == nil {
		loc = time.Local
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	r := &Recorder{key: opts.SecretKey, dataDir: dataDir, dir: dir, enabled: opts.Enabled, loc: loc, limit: opts.DailyLimitUSD,
		log: opts.Logger, now: opts.Now, warnedPrice: map[string]bool{}}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		if _, err := r.readMonthBytes(filepath.Join(dir, entry.Name())); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Recorder) Enabled() bool { return r != nil && r.enabled }

func (r *Recorder) SetLimitAlert(fn func(Event, float64)) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.onLimit = fn
	r.mu.Unlock()
}

func (r *Recorder) RecordContext(ctx context.Context, event Event) (RecordResult, error) {
	c := FromContext(ctx)
	event.UserHash = HashUser(c.Owner)
	if event.Feature == "" {
		event.Feature = c.Feature
	}
	return r.Record(event)
}

func (r *Recorder) Record(event Event) (RecordResult, error) {
	if r == nil || !r.enabled {
		return RecordResult{Event: event}, nil
	}
	if event.At.IsZero() {
		event.At = r.now().UTC()
	} else {
		event.At = event.At.UTC()
	}
	if event.Feature == "" {
		event.Feature = "system"
	}
	if event.Provider == "" {
		event.Provider = "unknown"
	}
	cost, unknown := Estimate(event)
	event.CostUSD = cost

	r.mu.Lock()
	if unknown != "" && !r.warnedPrice[unknown] {
		r.warnedPrice[unknown] = true
		r.log.Warn("usage: unknown price; cost recorded as zero", "price", unknown)
	}
	if err := r.appendLocked(event); err != nil {
		r.mu.Unlock()
		return RecordResult{}, err
	}
	result := RecordResult{Event: event}
	if r.limit > 0 {
		cost, err := r.dailyCostLocked(event.At)
		if err != nil {
			r.mu.Unlock()
			return RecordResult{}, err
		}
		result.DailyCostUSD = cost
		// Because the append and scan hold one mutex, only the event that
		// crosses the threshold can trigger this process's notification.
		result.LimitCrossed = cost-event.CostUSD < r.limit && cost >= r.limit
	}
	alert := r.onLimit
	r.mu.Unlock()
	if result.LimitCrossed && alert != nil {
		alert(event, result.DailyCostUSD)
	}
	return result, nil
}

func (r *Recorder) appendLocked(event Event) error {
	b, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("usage: encode event: %w", err)
	}
	path := filepath.Join(r.dir, event.At.In(r.loc).Format("2006-01")+".jsonl")
	data, err := r.readMonthBytes(path)
	if err != nil {
		return err
	}
	data = append(data, b...)
	data = append(data, '\n')
	if err := crypt.SaveBytes(path, r.key, "usage/events", data); err != nil {
		return fmt.Errorf("usage: save events: %w", err)
	}
	return nil
}

func (r *Recorder) dailyCostLocked(at time.Time) (float64, error) {
	day := at.In(r.loc).Format(time.DateOnly)
	events, err := r.eventsInMonth(at.In(r.loc))
	if err != nil {
		return 0, err
	}
	var total float64
	for _, event := range events {
		if event.At.In(r.loc).Format(time.DateOnly) == day {
			total += event.CostUSD
		}
	}
	return total, nil
}

func (r *Recorder) eventsInMonth(at time.Time) ([]Event, error) {
	path := filepath.Join(r.dir, at.Format("2006-01")+".jsonl")
	data, err := r.readMonthBytes(path)
	if err != nil {
		return nil, err
	}
	var out []Event
	s := bufio.NewScanner(bytes.NewReader(data))
	s.Buffer(make([]byte, 4096), 4<<20)
	for s.Scan() {
		var event Event
		if err := json.Unmarshal(s.Bytes(), &event); err != nil {
			r.log.Warn("usage: ignore malformed JSONL line", "file", filepath.Base(path), "err", err)
			continue
		}
		out = append(out, event)
	}
	if err := s.Err(); err != nil {
		return nil, fmt.Errorf("usage: scan events: %w", err)
	}
	return out, nil
}

// DeleteUser rewrites usage JSONL files without one pseudonymous owner hash.
// It never needs the raw handle on disk and retains other people's events.
func (r *Recorder) DeleteUser(owner string) (int, error) {
	if r == nil || owner == "" {
		return 0, nil
	}
	hash := HashUser(owner)
	r.mu.Lock()
	defer r.mu.Unlock()
	entries, err := os.ReadDir(r.dir)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		path := filepath.Join(r.dir, entry.Name())
		data, err := r.readMonthBytes(path)
		if err != nil {
			return removed, err
		}
		var kept []byte
		scan := bufio.NewScanner(bytes.NewReader(data))
		scan.Buffer(make([]byte, 4096), 4<<20)
		changed := false
		for scan.Scan() {
			line := append([]byte(nil), scan.Bytes()...)
			var event Event
			if json.Unmarshal(line, &event) == nil && event.UserHash == hash {
				removed++
				changed = true
				continue
			}
			kept = append(kept, line...)
			kept = append(kept, '\n')
		}
		scanErr := scan.Err()
		if scanErr != nil {
			return removed, scanErr
		}
		if !changed {
			continue
		}
		if err := crypt.SaveBytes(path, r.key, "usage/events", kept); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// EventsForUser returns only records carrying this owner's hash. It is used
// for a personal export; the hash remains in the data so the archive mirrors
// what is actually retained without revealing any other person's events.
func (r *Recorder) EventsForUser(owner string) ([]Event, error) {
	if r == nil || owner == "" {
		return nil, nil
	}
	hash := HashUser(owner)
	r.mu.Lock()
	defer r.mu.Unlock()
	entries, err := os.ReadDir(r.dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".jsonl" {
			continue
		}
		events, err := r.readEvents(filepath.Join(r.dir, entry.Name()))
		if err != nil {
			return nil, err
		}
		for _, event := range events {
			if event.UserHash == hash {
				out = append(out, event)
			}
		}
	}
	return out, nil
}

func (r *Recorder) readEvents(path string) ([]Event, error) {
	data, err := r.readMonthBytes(path)
	if err != nil {
		return nil, err
	}
	var out []Event
	s := bufio.NewScanner(bytes.NewReader(data))
	s.Buffer(make([]byte, 4096), 4<<20)
	for s.Scan() {
		var event Event
		if json.Unmarshal(s.Bytes(), &event) == nil {
			out = append(out, event)
		}
	}
	return out, s.Err()
}

// Model is the small common interface used by OpenAI, Anthropic, local, and
// router clients. Wrapping concrete providers keeps their HTTP code unaware
// of personal attribution.
type Model interface {
	Create(context.Context, claude.Request) (*claude.Response, error)
}

type meteredModel struct {
	inner           Model
	recorder        *Recorder
	provider, model string
}

func WrapModel(inner Model, recorder *Recorder, provider, model string) Model {
	if inner == nil || recorder == nil || !recorder.Enabled() {
		return inner
	}
	return &meteredModel{inner: inner, recorder: recorder, provider: provider, model: model}
}

func (m *meteredModel) Create(ctx context.Context, request claude.Request) (*claude.Response, error) {
	resp, err := m.inner.Create(ctx, request)
	if err != nil || resp == nil {
		return resp, err
	}
	if _, recordErr := m.recorder.RecordContext(ctx, Event{Provider: m.provider, Model: m.model, Requests: 1,
		InputTokens: int64(resp.Usage.InputTokens), OutputTokens: int64(resp.Usage.OutputTokens), CachedInput: int64(resp.Usage.CacheRead)}); recordErr != nil {
		m.recorder.log.Warn("usage: record model", "provider", m.provider, "model", m.model, "err", recordErr)
	}
	return resp, nil
}

// readMonthBytes preserves even malformed legacy lines while encrypting them.
func (r *Recorder) readMonthBytes(path string) ([]byte, error) {
	data, _, err := crypt.LoadOrMigrateBytes(path, r.key, "usage/events", crypt.PreEncryptBackupDir(r.dataDir, time.Now()), func(b []byte) bool { return true })
	return data, err
}
