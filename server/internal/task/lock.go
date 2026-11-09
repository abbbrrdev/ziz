package task

import "sync"

// Locker serializes work on one task at a time: two events for the same
// task (an outreach reply and a scheduler tick racing each other, say)
// queue up on the mutex instead of advancing the task concurrently. Events
// for different tasks never block each other.
type Locker struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func NewLocker() *Locker { return &Locker{locks: map[string]*sync.Mutex{}} }

// Lock blocks until id is free, then returns an unlock function — call it
// (typically via defer) to release.
func (l *Locker) Lock(id string) (unlock func()) {
	l.mu.Lock()
	m, ok := l.locks[id]
	if !ok {
		m = &sync.Mutex{}
		l.locks[id] = m
	}
	l.mu.Unlock()
	m.Lock()
	return m.Unlock
}
