package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/usage"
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

// dispatchMsg is one queued item: text the person actually sent (fromPerson),
// or a bracketed system note synthesized to drive the agent (a business's
// WhatsApp reply, a finished call, a connected Google account, …) that must
// never be mirrored into the mobile journal as if the owner wrote it.
type dispatchMsg struct {
	text       string
	fromPerson bool
}

type dispatcher struct {
	ctx    context.Context
	a      *app
	out    sender
	mu     sync.Mutex
	queues map[string]chan dispatchMsg
	wg     *sync.WaitGroup

	// offerLocation marks contacts who get the "📍" button after Ziz's next reply.
	offerLocation sync.Map
	voiceNext     sync.Map // replies prompted by an incoming voice note default to voice
}

// dispatch queues a message for its sender's worker. replyTo is the address the
// channel expects; handle is the canonical id used for memory and history.
// text is what the person themselves actually sent.
func (d *dispatcher) dispatch(replyTo, handle, text string) {
	d.enqueue(replyTo, handle, dispatchMsg{text: text, fromPerson: true})
}

// dispatchSystem queues a bracketed system note — not something the person
// said, but synthesized to tell the agent about an event (see dispatchMsg).
// It is never journaled as the owner's own mobile message.
func (d *dispatcher) dispatchSystem(replyTo, handle, text string) {
	d.enqueue(replyTo, handle, dispatchMsg{text: text})
}

func (d *dispatcher) enqueue(replyTo, handle string, msg dispatchMsg) {
	d.mu.Lock()
	q, ok := d.queues[replyTo]
	if !ok {
		q = make(chan dispatchMsg, 32)
		d.queues[replyTo] = q
		d.wg.Add(1)
		go func() { defer d.wg.Done(); d.worker(replyTo, handle, q) }()
	}
	d.mu.Unlock()
	select {
	case q <- msg:
	default:
		d.a.log.Warn("queue full, dropping message", "from", replyTo)
	}
}

// worker answers one contact in order. People often send several bubbles in a
// row ("привет" / "хочу в кино" / "завтра вечером"), so it waits a moment and
// answers them together.
func (d *dispatcher) worker(replyTo, handle string, q <-chan dispatchMsg) {
	const settle = 1500 * time.Millisecond
	for {
		var parts []string
		fromPerson := true
		select {
		case <-d.ctx.Done():
			return
		case m := <-q:
			parts = append(parts, m.text)
			fromPerson = m.fromPerson
		}
	collect:
		for {
			select {
			case m := <-q:
				parts = append(parts, m.text)
				fromPerson = fromPerson && m.fromPerson
			case <-time.After(settle):
				break collect
			case <-d.ctx.Done():
				return
			}
		}

		stopTyping := showTyping(d.ctx, d.out, replyTo)
		chatCtx := usage.With(d.ctx, handle, usage.FeatureChat)
		userText := strings.Join(parts, "\n")
		replies, err := d.a.agent.Handle(chatCtx, handle, userText)
		stopTyping()
		if d.a.mobile != nil && fromPerson {
			_ = d.a.mobile.journal.Append(handle, mobileapi.JournalEntry{Role: "user", Channel: "messenger", Text: userText, At: d.a.now()})
		}

		if err != nil {
			d.a.log.Error("agent", "from", handle, "err", err)
			replies = []string{"Секунду, у меня что-то подвисло 🙈 Напиши ещё раз чуть позже"}
		}
		voiceNext, _ := d.voiceNext.LoadAndDelete(handle)
		wantVoice, speed := d.voiceSettings(handle, voiceNext == true)
		for i, text := range replies {
			if i > 0 {
				time.Sleep(700 * time.Millisecond)
			}
			if wantVoice && d.a.cfg != nil && d.a.cfg.TTS && d.a.tts != nil {
				if audioOut, ok := d.out.(interface {
					SendAudio(context.Context, string, []byte) error
				}); ok {
					voiceText := voiceReplyText(text)
					audio, err := d.a.tts.Synthesize(d.ctx, voiceText, speed)
					if err != nil {
						d.a.log.Warn("tts failed", "chars", len([]rune(voiceText)), "error", true)
					} else {
						d.a.recordUsage(usage.With(d.ctx, handle, usage.FeatureTTS), usage.Event{Provider: "openai", Model: "tts-1", Requests: 1, TTSCharacters: int64(len([]rune(voiceText)))})
						if err := audioOut.SendAudio(d.ctx, replyTo, audio); err != nil {
							d.a.log.Warn("send voice failed", "bytes", len(audio), "error", true)
						} else {
							d.a.log.Info("tts sent", "chars", len([]rune(voiceText)), "bytes", len(audio))
						}
					}
				}
			}
			if err := d.out.Send(d.ctx, replyTo, text); err != nil {
				d.a.log.Error("send", "to", replyTo, "err", err)
				break
			}
			if d.a.mobile != nil {
				_ = d.a.mobile.journal.Append(handle, mobileapi.JournalEntry{Role: "assistant", Channel: "messenger", Text: text, At: d.a.now()})
			}
		}
		// Offer the button only if Ziz still doesn't know the city after this reply.
		if _, offer := d.offerLocation.LoadAndDelete(replyTo); offer && d.a.store.User(handle, 0).City == 0 {
			time.Sleep(700 * time.Millisecond)
			d.out.OfferLocation(d.ctx, replyTo)
		}
	}
}

func (d *dispatcher) voiceSettings(handle string, incomingVoice bool) (enabled bool, speed float64) {
	user := d.a.store.User(handle, 0)
	speed = 1
	if d.a.cfg != nil && d.a.cfg.TTSSpeed > 0 {
		speed = d.a.cfg.TTSSpeed
	}
	elderMode := false
	if d.a.elders != nil {
		if e, ok := d.a.elders.FindByPhone(handle); ok && e.ConsentHelp {
			elderMode = true
		}
	}
	switch user.VoiceReplies {
	case "on":
		enabled = true
	case "off":
		enabled = false
	default:
		enabled = incomingVoice || elderMode
	}
	if elderMode {
		speed *= 0.8
		if speed < 0.25 {
			speed = 0.25
		}
	}
	return enabled, speed
}
