package browser

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"
)

const IdleTimeout = 10 * time.Minute

type Outcome struct {
	ID, Owner, TaskID, URL, PaymentURL, Text string
	HandoffReason                            string
	Screenshot                               []byte
	Err                                      error
}
type taskRun struct {
	id, owner, taskID string
	cancel            context.CancelFunc
}
type pendingApproval struct {
	taskID  string
	expires time.Time
}
type Manager struct {
	DataDir, Binary string
	SecretKey       []byte
	Max             int
	Runner          RunnerFunc
	StartSession    func(context.Context, string, string, string) (*Session, error)
	OnError         func(error)
	OnProgress      func(owner, id, text string)
	OnDone          func(Outcome)
	mu              sync.Mutex
	sessions        map[string]*Session
	lastUsed        map[string]time.Time
	runs            map[string]*taskRun
	busy            map[string]bool
	pinUntil        map[string]time.Time
	pendingApproval map[string]pendingApproval
	now             func() time.Time
	wg              sync.WaitGroup
	closed          bool
}
type RunnerFunc func(context.Context, string, *Session, func(string), bool) (string, error)

func NewManager(dataDir, binary string, maxSessions int, run RunnerFunc) *Manager {
	return &Manager{DataDir: dataDir, Binary: binary, Max: maxSessions, Runner: run, sessions: map[string]*Session{}, lastUsed: map[string]time.Time{}, runs: map[string]*taskRun{}, busy: map[string]bool{}, pinUntil: map[string]time.Time{}, pendingApproval: map[string]pendingApproval{}, now: time.Now}
}

func (m *Manager) Start(parent context.Context, owner, taskID, instruction string, confirmed bool) (string, error) {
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
		m.mu.Unlock()
		return "", errors.New("у тебя уже выполняется задача в браузере")
	}
	if m.sessions[owner] == nil && len(m.sessions) >= max(m.Max, 1) {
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
	if s == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		var err error
		starter := m.StartSession
		if starter == nil {
			starter = func(c context.Context, binary, dir, owner string) (*Session, error) {
				return Start(c, binary, dir, owner, m.SecretKey)
			}
		}
		s, err = starter(ctx, m.Binary, m.DataDir, owner)
		cancel()
		if err != nil {
			m.mu.Unlock()
			return "", err
		}
		m.sessions[owner] = s
	}
	delete(m.pendingApproval, owner)
	id := randomID()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 15*time.Minute)
	m.busy[owner] = true
	m.lastUsed[owner] = m.now()
	m.runs[id] = &taskRun{id: id, owner: owner, taskID: taskID, cancel: cancel}
	m.wg.Add(1)
	m.mu.Unlock()
	go func() { defer m.wg.Done(); defer cancel(); m.run(ctx, id, owner, taskID, instruction, s, confirmed) }()
	return id, nil
}

func randomID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
func (m *Manager) run(ctx context.Context, id, owner, taskID, instruction string, s *Session, confirmed bool) {
	progress := func(text string) {
		if m.OnProgress != nil {
			m.OnProgress(owner, id, text)
		}
	}
	text, err := m.Runner(ctx, instruction, s, progress, confirmed)
	inspectCtx, inspectCancel := context.WithTimeout(context.Background(), 5*time.Second)
	shot, _ := s.Screenshot(inspectCtx)
	url, _ := s.URL(inspectCtx)
	pageHTML, _ := s.HTML(inspectCtx)
	handoff := DetectHumanInput(pageHTML)
	risk, _ := s.PaymentRisk(inspectCtx)
	var paymentBlocked *PaymentBlockedError
	if errors.As(err, &paymentBlocked) {
		risk = paymentBlocked.Risk
	}
	if risk.Blocked {
		handoff = "Ziz остановился перед оплатой: " + risk.Reason
	}
	inspectCancel()
	m.mu.Lock()
	delete(m.runs, id)
	m.busy[owner] = false
	m.lastUsed[owner] = m.now()
	var blocked *IrreversibleBlockedError
	if errors.As(err, &blocked) {
		m.pendingApproval[owner] = pendingApproval{taskID: taskID, expires: m.now().Add(15 * time.Minute)}
	}
	m.mu.Unlock()
	if m.OnDone != nil {
		m.OnDone(Outcome{ID: id, Owner: owner, TaskID: taskID, URL: url, PaymentURL: risk.PaymentURL, Text: text, Screenshot: shot, Err: err, HandoffReason: handoff})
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
			r.cancel()
			stopped = true
		}
	}
	return stopped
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
