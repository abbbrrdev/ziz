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
	"crypto/subtle"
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

	// ScopeDocuments is requested incrementally too (задача 46, документы
	// по образцу: computer_task's document_from_template creates the
	// result as a Google Doc, when the person's own Google account has
	// this scope — docgen's .docx is the fallback otherwise).
	ScopeDocuments = "https://www.googleapis.com/auth/documents"

	defaultAuthEndpoint   = "https://accounts.google.com/o/oauth2/v2/auth"
	defaultTokenEndpoint  = "https://oauth2.googleapis.com/token"
	defaultRevokeEndpoint = "https://oauth2.googleapis.com/revoke"

	pendingTTL = 10 * time.Minute
)

// ErrInvalidGrant means Google's refresh token has been revoked or expired.
var ErrInvalidGrant = errors.New("Google invalid_grant")

// Config is the OAuth client registered in Google Cloud Console.
type Config struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string // e.g. https://ziz.example.kz/oauth/google/callback
}

// Token is one person's Google grant.
type Token struct {
	AccessToken       string    `json:"access_token"`
	RefreshToken      string    `json:"refresh_token"`
	Expiry            time.Time `json:"expiry"`
	Scope             string    `json:"scope"` // space-separated, the full granted set
	Email             string    `json:"email,omitempty"`
	Generation        string    `json:"generation,omitempty"`
	RevocationPending bool      `json:"revocation_pending,omitempty"`
	Invalid           bool      `json:"invalid,omitempty"` // refresh returned invalid_grant; reauthorization required
}

func (t Token) hasScope(scope string) bool { return slices.Contains(strings.Fields(t.Scope), scope) }

type pendingAuth struct {
	handle    string
	verifier  string
	scopes    []string
	authURL   string // the full Google URL — only ever handed to the browser via a 302, never retyped by the model
	created   time.Time
	reconnect bool
	binding   string
	started   bool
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

	now            func() time.Time
	onInvalidGrant func(context.Context, string)

	grantMu sync.Mutex // serializes grant exchange and revocation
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
		pt, err := crypt.DecryptContext(key, "google", enc)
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
		enc, err := crypt.EncryptContext(s.key, "google", pt)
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
	return s.connect(handle, scopes, false)
}

// Reconnect starts one consent flow for every scope previously granted to a
// handle after a refresh-token invalid_grant. This restores connected products
// together instead of requiring separate links for mail, calendar, tasks and Classroom.
func (s *Service) Reconnect(handle string) (string, error) {
	s.mu.Lock()
	t, ok := s.tokens[handle]
	scopes := strings.Fields(t.Scope)
	s.mu.Unlock()
	if !ok || !t.Invalid || len(scopes) == 0 {
		return "", errors.New("google: cannot reauthorize without saved scopes")
	}
	return s.connect(handle, scopes, true)
}

// ReconnectPending reports whether a pending callback was issued by Reconnect.
func (s *Service) ReconnectPending(state string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepPendingLocked()
	return s.pending[state].reconnect
}

// SetInvalidGrantHandler installs the app notification hook. It is called
// once, after the invalid status has been persisted and the lock released.
func (s *Service) SetInvalidGrantHandler(fn func(context.Context, string)) {
	s.mu.Lock()
	s.onInvalidGrant = fn
	s.mu.Unlock()
}

func (s *Service) connect(handle string, scopes []string, reconnect bool) (string, error) {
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

	binding, err := randomURLSafe(24)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	s.sweepPendingLocked()
	q := url.Values{
		"client_id":              {s.cfg.ClientID},
		"redirect_uri":           {s.cfg.RedirectURL},
		"response_type":          {"code"},
		"scope":                  {strings.Join(append([]string{"openid", "email"}, scopes...), " ")},
		"access_type":            {"offline"},
		"include_granted_scopes": {"true"},
		"state":                  {state},
		"code_challenge":         {challenge},
		"code_challenge_method":  {"S256"},
	}
	// A fresh refresh token is required to revoke exactly this account.
	q.Set("prompt", "consent")
	authURL := s.AuthEndpoint + "?" + q.Encode()
	s.pending[state] = pendingAuth{handle: handle, verifier: verifier, scopes: scopes, authURL: authURL, created: s.now(), reconnect: reconnect, binding: binding}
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
	if !ok || p.started {
		return "", false
	}
	return p.authURL, true
}

// BeginAuthorization atomically spends the start link while retaining state for the bound callback.
func (s *Service) BeginAuthorization(state string) (string, string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweepPendingLocked()
	p, ok := s.pending[state]
	if !ok || p.started {
		return "", "", false
	}
	p.started = true
	s.pending[state] = p
	return p.authURL, p.binding, true
}

// Callback completes the flow: exchanges the authorization code for tokens
// and saves them for the person who started it. Returns their handle and the
// scopes that particular Connect call requested — callers with several
// products behind the same OAuth client (mail, calendar, tasks, Classroom)
// use that to tell which one just finished, since Google's token response
// itself only reports the full accumulated grant.
func (s *Service) Callback(ctx context.Context, code, state, binding string) (string, []string, error) {
	s.mu.Lock()
	s.sweepPendingLocked()
	p, ok := s.pending[state]
	if !ok || !p.started || binding == "" || subtle.ConstantTimeCompare([]byte(p.binding), []byte(binding)) != 1 {
		s.mu.Unlock()
		return "", nil, errors.New("ссылка устарела или уже использована — попробуй подключить почту заново")
	}
	delete(s.pending, state)
	s.mu.Unlock()

	s.grantMu.Lock()
	defer s.grantMu.Unlock()
	s.mu.Lock()
	revocationPending := s.tokens[p.handle].RevocationPending
	s.mu.Unlock()
	if revocationPending {
		return "", nil, errors.New("google: предыдущий отзыв ещё не завершён")
	}
	generation, err := randomURLSafe(24)
	if err != nil {
		return "", nil, err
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
	if raw.RefreshToken == "" {
		return "", nil, errors.New("Google не выдал новый refresh-токен — попробуй подключить заново")
	}
	previous, existed := s.tokens[p.handle]
	t := previous
	t.AccessToken = raw.AccessToken
	t.RefreshToken = raw.RefreshToken
	t.Email = ""
	t.Invalid = false
	t.Generation = generation
	t.RevocationPending = false
	t.Expiry = s.now().Add(time.Duration(raw.ExpiresIn) * time.Second)
	if raw.Scope != "" {
		t.Scope = raw.Scope
	}
	s.tokens[p.handle] = t
	if err := s.save(); err != nil {
		if existed {
			s.tokens[p.handle] = previous
		} else {
			delete(s.tokens, p.handle)
		}
		return "", nil, err
	}
	return p.handle, p.scopes, nil
}

func (s *Service) sweepPendingLocked() {
	now := s.now()
	for state, p := range s.pending {
		if !now.Before(p.created.Add(pendingTTL)) {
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
		if out.Error == "invalid_grant" {
			return ErrInvalidGrant
		}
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
