package app

import (
	"sync"
	"time"
)

const (
	photoTextJoinWindow = time.Minute
	textPhotoJoinWindow = 8 * time.Second
)

// photoPairer holds a bare personal photo for one minute so messengers that
// transmit media and its following sentence separately still make one vision
// request. It is channel-neutral: Telegram, iMessage and plugins enter the
// same app ingress.
type photoPairer struct {
	mu      sync.Mutex
	now     func() time.Time
	after   func(time.Duration, func()) func() bool
	pending map[string]pendingPhotoPair
	texts   map[string]pendingTextPair
	nextID  uint64
}

type pendingPhotoPair struct {
	id      uint64
	expires time.Time
	deliver func(string)
	stop    func() bool
}

type pendingTextPair struct {
	id      uint64
	text    string
	expires time.Time
	deliver func()
	stop    func() bool
}

func newPhotoPairer(now func() time.Time) *photoPairer {
	return newPhotoPairerWithAfter(now, func(after time.Duration, fn func()) func() bool {
		return time.AfterFunc(after, fn).Stop
	})
}

func newPhotoPairerWithAfter(now func() time.Time, after func(time.Duration, func()) func() bool) *photoPairer {
	return &photoPairer{now: now, after: after, pending: make(map[string]pendingPhotoPair), texts: make(map[string]pendingTextPair)}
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

// holdText waits only for a phrase that explicitly points at a photo. Its
// callback runs after eight seconds when no photo arrives, so ordinary text is
// never held and a missed photo does not lose the request.
func (p *photoPairer) holdText(owner, text string, deliver func()) (previous func()) {
	p.mu.Lock()
	old, found := p.texts[owner]
	if found {
		delete(p.texts, owner)
	}
	p.nextID++
	entry := pendingTextPair{id: p.nextID, text: text, expires: p.now().Add(textPhotoJoinWindow), deliver: deliver}
	p.texts[owner] = entry
	p.mu.Unlock()
	if found && old.stop != nil {
		old.stop()
	}

	stop := p.after(textPhotoJoinWindow, func() { p.expireText(owner, entry.id) })
	p.mu.Lock()
	if current, ok := p.texts[owner]; ok && current.id == entry.id {
		current.stop = stop
		p.texts[owner] = current
	} else {
		stop()
	}
	p.mu.Unlock()
	if found {
		return old.deliver
	}
	return nil
}

// takeText removes a waiting reference phrase. fresh is true only while the
// short join window remains open; deliver always processes that text normally.
func (p *photoPairer) takeText(owner string) (text string, deliver func(), fresh bool) {
	p.mu.Lock()
	entry, ok := p.texts[owner]
	if ok {
		delete(p.texts, owner)
	}
	p.mu.Unlock()
	if !ok {
		return "", nil, false
	}
	if entry.stop != nil {
		entry.stop()
	}
	return entry.text, entry.deliver, p.now().Before(entry.expires)
}

func (p *photoPairer) expireText(owner string, id uint64) {
	p.mu.Lock()
	entry, ok := p.texts[owner]
	if ok && entry.id == id {
		delete(p.texts, owner)
	}
	p.mu.Unlock()
	if ok && entry.id == id {
		entry.deliver()
	}
}

// Forget discards the short-lived photo/text join buffers for one person.
func (p *photoPairer) Forget(owner string) {
	p.mu.Lock()
	photo, hasPhoto := p.pending[owner]
	text, hasText := p.texts[owner]
	delete(p.pending, owner)
	delete(p.texts, owner)
	p.mu.Unlock()
	if hasPhoto && photo.stop != nil {
		photo.stop()
	}
	if hasText && text.stop != nil {
		text.stop()
	}
}
