package app

import (
	"context"
	"strings"
	"sync"
	"time"
)

// ---------- dispatcher: one worker per contact ----------

type sender interface {
	Send(ctx context.Context, to, text string) error
	Typing(ctx context.Context, to string)
	OfferLocation(ctx context.Context, to string)
}

// typer is the part of sender needed to show "typing…" while something
// slow happens (the model thinking, a voice message being transcribed).
type typer interface {
	Typing(ctx context.Context, to string)
}

// showTyping shows "typing…" every few seconds until the returned func is
// called.
func showTyping(ctx context.Context, out typer, to string) func() {
	typingCtx, stop := context.WithCancel(ctx)
	go func() {
		for {
			out.Typing(typingCtx, to)
			select {
			case <-typingCtx.Done():
				return
			case <-time.After(4 * time.Second):
			}
		}
	}()
	return stop
}

type dispatcher struct {
	ctx    context.Context
	a      *app
	out    sender
	mu     sync.Mutex
	queues map[string]chan string
	wg     *sync.WaitGroup

	// offerLocation marks contacts who get the "📍" button after Ziz's next reply.
	offerLocation sync.Map
}

// dispatch queues a message for its sender's worker. replyTo is the address the
// channel expects; handle is the canonical id used for memory and history.
func (d *dispatcher) dispatch(replyTo, handle, text string) {
	d.mu.Lock()
	q, ok := d.queues[replyTo]
	if !ok {
		q = make(chan string, 32)
		d.queues[replyTo] = q
		d.wg.Add(1)
		go func() { defer d.wg.Done(); d.worker(replyTo, handle, q) }()
	}
	d.mu.Unlock()
	select {
	case q <- text:
	default:
		d.a.log.Warn("queue full, dropping message", "from", replyTo)
	}
}

// worker answers one contact in order. People often send several bubbles in a
// row ("привет" / "хочу в кино" / "завтра вечером"), so it waits a moment and
// answers them together.
func (d *dispatcher) worker(replyTo, handle string, q <-chan string) {
	const settle = 1500 * time.Millisecond
	for {
		var parts []string
		select {
		case <-d.ctx.Done():
			return
		case t := <-q:
			parts = append(parts, t)
		}
	collect:
		for {
			select {
			case t := <-q:
				parts = append(parts, t)
			case <-time.After(settle):
				break collect
			case <-d.ctx.Done():
				return
			}
		}

		stopTyping := showTyping(d.ctx, d.out, replyTo)
		replies, err := d.a.agent.Handle(d.ctx, handle, strings.Join(parts, "\n"))
		stopTyping()

		if err != nil {
			d.a.log.Error("agent", "from", handle, "err", err)
			replies = []string{"Секунду, у меня что-то подвисло 🙈 Напиши ещё раз чуть позже"}
		}
		for i, text := range replies {
			if i > 0 {
				time.Sleep(700 * time.Millisecond)
			}
			if err := d.out.Send(d.ctx, replyTo, text); err != nil {
				d.a.log.Error("send", "to", replyTo, "err", err)
				break
			}
		}
		// Offer the button only if Ziz still doesn't know the city after this reply.
		if _, offer := d.offerLocation.LoadAndDelete(replyTo); offer && d.a.store.User(handle, 0).City == 0 {
			time.Sleep(700 * time.Millisecond)
			d.out.OfferLocation(d.ctx, replyTo)
		}
	}
}
