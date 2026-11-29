package businessmode

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/crypt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/i18n"
)

// AltegioSetup keeps unconfirmed credentials encrypted, never in history.
// The caller must intercept credential messages before normal chat handling.
type AltegioSetup struct {
	mu            sync.Mutex
	profiles      *Store
	partner, base string
	http          *http.Client
	timezone      *time.Location
	drafts        map[int64]altegioSetupDraft
	now           func() time.Time
	path          string
	key           []byte
}
type altegioSetupDraft struct {
	Connection, Location, Token, Nonce string
	Step                               int
	Expiry                             time.Time
	Original                           Profile
	Services                           []booking.Service
}

func NewAltegioSetup(profiles *Store, partner, base string, client *http.Client, loc *time.Location) (*AltegioSetup, error) {
	if profiles == nil || loc == nil {
		return nil, booking.ErrInvalid
	}
	if base == "" {
		base = "https://api.alteg.io/api/v1"
	}
	return &AltegioSetup{profiles: profiles, partner: partner, base: base, http: client, timezone: loc, drafts: map[int64]altegioSetupDraft{}, now: time.Now}, nil
}

// OpenAltegioSetup persists pending state so token entry remains intercepted after restart.
func OpenAltegioSetup(dir string, key []byte, profiles *Store, partner, base string, client *http.Client, loc *time.Location) (*AltegioSetup, error) {
	if err := crypt.RequireKey(key, "altegio_setup.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s, err := NewAltegioSetup(profiles, partner, base, client, loc)
	if err != nil {
		return nil, err
	}
	s.path = filepath.Join(dir, "altegio_setup.json")
	s.key = append([]byte(nil), key...)
	if err = crypt.LoadJSON(s.path, s.key, "altegio-setup", &s.drafts); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if s.drafts == nil {
		s.drafts = map[int64]altegioSetupDraft{}
	}
	return s, nil
}
func (s *AltegioSetup) save() error {
	if s.path == "" {
		return nil
	}
	return crypt.SaveJSON(s.path, s.key, "altegio-setup", s.drafts)
}
func (s *AltegioSetup) Begin(owner int64, connection string, langs ...string) (string, error) {
	if strings.TrimSpace(s.partner) == "" {
		return "", errors.New("Altegio partner token unavailable")
	}
	p, ok := s.profiles.Get(owner, connection)
	if !ok || p.Disabled {
		return "", booking.ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drafts[owner] = altegioSetupDraft{Connection: connection, Original: p, Expiry: s.now().Add(15 * time.Minute)}
	if err := s.save(); err != nil {
		delete(s.drafts, owner)
		return "", err
	}
	return i18n.T(flowLang(langs), "business_flow.altegio_branch"), nil
}
func (s *AltegioSetup) Active(owner int64, connection string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[owner]
	return ok && d.Connection == connection
}

// Input takes one private owner message. Token messages must not be persisted.
func (s *AltegioSetup) Input(ctx context.Context, owner int64, connection, text string, langs ...string) (string, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[owner]
	if !ok || d.Connection != connection || !s.now().Before(d.Expiry) {
		delete(s.drafts, owner)
		_ = s.save()
		return "", "", false, booking.ErrForbidden
	}
	if d.Step == 0 {
		n, err := strconv.ParseUint(strings.TrimSpace(text), 10, 64)
		if err != nil || n == 0 {
			return i18n.T(flowLang(langs), "business_flow.altegio_branch_numeric"), "", false, nil
		}
		d.Location = strconv.FormatUint(n, 10)
		d.Step = 1
		s.drafts[owner] = d
		if err := s.save(); err != nil {
			return "", "", false, err
		}
		return i18n.T(flowLang(langs), "business_flow.altegio_token"), "", false, nil
	}
	if d.Step != 1 {
		return "", "", false, errors.New("awaiting confirmation")
	}
	token := strings.TrimSpace(text)
	if len(token) == 0 || len(token) > 4096 || strings.ContainsAny(token, "\r\n") {
		return i18n.T(flowLang(langs), "business_flow.altegio_token_invalid"), "", false, nil
	}
	client, err := booking.NewAltegio(s.base, d.Location, s.partner, token, s.http, s.timezone)
	if err != nil {
		return "", "", false, errors.New("cannot validate Altegio credentials")
	}
	if err = client.ValidateCompany(ctx); err != nil {
		return "", "", false, errors.New("cannot validate Altegio credentials")
	}
	services, err := client.Services(ctx)
	if err != nil || len(services) == 0 {
		return "", "", false, errors.New("cannot load Altegio services")
	}
	for _, p := range s.profiles.Profiles() {
		if p.ConnectionID != connection && p.AltegioCompanyID == d.Location {
			return "", "", false, errors.New("location already attached")
		}
	}
	var random [18]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "", "", false, err
	}
	d.Token = token
	d.Services = services
	d.Nonce = base64.RawURLEncoding.EncodeToString(random[:])
	d.Step = 2
	s.drafts[owner] = d
	if err := s.save(); err != nil {
		delete(s.drafts, owner)
		return "", "", false, err
	}
	var b strings.Builder
	b.WriteString(i18n.T(flowLang(langs), "business_flow.altegio_summary", d.Location, len(services)))
	for i, v := range services {
		if i >= 8 {
			break
		}
		fmt.Fprintf(&b, "\n• %s", v.Name)
	}
	return b.String(), d.Nonce, true, nil
}
func (s *AltegioSetup) Confirm(owner int64, connection, nonce string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.drafts[owner]
	if !ok || d.Connection != connection || d.Step != 2 || nonce == "" || d.Nonce != nonce || !s.now().Before(d.Expiry) {
		return booking.ErrForbidden
	}
	p, ok := s.profiles.Get(owner, connection)
	if !ok || !reflect.DeepEqual(p, d.Original) {
		return errors.New("profile changed; retry setup")
	}
	for _, other := range s.profiles.Profiles() {
		if other.ConnectionID != connection && other.AltegioCompanyID == d.Location {
			return booking.ErrForbidden
		}
	}
	p.Provider = "altegio"
	p.AltegioCompanyID = d.Location
	p.AltegioToken = d.Token
	if err := s.profiles.Put(owner, p); err != nil {
		return err
	}
	delete(s.drafts, owner)
	return s.save()
}
func (s *AltegioSetup) Cancel(owner int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.drafts, owner)
	return s.save()
}

// PendingOwner remains true even if a connection was disabled while a token
// was being requested, preventing the next private message entering history.
func (s *AltegioSetup) PendingOwner(owner int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.drafts[owner]
	return owner != 0 && ok
}
