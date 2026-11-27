package calendar

import (
	"context"
	"errors"
	"time"

	"github.com/rauan/ziz/internal/google"
)

const (
	SourceGoogle = "google"
	SourceZiz    = "ziz" // the built-in calendar, viewed through the ICS subscription
)

var errCalendarGoogleUnavailable = errors.New("календарь Google недоступен на этом сервере")

// Service resolves which calendar a person actually uses (their Google
// Calendar if connected and granted, otherwise Ziz's own) and serves the ICS
// subscription for the built-in one.
type Service struct {
	Local        *Store
	Google       *google.Service // nil: Google Calendar never available, always use the built-in one
	GoogleClient *GoogleClient
	Loc          *time.Location
	PublicURL    func(path string) string // e.g. web.Server.URL

	now func() time.Time
}

func NewService(dir string, key []byte, loc *time.Location, gsvc *google.Service, publicURL func(string) string) (*Service, error) {
	local, err := OpenStore(dir, key)
	if err != nil {
		return nil, err
	}
	return &Service{Local: local, Google: gsvc, GoogleClient: NewGoogleClient(), Loc: loc, PublicURL: publicURL, now: time.Now}, nil
}

// Provider picks handle's active calendar backend and names it ("google" |
// "ziz") so tools can tell the person which one they're looking at.
func (s *Service) Provider(handle string) (Provider, string) {
	if s.Google != nil && s.Google.Connected(handle) && s.Google.HasScopes(handle, []string{google.ScopeCalendarEvents}) {
		g := googleProvider{client: s.GoogleClient, loc: s.Loc, tokenFn: func(ctx context.Context) (string, error) {
			return s.Google.Token(ctx, handle)
		}}
		return g, SourceGoogle
	}
	return localProvider{store: s.Local, handle: handle}, SourceZiz
}

// ConnectGoogle starts the OAuth flow for the calendar scope on the same
// Google account as mail (internal/google's incremental scopes); nil if
// Google isn't configured on this server at all.
func (s *Service) ConnectGoogle(handle string) (string, error) {
	if s.Google == nil {
		return "", errCalendarGoogleUnavailable
	}
	return s.Google.Connect(handle, []string{google.ScopeCalendarEvents})
}

// ICSURL returns handle's secret subscription link, generating the token on
// first use.
func (s *Service) ICSURL(handle string) (string, error) {
	tok, err := s.Local.Token(handle)
	if err != nil {
		return "", err
	}
	return s.PublicURL("/cal/" + tok + ".ics"), nil
}

// ResolveToken maps an ICS subscription URL's token back to a handle.
func (s *Service) ResolveToken(token string) (string, bool) { return s.Local.HandleForToken(token) }

// Feed renders handle's built-in calendar (not Google's — that already shows
// up in their own Google Calendar app) as an ICS subscription covering
// yesterday through six months out.
func (s *Service) Feed(handle string) string {
	now := s.now()
	events := s.Local.List(handle, now.Add(-24*time.Hour), now.AddDate(0, 0, 180))
	return BuildICS("Ziz", events, s.Loc, now)
}
