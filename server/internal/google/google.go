// Package google implements Google's OAuth 2.0 authorization-code flow with
// PKCE on plain net/http, for Gmail (and later Calendar) access on behalf of
// one person at a time. Tokens are kept encrypted at rest (internal/crypt,
// ZIZ_SECRET_KEY) in data/google.json.
//
// Scopes are requested incrementally: Connect always passes
// include_granted_scopes=true, so asking for a new scope later (e.g. the
// calendar scopes of task 2) extends the same grant instead of replacing it.
package google

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const (
	ScopeGmailReadonly = "https://www.googleapis.com/auth/gmail.readonly"
	ScopeGmailCompose  = "https://www.googleapis.com/auth/gmail.compose"
	ScopeGmailSend     = "https://www.googleapis.com/auth/gmail.send"

	// ScopeCalendarEvents is requested incrementally on top of the mail
	// scopes (task 1's OAuth client) — see docs/tasks/02-calendar.md.
	ScopeCalendarEvents = "https://www.googleapis.com/auth/calendar.events"

	// ScopeTasks and the Classroom scopes are requested incrementally too
	// (task 26, docs/tasks/26-google-tasks-classroom.md). Classroom is
	// read-only on purpose — Ziz only reports assignments and deadlines, it
	// never submits work or touches rosters.
	ScopeTasks                 = "https://www.googleapis.com/auth/tasks"
	ScopeClassroomCourses      = "https://www.googleapis.com/auth/classroom.courses.readonly"
	ScopeClassroomCourseWorkMe = "https://www.googleapis.com/auth/classroom.coursework.me.readonly"

	defaultAuthEndpoint   = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultTokenEndpoint  = "https://oauth2.googleapis.com/token"
	defaultRevokeEndpoint = "https://oauth2.googleapis.com/revoke"

	pendingTTL = 10 * time.Minute
)

// Config is the OAuth client registered in Google Cloud Console.
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string // e.g. https://ziz.example.kz/oauth/google/callback
}

// Token is one person's Google grant.
type Token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	Expiry       time.Time `json:"expiry"`
	Scope        string    `json:"scope"` // space-separated, the full granted set
	Email        string    `json:"email,omitempty"`
}

func (t Token) hasScope(scope string) bool { return slices.Contains(strings.Fields(t.Scope), scope) }

type pendingAuth struct {
	handle   string
	verifier string
	scopes   []string
	authURL  string // the full Google URL — only ever handed to the browser via a 302, never retyped by the model
	created  time.Time
}

// Service manages Google OAuth connections for every person Ziz talks to.
type Service struct {
	cfg  Config
	key  []byte
	http *http.Client
	path string

	// PublicURL builds a full public link from a path (e.g. web.Server.URL).
	// Connect uses it to hand out a short /oauth/google/start/<state> link
	// instead of Google's own URL — that one is long and, worse, contains
	// several "https://www.googleapis.com/auth/…" scope strings back to
	// back, which an LLM asked to relay it verbatim can garble (seen in
	// practice: "…/auth/googleapis.com/auth/gmail.send" → invalid_scope).
	PublicURL func(path string) string

	// Overridable for tests; default to the real Google endpoints.
	AuthEndpoint, TokenEndpoint, RevokeEndpoint string

	now func() time.Time

	mu      sync.Mutex
	tokens  map[string]Token // handle -> decrypted token, mirrors the file on disk
	pending map[string]pendingAuth
}

// Open loads data/google.json (if present) and decrypts its tokens with key
// (ZIZ_SECRET_KEY, 32 bytes — see internal/crypt). key must not be empty.
// publicURL builds a full public link from a path (e.g. web.Server.URL) —
// see Service.PublicURL.
func Open(dir string, cfg Config, key []byte, publicURL func(string) string) (*Service, error) {
	if len(key) != 32 {
		return nil, errors.New("google: ZIZ_SECRET_KEY is required (32 bytes, base64) to store tokens encrypted")
	}
	s := &Service{
		cfg: cfg, key: key, http: &http.Client{Timeout: 15 * time.Second},
		path:           filepath.Join(dir, "google.json"),
		PublicURL:      publicURL,
		AuthEndpoint:   defaultAuthEndpoint,
		TokenEndpoint:  defaultTokenEndpoint,
		RevokeEndpoint: defaultRevokeEndpoint,
		now:            time.Now,
		tokens:         map[string]Token{},
		pending:        map[string]pendingAuth{},
	}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	var stored map[string]string
	if err := json.Unmarshal(b, &stored); err != nil {
		return nil, fmt.Errorf("google.json: %w", err)
	}
	for handle, enc := range stored {
		pt, err := crypt.Decrypt(key, enc)
		if err != nil {
			return nil, fmt.Errorf("google.json: decrypt %s: %w (wrong ZIZ_SECRET_KEY?)", handle, err)
		}
		var t Token
		if err := json.Unmarshal(pt, &t); err != nil {
			return nil, fmt.Errorf("google.json: %s: %w", handle, err)
		}
		s.tokens[handle] = t
	}
	return s, nil
}

func (s *Service) save() error {
	out := map[string]string{}
	for handle, t := range s.tokens {
		pt, err := json.Marshal(t)
		if err != nil {
			return err
		}
		enc, err := crypt.Encrypt(s.key, pt)
		if err != nil {
			return err
		}
		out[handle] = enc
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Connect begins the flow for handle: generates PKCE verifier/challenge and
// an unguessable state, remembers them server-side (including Google's full
// auth URL), and returns a short link to send the person to instead —
// /oauth/google/start/<state> 302s to it. prompt=consent is requested
// whenever handle has no grant yet, or is asking for scopes it doesn't
// already have — Google only returns a refresh token on those runs.
func (s *Service) Connect(handle string, scopes []string) (string, error) {
	if s.cfg.ClientID == "" || s.cfg.RedirectURL == "" {
		return "", errors.New("google: OAuth не настроен (ZIZ_GOOGLE_CLIENT_ID / ZIZ_PUBLIC_URL)")
	}
	verifier, err := randomURLSafe(32)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	state, err := randomURLSafe(24)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	s.sweepPendingLocked()
	existing, known := s.tokens[handle]
	needsConsent := !known
	for _, sc := range scopes {
		if known && !existing.hasScope(sc) {
			needsConsent = true
		}
	}

	q := url.Values{
		"client_id":              {s.cfg.ClientID},
		"redirect_uri":           {s.cfg.RedirectURL},
		"response_type":          {"code"},
		"scope":                  {strings.Join(scopes, " ")},
		"access_type":            {"offline"},
		"include_granted_scopes": {"true"},
		"state":                  {state},
		"code_challenge":         {challenge},
		"code_challenge_method":  {"S256"},
	}
	if needsConsent {
		q.Set("prompt", "consent")
	}
	authURL := s.AuthEndpoint + "?" + q.Encode()
	s.pending[state] = pendingAuth{handle: handle, verifier: verifier, scopes: scopes, authURL: authURL, created: s.now()}
	s.mu.Unlock()

	return s.PublicURL("/oauth/google/start/" + state), nil
}

// ResolveStart looks up a pending auth attempt's full Google URL for the
// short /oauth/google/start/<state> redirect. ok is false for an unknown or
// expired state (same TTL as the rest of the flow) — the caller should show
// a plain "link expired, ask Ziz for a new one" page rather than a bare 404.
func (s *Service) ResolveStart(state string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepPendingLocked()
	p, ok := s.pending[state]
	if !ok {
		return "", false
	}
	return p.authURL, true
}

// Callback completes the flow: exchanges the authorization code for tokens
// and saves them for the person who started it. Returns their handle and the
// scopes that particular Connect call requested — callers with several
// products behind the same OAuth client (mail, calendar, tasks, Classroom)
// use that to tell which one just finished, since Google's token response
// itself only reports the full accumulated grant.
func (s *Service) Callback(ctx context.Context, code, state string) (string, []string, error) {
	s.mu.Lock()
	s.sweepPendingLocked()
	p, ok := s.pending[state]
	delete(s.pending, state) // single use
	s.mu.Unlock()
	if !ok {
		return "", nil, errors.New("ссылка устарела или уже использована — попробуй подключить почту заново")
	}

	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {s.cfg.RedirectURL},
		"client_id":     {s.cfg.ClientID},
		"client_secret": {s.cfg.ClientSecret},
		"code_verifier": {p.verifier},
	}
	var raw tokenResponse
	if err := s.postForm(ctx, s.TokenEndpoint, form, &raw); err != nil {
		return "", nil, fmt.Errorf("обмен кода на токен: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tokens[p.handle] // zero value if first time
	t.AccessToken = raw.AccessToken
	if raw.RefreshToken != "" { // Google omits it on re-consent without prompt=consent
		t.RefreshToken = raw.RefreshToken
	}
	if t.RefreshToken == "" {
		return "", nil, errors.New("Google не выдал refresh-токен — убедись, что это первое подключение или сними доступ в myaccount.google.com/permissions и попробуй снова")
	}
	t.Expiry = s.now().Add(time.Duration(raw.ExpiresIn) * time.Second)
	if raw.Scope != "" {
		t.Scope = raw.Scope
	}
	s.tokens[p.handle] = t
	if err := s.save(); err != nil {
		return "", nil, err
	}
	return p.handle, p.scopes, nil
}

// Token returns a valid access token for handle, refreshing it first if it
// has expired.
func (s *Service) Token(ctx context.Context, handle string) (string, error) {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok {
		return "", errors.New("почта не подключена — предложи connect_email")
	}
	if s.now().Before(t.Expiry.Add(-1 * time.Minute)) {
		return t.AccessToken, nil
	}

	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {t.RefreshToken},
		"client_id":     {s.cfg.ClientID},
		"client_secret": {s.cfg.ClientSecret},
	}
	var raw tokenResponse
	if err := s.postForm(ctx, s.TokenEndpoint, form, &raw); err != nil {
		return "", fmt.Errorf("обновление токена: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	t = s.tokens[handle] // re-read in case Callback raced us
	t.AccessToken = raw.AccessToken
	t.Expiry = s.now().Add(time.Duration(raw.ExpiresIn) * time.Second)
	if raw.Scope != "" {
		t.Scope = raw.Scope
	}
	s.tokens[handle] = t
	if err := s.save(); err != nil {
		return "", err
	}
	return t.AccessToken, nil
}

// SetEmail records the account's address (e.g. from mail.Profile right after
// connecting), shown back to the person so they know which inbox is linked.
func (s *Service) SetEmail(handle, email string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tokens[handle]
	if !ok {
		return errors.New("почта не подключена")
	}
	t.Email = email
	s.tokens[handle] = t
	return s.save()
}

// Connected reports whether handle has an active Google grant.
func (s *Service) Connected(handle string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.tokens[handle]
	return ok
}

// Email is the connected account's address, if known.
func (s *Service) Email(handle string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tokens[handle].Email
}

// HasScopes reports whether handle's grant already covers every scope.
func (s *Service) HasScopes(handle string, scopes []string) bool {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok {
		return false
	}
	for _, sc := range scopes {
		if !t.hasScope(sc) {
			return false
		}
	}
	return true
}

// Handles lists everyone currently connected (for background polling).
func (s *Service) Handles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.tokens))
	for h := range s.tokens {
		out = append(out, h)
	}
	return out
}

// Disconnect revokes and forgets handle's grant. Revocation failing (e.g. the
// token was already invalid) doesn't stop the local record from being erased.
func (s *Service) Disconnect(ctx context.Context, handle string) error {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	s.mu.Unlock()
	if !ok {
		return nil
	}
	_ = s.postForm(ctx, s.RevokeEndpoint, url.Values{"token": {t.RefreshToken}}, nil)
	s.mu.Lock()
	delete(s.tokens, handle)
	err := s.save()
	s.mu.Unlock()
	return err
}

func (s *Service) sweepPendingLocked() {
	now := s.now()
	for state, p := range s.pending {
		if now.Sub(p.created) > pendingTTL {
			delete(s.pending, state)
		}
	}
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	Error        string `json:"error"`
	ErrorDesc    string `json:"error_description"`
}

func (s *Service) postForm(ctx context.Context, endpoint string, form url.Values, out *tokenResponse) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("bad response (status %d): %w", resp.StatusCode, err)
	}
	if out.Error != "" {
		return fmt.Errorf("%s: %s", out.Error, out.ErrorDesc)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d: %s", resp.StatusCode, string(body))
	}
	return nil
}

func randomURLSafe(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
