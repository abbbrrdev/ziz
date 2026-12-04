package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/rauan/ziz/internal/group"
	"log/slog"
	"sync"
	"time"
)

const IdleTimeout = 10 * time.Minute

type Outcome struct {
	ID, Owner, TaskID, URL, PaymentURL, Text, GroupID string
	// HandoffReason is empty, or one of RiskReason's/HandoffReason's own
	// string values (e.g. "payment_url", "password") — a stable code, not
	// a composed sentence. internal/app/cloudbrowser.go is the only
	// consumer; it looks the code up in internal/i18n to build the
	// sentence in the person's own language.
	HandoffReason string
	Screenshot    []byte
	Err           error
}
type taskRun struct {
	id, owner, taskID, groupID string
	cancel                     context.CancelFunc
	stopRequested              bool
}

// AlreadyRunningError gives the agent the active run ID without treating a
// repeated tool call as a reason to replace the person's task.
type AlreadyRunningError struct{ SessionID string }

func (e *AlreadyRunningError) Error() string             { return "browser task is already running" }
func (e *AlreadyRunningError) ExistingSessionID() string { return e.SessionID }

type pendingApproval struct {
	taskID  string
	expires time.Time
}
type Manager struct {
	DataDir, Binary string
	WorkDir         string
	SecretKey       []byte
	Max             int
	Runner          RunnerFunc
	// KnownEmail returns the email address already connected by this owner.
	// It is passed to the browser runner only to fill a clearly labelled login
	// field on the site the person asked to open; it is never put into an LLM
	// instruction or a browser outcome.
	KnownEmail      func(owner string) string
	StartSession    func(context.Context, string, string, string) (*Session, error)
	OpenURL         func(context.Context, *Session, string) error
	OnError         func(error)
	OnProgress      func(owner, id, text string)
	OnDone          func(Outcome)
	Log             *slog.Logger
	mu              sync.Mutex
	sessions        map[string]*Session
	lastUsed        map[string]time.Time
	runs            map[string]*taskRun
	busy            map[string]bool
	starting        map[string]bool
	pinUntil        map[string]time.Time
	pendingApproval map[string]pendingApproval
	forgetting      map[string]bool
	now             func() time.Time
	wg              sync.WaitGroup
	closed          bool
}
type RunnerFunc func(context.Context, string, string, *Session, func(string), bool, string) (string, error)

func NewManager(dataDir, binary string, maxSessions int, run RunnerFunc) *Manager {
	return &Manager{DataDir: dataDir, Binary: binary, Max: maxSessions, Runner: run, sessions: map[string]*Session{}, lastUsed: map[string]time.Time{}, runs: map[string]*taskRun{}, busy: map[string]bool{}, starting: map[string]bool{}, pinUntil: map[string]time.Time{}, pendingApproval: map[string]pendingApproval{}, forgetting: map[string]bool{}, now: time.Now}
}

func (m *Manager) Start(parent context.Context, owner, taskID, instruction string, confirmed bool) (string, error) {
	return m.StartAt(parent, owner, taskID, instruction, "", confirmed)
}

// StartAt starts a task and opens site before the computer-use model sees its
// first screenshot. Site is kept separate from the natural-language task so
// the model never has to pretend a headless browser has an address bar.
func (m *Manager) StartAt(parent context.Context, owner, taskID, instruction, site string, confirmed bool) (string, error) {
	if owner == "" || instruction == "" {
		return "", errors.New("browser: owner and instruction are required")
	}
	if m.Runner == nil {
		return "", errors.New("browser: runner is not configured")
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", errors.New("browser: manager is closed")
	}
	m.pruneLocked()
	if m.busy[owner] {
		id := ""
		for _, r := range m.runs {
			if r.owner == owner {
				id = r.id
				break
			}
		}
		m.mu.Unlock()
		if id != "" {
			return id, &AlreadyRunningError{SessionID: id}
		}
		return "", errors.New("у тебя уже выполняется задача в браузере")
	}
	if m.sessions[owner] == nil && len(m.sessions)+len(m.starting) >= max(m.Max, 1) {
		m.mu.Unlock()
		return "", errors.New("сейчас все облачные браузеры заняты; попробуй чуть позже")
	}
	if confirmed {
		p, ok := m.pendingApproval[owner]
		if !ok || !p.expires.After(m.now()) || p.taskID != taskID {
			delete(m.pendingApproval, owner)
			m.mu.Unlock()
			return "", errors.New("browser: no valid approval for this action")
		}
	}
	s := m.sessions[owner]
	delete(m.pendingApproval, owner)
	id := randomID()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Minute)
	m.busy[owner] = true
	if s == nil {
		m.starting[owner] = true
	}
	m.lastUsed[owner] = m.now()
	m.runs[id] = &taskRun{id: id, owner: owner, taskID: taskID, groupID: group.BrowserGroup(parent), cancel: cancel}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.run(ctx, id, owner, taskID, instruction, site, s, confirmed)
	}()
	return id, nil
}

func randomID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func (m *Manager) run(ctx context.Context, id, owner, taskID, instruction, site string, s *Session, confirmed bool) {
	if s == nil {
		var err error
		s, err = m.startSession(ctx, owner)
		if err != nil {
			m.finish(Outcome{ID: id, Owner: owner, TaskID: taskID, Err: err})
			return
		}
	}
	if site != "" {
		openURL := m.OpenURL
		if openURL == nil {
			openURL = func(ctx context.Context, s *Session, site string) error { return s.OpenURL(ctx, site) }
		}
		if err := openURL(ctx, s, site); err != nil {
			outcome := Outcome{ID: id, Owner: owner, TaskID: taskID, Err: err}
			var paymentBlocked *PaymentBlockedError
			if errors.As(err, &paymentBlocked) {
				outcome.PaymentURL = paymentBlocked.Risk.PaymentURL
				outcome.HandoffReason = string(paymentBlocked.Risk.Reason)
			}
			m.finish(outcome)
			return
		}
	}
	progress := func(text string) {
		if m.OnProgress != nil && group.BrowserGroup(ctx) == "" {
			m.OnProgress(owner, id, text)
		}
	}
	email := ""
	if m.KnownEmail != nil {
		email = m.KnownEmail(owner)
	}
	text, err := m.Runner(ctx, instruction, site, s, progress, confirmed, email)
	inspectCtx, inspectCancel := context.WithTimeout(context.Background(), 5*time.Second)
	shot, _ := s.Screenshot(inspectCtx)
	url, _ := s.URL(inspectCtx)
	pageHTML, _ := s.HTML(inspectCtx)
	handoff := string(DetectHumanInput(pageHTML))
	risk, _ := s.PaymentRisk(inspectCtx)
	var paymentBlocked *PaymentBlockedError
	if errors.As(err, &paymentBlocked) {
		risk = paymentBlocked.Risk
	}
	if risk.Blocked {
		handoff = string(risk.Reason)
	}
	inspectCancel()
	m.finish(Outcome{ID: id, Owner: owner, TaskID: taskID, URL: url, PaymentURL: risk.PaymentURL, Text: text, Screenshot: shot, Err: err, HandoffReason: handoff})
}

// startSession keeps slow Chromium setup out of the tool call. Its bounded
// context lets a failed process report an outcome instead of holding chat for
// a startup timeout.
func (m *Manager) startSession(ctx context.Context, owner string) (*Session, error) {
	startCtx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()
	starter := m.StartSession
	if starter == nil {
		starter = func(c context.Context, binary, dir, owner string) (*Session, error) {
			return startWithWorkDir(c, binary, dir, m.WorkDir, owner, m.SecretKey, m.Log)
		}
	}
	s, err := starter(startCtx, m.Binary, m.DataDir, owner)
	if err != nil {
		m.clearStarting(owner)
		m.reportError(err)
		return nil, err
	}
	m.mu.Lock()
	delete(m.starting, owner)
	stopped := m.closed || ctx.Err() != nil || m.forgetting[owner]
	if !stopped {
		m.sessions[owner] = s
		m.lastUsed[owner] = m.now()
	}
	m.mu.Unlock()
	if stopped {
		s.DiscardProfile()
		_ = s.Close()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return nil, errors.New("browser: manager is closed")
	}
	return s, nil
}

func (m *Manager) clearStarting(owner string) {
	m.mu.Lock()
	delete(m.starting, owner)
	m.mu.Unlock()
}

func (m *Manager) reportError(err error) {
	if err != nil && m.OnError != nil {
		m.OnError(err)
	}
}

func (m *Manager) finish(o Outcome) {
	m.mu.Lock()
	run := m.runs[o.ID]
	delete(m.runs, o.ID)
	delete(m.starting, o.Owner)
	m.busy[o.Owner] = false
	if m.sessions[o.Owner] != nil {
		m.lastUsed[o.Owner] = m.now()
	} else {
		delete(m.lastUsed, o.Owner)
	}
	var blocked *IrreversibleBlockedError
	if errors.As(o.Err, &blocked) {
		m.pendingApproval[o.Owner] = pendingApproval{taskID: o.TaskID, expires: m.now().Add(15 * time.Minute)}
	}
	forget := m.forgetting[o.Owner]
	var session *Session
	if forget {
		delete(m.forgetting, o.Owner)
		delete(m.pendingApproval, o.Owner)
		session = m.sessions[o.Owner]
		delete(m.sessions, o.Owner)
		delete(m.lastUsed, o.Owner)
		delete(m.pinUntil, o.Owner)
	}
	if run != nil {
		o.GroupID = run.groupID
	}
	silentStop := run != nil && run.stopRequested && errors.Is(o.Err, context.Canceled)
	m.mu.Unlock()
	if session != nil {
		session.DiscardProfile()
		if err := session.Close(); err != nil && m.OnError != nil {
			m.OnError(err)
		}
	}
	if !silentStop && !forget && m.OnDone != nil {
		m.OnDone(o)
	}
}

func (m *Manager) Confirm(owner, taskID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.pendingApproval[owner]
	if !ok || !p.expires.After(m.now()) || p.taskID != taskID {
		delete(m.pendingApproval, owner)
		return false
	}
	return true
}

func (m *Manager) Stop(owner string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	stopped := false
	for _, r := range m.runs {
		if owner == "" || r.owner == owner {
			r.stopRequested = true
			r.cancel()
			stopped = true
		}
	}
	return stopped
}

// ForgetOwner cancels active work and removes the owner's encrypted Chromium
// profile. If a task is still stopping, finish performs the final close so it
// cannot save the profile again after this method returns.
func (m *Manager) ForgetOwner(owner string) error {
	m.mu.Lock()
	m.forgetting[owner] = true
	delete(m.pendingApproval, owner)
	for _, run := range m.runs {
		if run.owner == owner {
			run.stopRequested = true
			run.cancel()
		}
	}
	session := m.sessions[owner]
	busy := m.busy[owner]
	if session != nil && !busy {
		delete(m.sessions, owner)
		delete(m.lastUsed, owner)
		delete(m.pinUntil, owner)
		delete(m.forgetting, owner)
	}
	m.mu.Unlock()
	if session != nil && !busy {
		session.DiscardProfile()
		return session.Close()
	}
	if session == nil && !busy {
		m.mu.Lock()
		delete(m.forgetting, owner)
		m.mu.Unlock()
		return ForgetProfile(m.DataDir, owner)
	}
	return nil
}
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	for _, r := range m.runs {
		r.cancel()
	}
	m.mu.Unlock()
	m.wg.Wait()
	m.mu.Lock()
	defer m.mu.Unlock()
	for owner, s := range m.sessions {
		if err := s.Close(); err != nil && m.OnError != nil {
			m.OnError(err)
		}
		delete(m.sessions, owner)
	}
}
func (m *Manager) Sweep() { m.mu.Lock(); m.pruneLocked(); m.mu.Unlock() }
func (m *Manager) Session(owner string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[owner]
}
func (m *Manager) Pin(owner string, until time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if until.After(m.pinUntil[owner]) {
		m.pinUntil[owner] = until
	}
}
func (m *Manager) Touch(owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sessions[owner] != nil {
		m.lastUsed[owner] = m.now()
	}
}
func (m *Manager) pruneLocked() {
	now := m.now()
	for owner, s := range m.sessions {
		if !m.busy[owner] && !m.pinUntil[owner].After(now) && now.Sub(m.lastUsed[owner]) >= IdleTimeout {
			if err := s.Close(); err != nil && m.OnError != nil {
				m.OnError(err)
			}
			delete(m.sessions, owner)
			delete(m.lastUsed, owner)
			delete(m.pinUntil, owner)
		}
	}
}
