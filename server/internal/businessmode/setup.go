package businessmode

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/i18n"
)

// Setup holds encrypted, owner-scoped profile drafts awaiting an explicit tap.
type Setup struct {
	mu       sync.Mutex
	path     string
	key      []byte
	profiles *Store
	drafts   map[string]setupDraft
}
type setupDraft struct {
	Profile Profile `json:"profile"`
	Step    int     `json:"step"`
	Token   string  `json:"token"`
}

var startCompany = regexp.MustCompile(`(?i)^\s*(?:я\s+(?:барбершоп|салон|парикмахерская)|менің\s+(?:барбершопым|салоным)|(?:i am|i run)\s+(?:a\s+)?(?:barbershop|salon))\s+(.+?)\s*[.!]?\s*$`)
var priceLine = regexp.MustCompile(`^\s*(.+?)\s*[-—,:;]\s*(\d+)\s*(?:₸|тг|тенге)?\s*[-—,:;]\s*(\d+)\s*(?:мин(?:ут(?:ы)?)?|min(?:utes?)?)?\s*$`)

// CompanyName recognizes an owner explicitly starting the setup flow.
func CompanyName(text string) (string, bool) {
	m := startCompany.FindStringSubmatch(text)
	if len(m) != 2 {
		return "", false
	}
	name := strings.TrimSpace(m[1])
	return name, name != "" && len([]rune(name)) <= 100
}
func OpenSetup(dir string, key []byte, profiles *Store) (*Setup, error) {
	if profiles == nil {
		return nil, errors.New("company profiles required")
	}
	if err := crypt.RequireKey(key, "business_setup.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s := &Setup{path: filepath.Join(dir, "business_setup.json"), key: append([]byte(nil), key...), profiles: profiles, drafts: map[string]setupDraft{}}
	if err := crypt.LoadJSON(s.path, s.key, "business-setup", &s.drafts); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.drafts == nil {
		s.drafts = map[string]setupDraft{}
	}
	return s, nil
}
func (s *Setup) save() error { return crypt.SaveJSON(s.path, s.key, "business-setup", s.drafts) }

// Begin must receive a connection established by Telegram for owner, never a model-provided ID.
func (s *Setup) Begin(owner int64, connection, name string, langs ...string) (string, error) {
	name = strings.TrimSpace(name)
	if owner == 0 || connection == "" || name == "" || strings.HasSuffix(name, "—") || strings.HasSuffix(name, "-") || len([]rune(name)) > 100 {
		return "", errors.New("invalid setup")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old, exists := s.drafts[connection]
	if exists && old.Profile.OwnerID != owner {
		return "", errors.New("connection belongs to another owner")
	}
	if p, ok := s.profiles.Get(owner, connection); ok && p.Name != "" {
		return "", errors.New("profile already exists")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", err
	}
	s.drafts[connection] = setupDraft{Profile: Profile{OwnerID: owner, ConnectionID: connection, Name: name, Permission: None, Provider: "mock"}, Token: hex.EncodeToString(random[:])}
	if err := s.save(); err != nil {
		if exists {
			s.drafts[connection] = old
		} else {
			delete(s.drafts, connection)
		}
		return "", err
	}
	return question(0, flowLang(langs)), nil
}
func flowLang(langs []string) string {
	if len(langs) > 0 {
		return langs[0]
	}
	return "ru"
}
func question(step int, lang string) string {
	keys := []string{"setup_address", "setup_hours", "setup_services", "setup_staff", "setup_tone", "setup_admin", "setup_rights"}
	if step < 0 || step >= len(keys) {
		return ""
	}
	return i18n.T(lang, "business_flow."+keys[step])
}

// Input advances one question, retaining a reviewable draft until Confirm.
func (s *Setup) Input(owner int64, connection, text string, langs ...string) (reply string, ready, handled bool, err error) {
	lang := flowLang(langs)
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	if !ok || d.Profile.OwnerID != owner {
		return "", false, false, nil
	}
	handled = true
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 4000 {
		return i18n.T(lang, "business_flow.setup_short"), false, true, nil
	}
	if d.Step >= 7 {
		return RenderProfile(d.Profile, lang), true, true, nil
	}
	before := d
	switch d.Step {
	case 0:
		d.Profile.Address = text
	case 1:
		d.Profile.Schedule = text
	case 2:
		list, e := ParseServices(text)
		if e != nil {
			return i18n.T(lang, "business_flow.setup_invalid_prices"), false, true, nil
		}
		d.Profile.Services = list
	case 3:
		for i, n := range strings.Split(text, ",") {
			n = strings.TrimSpace(n)
			if n == "" || len([]rune(n)) > 100 || i >= 50 {
				return i18n.T(lang, "business_flow.setup_invalid_staff"), false, true, nil
			}
			d.Profile.Staff = append(d.Profile.Staff, Staff{ID: fmt.Sprintf("staff-%d", i+1), Name: n})
		}
	case 4:
		d.Profile.Tone = text
	case 5:
		d.Profile.AdminContact = text
	case 6:
		p, ok := parsePermission(text)
		if !ok {
			return question(6, lang), false, true, nil
		}
		d.Profile.Permission = p
	}
	d.Step++
	s.drafts[connection] = d
	if err = s.save(); err != nil {
		s.drafts[connection] = before
		return "", false, true, err
	}
	if d.Step == 7 {
		return RenderProfile(d.Profile, lang), true, true, nil
	}
	return question(d.Step, lang), false, true, nil
}
func parsePermission(text string) (Permission, bool) {
	t := strings.ToLower(strings.TrimSpace(text))
	switch t {
	case "none", "ничего", "нет", "ештеңе", "nothing":
		return None, true
	case "book", "запись", "только запись", "жазылу", "booking":
		return Book, true
	case "book+reschedule", "запись и перенос", "запись, перенос", "жазылу және ауыстыру", "book and reschedule":
		return Reschedule, true
	case "book+reschedule+cancel", "запись, перенос и отмена", "запись перенос отмена", "всё", "все", "барлығы", "all":
		return Cancel, true
	}
	return "", false
}
func ParseServices(text string) ([]Service, error) {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || len(lines) > 50 {
		return nil, errors.New("invalid services")
	}
	out := make([]Service, 0, len(lines))
	for i, line := range lines {
		m := priceLine.FindStringSubmatch(line)
		if len(m) != 4 {
			return nil, errors.New("invalid price line")
		}
		price, e1 := strconv.Atoi(m[2])
		duration, e2 := strconv.Atoi(m[3])
		name := strings.TrimSpace(m[1])
		if e1 != nil || e2 != nil || price < 0 || price > 100000000 || duration < 1 || duration > 1440 || name == "" || strings.HasSuffix(name, "—") || strings.HasSuffix(name, "-") || len([]rune(name)) > 100 {
			return nil, errors.New("invalid service")
		}
		out = append(out, Service{ID: fmt.Sprintf("service-%d", i+1), Name: name, Price: m[2] + " ₸", DurationMinutes: duration})
	}
	return out, nil
}
func RenderProfile(p Profile, langs ...string) string {
	lang := flowLang(langs)
	var b strings.Builder
	b.WriteString(i18n.T(lang, "business_flow.profile_head", p.Name, p.Address, p.Schedule))
	for _, v := range p.Services {
		b.WriteString(i18n.T(lang, "business_flow.profile_service", v.Name, v.Price, v.DurationMinutes))
	}
	names := make([]string, 0, len(p.Staff))
	for _, v := range p.Staff {
		names = append(names, v.Name)
	}
	b.WriteString(i18n.T(lang, "business_flow.profile_tail", strings.Join(names, ", "), p.Tone, p.AdminContact, p.Permission))
	return b.String()
}

// Confirm is exclusively for an authenticated owner button tap, not model text.
func (s *Setup) Confirm(owner int64, connection, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	if !ok || owner == 0 || d.Profile.OwnerID != owner || d.Step != 7 || token == "" || d.Token != token {
		return errors.New("setup not ready")
	}
	if err := s.profiles.Put(owner, d.Profile); err != nil {
		return err
	}
	delete(s.drafts, connection)
	if err := s.save(); err != nil {
		s.drafts[connection] = d
		return err
	}
	return nil
}
func (s *Setup) Active(owner int64, connection string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	return ok && owner != 0 && d.Profile.OwnerID == owner
}

// Token returns the opaque confirmation ID for a complete draft.
func (s *Setup) Token(owner int64, connection string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	return d.Token, ok && owner != 0 && d.Profile.OwnerID == owner && d.Step == 7 && d.Token != ""
}

// WaitingPrice restricts photo import to the active owner's price-list step.
func (s *Setup) WaitingPrice(owner int64, connection string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	return ok && owner != 0 && d.Profile.OwnerID == owner && d.Step == 2
}

// DeleteDraft removes the owner's unconfirmed company data.
func (s *Setup) DeleteDraft(owner int64, connection string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[connection]
	if !ok {
		return nil
	}
	if owner == 0 || d.Profile.OwnerID != owner {
		return errors.New("draft belongs to another owner")
	}
	delete(s.drafts, connection)
	if err := s.save(); err != nil {
		s.drafts[connection] = d
		return err
	}
	return nil
}
