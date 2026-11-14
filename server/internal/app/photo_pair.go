package app

import (
	"sync"
	"time"
)

const photoTextJoinWindow = time.Minute

// photoPairer holds a bare personal photo for one minute so messengers that
// transmit media and its following sentence separately still make one vision
// request. It is channel-neutral: Telegram, iMessage and plugins enter the
// same app ingress.
type photoPairer struct {
	mu      sync.Mutex
	now     func() time.Time
	after   func(time.Duration, func()) func() bool
	pending map[string]pendingPhotoPair
	nextID  uint64
}

type pendingPhotoPair struct {
	id      uint64
	expires time.Time
	deliver func(string)
	stop    func() bool
}

func newPhotoPairer(now func() time.Time) *photoPairer {
	return newPhotoPairerWithAfter(now, func(after time.Duration, fn func()) func() bool {
		return time.AfterFunc(after, fn).Stop
	})
}

func newPhotoPairerWithAfter(now func() time.Time, after func(time.Duration, func()) func() bool) *photoPairer {
	return &photoPairer{now: now, after: after, pending: make(map[string]pendingPhotoPair)}
}

// hold replaces an older bare photo from the same sender. The returned
// callback, if any, must be delivered without text before the new photo waits.
func (p *photoPairer) hold(owner string, deliver func(string)) (previous func(string)) {
	p.mu.Lock()
	old, found := p.pending[owner]
	if found {
		delete(p.pending, owner)
	}
	p.nextID++
	entry := pendingPhotoPair{id: p.nextID, expires: p.now().Add(photoTextJoinWindow), deliver: deliver}
	p.pending[owner] = entry
	p.mu.Unlock()
	if found && old.stop != nil {
		old.stop()
	}

	stop := p.after(photoTextJoinWindow, func() { p.expire(owner, entry.id) })
	p.mu.Lock()
	if current, ok := p.pending[owner]; ok && current.id == entry.id {
		current.stop = stop
		p.pending[owner] = current
	} else {
		stop()
	}
	p.mu.Unlock()
	if found {
		return old.deliver
	}
	return nil
}

// take returns a paired delivery while still inside the 60-second window. A
// stale delivery is returned separately so the caller can first process the
// old photo on its own, then continue with the new text as a normal message.
func (p *photoPairer) take(owner string) (paired, stale func(string)) {
	p.mu.Lock()
	entry, ok := p.pending[owner]
	if ok {
		delete(p.pending, owner)
	}
	p.mu.Unlock()
	if !ok {
		return nil, nil
	}
	if entry.stop != nil {
		entry.stop()
	}
	if p.now().Before(entry.expires) {
		return entry.deliver, nil
	}
	return nil, entry.deliver
}

func (p *photoPairer) expire(owner string, id uint64) {
	p.mu.Lock()
	entry, ok := p.pending[owner]
	if ok && entry.id == id {
		delete(p.pending, owner)
	}
	p.mu.Unlock()
	if ok && entry.id == id {
		entry.deliver("")
	}
}
