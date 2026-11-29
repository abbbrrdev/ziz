package businessmode

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// Reports aggregates company activity into 21:00–21:00 Almaty periods.
// Counts and unanswered questions are encrypted at rest.
type Reports struct {
	mu       sync.Mutex
	path     string
	key      []byte
	profiles *Store
	location *time.Location
	data     reportDisk
}
type reportDisk struct {
	Periods map[string]map[string]reportPeriod `json:"periods"`
	Sent    map[string]string                  `json:"sent"`
}
type reportPeriod struct {
	Chats         map[int64]bool `json:"chats"`
	Bookings      int            `json:"bookings"`
	Reschedules   int            `json:"reschedules"`
	Cancellations int            `json:"cancellations"`
	Handoffs      int            `json:"handoffs"`
	Unanswered    map[string]int `json:"unanswered"`
}
type QuestionCount struct {
	Question string
	Count    int
}
type DailyReport struct {
	OwnerID                                                   int64
	ConnectionID                                              string
	Date                                                      string
	Dialogues, Bookings, Reschedules, Cancellations, Handoffs int
	Unanswered                                                []QuestionCount
}

func OpenReports(dir string, key []byte, profiles *Store) (*Reports, error) {
	if profiles == nil {
		return nil, errors.New("profiles required")
	}
	if err := crypt.RequireKey(key, "business_reports.json"); err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	r := &Reports{path: filepath.Join(dir, "business_reports.json"), key: append([]byte(nil), key...), profiles: profiles, location: loc, data: reportDisk{Periods: map[string]map[string]reportPeriod{}, Sent: map[string]string{}}}
	if err = crypt.LoadJSON(r.path, r.key, "business-reports", &r.data); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if r.data.Periods == nil {
		r.data.Periods = map[string]map[string]reportPeriod{}
	}
	if r.data.Sent == nil {
		r.data.Sent = map[string]string{}
	}
	return r, nil
}
func (r *Reports) save() error { return crypt.SaveJSON(r.path, r.key, "business-reports", r.data) }
func (r *Reports) period(now time.Time) string {
	local := now.In(r.location)
	if local.Hour() >= 21 {
		local = local.AddDate(0, 0, 1)
	}
	return local.Format("2006-01-02")
}

// Record receives only authenticated owner/connection pairs and server-observed events.
// Kinds: dialogue, book, reschedule, cancel, handoff, unanswered.
func (r *Reports) Record(owner int64, connection string, chat int64, kind, question string, now time.Time) error {
	if _, ok := r.profiles.Get(owner, connection); !ok || chat == 0 {
		return errors.New("company or chat not found")
	}
	switch kind {
	case "dialogue", "book", "reschedule", "cancel", "handoff", "unanswered":
	default:
		return errors.New("invalid report event")
	}
	question = strings.TrimSpace(question)
	if kind == "unanswered" && (question == "" || len([]rune(question)) > 300) {
		return errors.New("invalid unanswered question")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	day := r.period(now)
	if r.data.Periods[connection] == nil {
		r.data.Periods[connection] = map[string]reportPeriod{}
	}
	p, existed := r.data.Periods[connection][day]
	old := p
	p.Chats = maps.Clone(p.Chats)
	p.Unanswered = maps.Clone(p.Unanswered)
	if p.Chats == nil {
		p.Chats = map[int64]bool{}
	}
	if p.Unanswered == nil {
		p.Unanswered = map[string]int{}
	}
	p.Chats[chat] = true
	switch kind {
	case "book":
		p.Bookings++
	case "reschedule":
		p.Reschedules++
	case "cancel":
		p.Cancellations++
	case "handoff":
		p.Handoffs++
	case "unanswered":
		p.Unanswered[question]++
	}
	r.data.Periods[connection][day] = p
	// On I/O failure do not allow a later claim to silently report uncommitted data.
	if err := r.save(); err != nil {
		if existed {
			r.data.Periods[connection][day] = old
		} else {
			delete(r.data.Periods[connection], day)
		}
		return err
	}
	return nil
}

// Claim commits before delivery, so a crash cannot send the same daily report twice.
// A failed delivery is not retried automatically because Telegram may have accepted it.
func (r *Reports) Claim(owner int64, connection string, now time.Time) (DailyReport, bool, error) {
	if _, ok := r.profiles.Get(owner, connection); !ok {
		return DailyReport{}, false, errors.New("company not found")
	}
	local := now.In(r.location)
	if local.Hour() < 21 {
		return DailyReport{}, false, nil
	}
	day := local.Format("2006-01-02")
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.data.Sent[connection] >= day {
		return DailyReport{}, false, nil
	}
	p := r.data.Periods[connection][day]
	out := DailyReport{OwnerID: owner, ConnectionID: connection, Date: day, Dialogues: len(p.Chats), Bookings: p.Bookings, Reschedules: p.Reschedules, Cancellations: p.Cancellations, Handoffs: p.Handoffs}
	for q, n := range p.Unanswered {
		out.Unanswered = append(out.Unanswered, QuestionCount{q, n})
	}
	sort.Slice(out.Unanswered, func(i, j int) bool {
		if out.Unanswered[i].Count == out.Unanswered[j].Count {
			return out.Unanswered[i].Question < out.Unanswered[j].Question
		}
		return out.Unanswered[i].Count > out.Unanswered[j].Count
	})
	if len(out.Unanswered) > 5 {
		out.Unanswered = out.Unanswered[:5]
	}
	old, existed := r.data.Sent[connection]
	r.data.Sent[connection] = day
	if err := r.save(); err != nil {
		if existed {
			r.data.Sent[connection] = old
		} else {
			delete(r.data.Sent, connection)
		}
		return DailyReport{}, false, err
	}
	return out, true, nil
}
func (r *Reports) DeleteCompany(owner int64, connection string) error {
	if _, ok := r.profiles.Get(owner, connection); !ok {
		return errors.New("company not found")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	periods, had := r.data.Periods[connection]
	sent, hadSent := r.data.Sent[connection]
	delete(r.data.Periods, connection)
	delete(r.data.Sent, connection)
	if err := r.save(); err != nil {
		if had {
			r.data.Periods[connection] = periods
		}
		if hadSent {
			r.data.Sent[connection] = sent
		}
		return err
	}
	return nil
}

// Profiles returns detached profiles for scheduler enumeration.
func (s *Store) Profiles() []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Profile, 0, len(s.profiles))
	for _, p := range s.profiles {
		out = append(out, clone(p))
	}
	return out
}
