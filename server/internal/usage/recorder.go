package usage

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

type Options struct {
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
	return &Recorder{dir: dir, enabled: opts.Enabled, loc: loc, limit: opts.DailyLimitUSD,
		log: opts.Logger, now: opts.Now, warnedPrice: map[string]bool{}}, nil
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
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("usage: open event file: %w", err)
	}
	defer f.Close()
	if _, err = f.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("usage: append event: %w", err)
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("usage: sync event: %w", err)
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
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("usage: read events: %w", err)
	}
	defer f.Close()
	var out []Event
	s := bufio.NewScanner(f)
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
		file, err := os.Open(path)
		if err != nil {
			return removed, err
		}
		var kept []byte
		scan := bufio.NewScanner(file)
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
		closeErr := file.Close()
		if scanErr != nil {
			return removed, scanErr
		}
		if closeErr != nil {
			return removed, closeErr
		}
		if !changed {
			continue
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, kept, 0o600); err != nil {
			return removed, err
		}
		if err := os.Rename(tmp, path); err != nil {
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
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	s := bufio.NewScanner(f)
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
