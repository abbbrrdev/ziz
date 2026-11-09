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
	ID, Owner, TaskID, URL, Text string
	Screenshot                   []byte
	Err                          error
}
type taskRun struct {
	id, owner, taskID string
	cancel            context.CancelFunc
}
type Manager struct {
	DataDir, Binary string
	Max             int
	Runner          RunnerFunc
	OnProgress      func(owner, id, text string)
	OnDone          func(Outcome)
	mu              sync.Mutex
	sessions        map[string]*Session
	lastUsed        map[string]time.Time
	runs            map[string]*taskRun
	busy            map[string]bool
	now             func() time.Time
}
type RunnerFunc func(context.Context, string, *Session, func(string)) (string, error)

func NewManager(dataDir, binary string, maxSessions int, run RunnerFunc) *Manager {
	return &Manager{DataDir: dataDir, Binary: binary, Max: maxSessions, Runner: run, sessions: map[string]*Session{}, lastUsed: map[string]time.Time{}, runs: map[string]*taskRun{}, busy: map[string]bool{}, now: time.Now}
}

func (m *Manager) Start(parent context.Context, owner, taskID, instruction string) (string, error) {
	if owner == "" || instruction == "" {
		return "", errors.New("browser: owner and instruction are required")
	}
	if m.Runner == nil {
		return "", errors.New("browser: runner is not configured")
	}
	m.mu.Lock()
	m.pruneLocked()
	if m.busy[owner] {
		m.mu.Unlock()
		return "", errors.New("у тебя уже выполняется задача в браузере")
	}
	if m.sessions[owner] == nil && len(m.sessions) >= max(m.Max, 1) {
		m.mu.Unlock()
		return "", errors.New("сейчас все облачные браузеры заняты; попробуй чуть позже")
	}
	s := m.sessions[owner]
	if s == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		var err error
		s, err = Start(ctx, m.Binary, m.DataDir, owner)
		cancel()
		if err != nil {
			m.mu.Unlock()
			return "", err
		}
		m.sessions[owner] = s
	}
	id := randomID()
	ctx, cancel := context.WithCancel(parent)
	m.busy[owner] = true
	m.lastUsed[owner] = m.now()
	m.runs[id] = &taskRun{id: id, owner: owner, taskID: taskID, cancel: cancel}
	m.mu.Unlock()
	go m.run(ctx, id, owner, taskID, instruction, s)
	return id, nil
}

func randomID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
func (m *Manager) run(ctx context.Context, id, owner, taskID, instruction string, s *Session) {
	progress := func(text string) {
		if m.OnProgress != nil {
			m.OnProgress(owner, id, text)
		}
	}
	text, err := m.Runner(ctx, instruction, s, progress)
	shot, _ := s.Screenshot(context.Background())
	url, _ := s.URL(context.Background())
	m.mu.Lock()
	delete(m.runs, id)
	m.busy[owner] = false
	m.lastUsed[owner] = m.now()
	m.mu.Unlock()
	if m.OnDone != nil {
		m.OnDone(Outcome{ID: id, Owner: owner, TaskID: taskID, URL: url, Text: text, Screenshot: shot, Err: err})
	}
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
	defer m.mu.Unlock()
	for _, r := range m.runs {
		r.cancel()
	}
	for owner, s := range m.sessions {
		s.Close()
		delete(m.sessions, owner)
	}
}
func (m *Manager) Sweep() { m.mu.Lock(); m.pruneLocked(); m.mu.Unlock() }
func (m *Manager) pruneLocked() {
	now := m.now()
	for owner, s := range m.sessions {
		if !m.busy[owner] && now.Sub(m.lastUsed[owner]) >= IdleTimeout {
			s.Close()
			delete(m.sessions, owner)
			delete(m.lastUsed, owner)
		}
	}
}
