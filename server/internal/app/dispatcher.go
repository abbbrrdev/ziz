package app

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/usage"
)

// ---------- dispatcher: one worker per contact ----------

type sender interface {
	Send(ctx context.Context, to, text string) error
	Typing(ctx context.Context, to string)
	// OfferLocation shows a one-tap "share location" button, where the
	// channel supports it. text/button are already resolved to the
	// person's language (internal/i18n) — the sender itself (router) has
	// no access to store.User.Lang, only to transport clients.
	OfferLocation(ctx context.Context, to, text, button string)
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
// forwarded marks text as a raw forwarded message body, not yet wrapped in
// agent.ForwardedNote — see dispatchForwarded and buildUserText: several
// forwards collected in the same batch (a Telegram "forward several
// messages" action, a quick run of "Fwd:" pastes) get wrapped together into
// ONE note instead of repeating the instruction once per message.
type dispatchMsg struct {
	text       string
	fromPerson bool
	forwarded  bool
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

	// settle/forwardSettle override the worker's collect windows below —
	// zero (the production default, set only by dispatcher_test.go/forward_test.go)
	// falls back to defaultSettle/defaultForwardSettle.
	settle        time.Duration
	forwardSettle time.Duration
}

const (
	// defaultSettle is how long the worker waits after the last queued
	// message before answering — long enough to catch someone's next bubble
	// ("привет" / "хочу в кино" / "завтра вечером"), short enough not to
	// stall an ordinary single message.
	defaultSettle = 1500 * time.Millisecond
	// defaultForwardSettle is the longer window used once a batch contains a
	// forwarded message: forwarding several messages at once (Telegram's
	// "forward" action on a multi-select, or several "Fwd:" pastes in a
	// row) or forwarding one and immediately typing a comment ("вот, что
	// скажешь?") both need more slack than ordinary typing does.
	defaultForwardSettle = 3 * time.Second
)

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

// dispatchForwarded queues a forwarded message's RAW text (not yet wrapped
// in agent.ForwardedNote) — see dispatchMsg.forwarded and buildUserText.
// Like dispatchSystem, it is never journaled as the owner's own message.
func (d *dispatcher) dispatchForwarded(replyTo, handle, text string) {
	d.enqueue(replyTo, handle, dispatchMsg{text: text, forwarded: true})
}

func (d *dispatcher) settleWindow(anyForwarded bool) time.Duration {
	if anyForwarded {
		if d.forwardSettle > 0 {
			return d.forwardSettle
		}
		return defaultForwardSettle
	}
	if d.settle > 0 {
		return d.settle
	}
	return defaultSettle
}

// buildUserText turns one worker batch into the text the agent sees. Plain
// messages join with "\n", same as always; forwarded ones are collected
// separately and collapsed into a single agent.ForwardedNote wrapping every
// forwarded text in the batch (joined by "\n---\n"), so a run of forwards —
// or a forward immediately followed by the person's own comment — reads as
// one coherent note instead of the "don't act on this" instruction repeating
// once per forwarded message.
func buildUserText(msgs []dispatchMsg) (text string, fromPerson bool) {
	fromPerson = true
	var forwarded, parts []string
	for _, m := range msgs {
		fromPerson = fromPerson && m.fromPerson
		if m.forwarded {
			forwarded = append(forwarded, m.text)
			continue
		}
		parts = append(parts, m.text)
	}
	if len(forwarded) > 0 {
		parts = append([]string{agent.ForwardedNote(strings.Join(forwarded, "\n---\n"))}, parts...)
	}
	return strings.Join(parts, "\n"), fromPerson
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
	for {
		var msgs []dispatchMsg
		anyForwarded := false
		select {
		case <-d.ctx.Done():
			return
		case m := <-q:
			msgs = append(msgs, m)
			anyForwarded = m.forwarded
		}
	collect:
		for {
			select {
			case m := <-q:
				msgs = append(msgs, m)
				anyForwarded = anyForwarded || m.forwarded
			case <-time.After(d.settleWindow(anyForwarded)):
				break collect
			case <-d.ctx.Done():
				return
			}
		}

		stopTyping := showTyping(d.ctx, d.out, replyTo)
		chatCtx := usage.With(d.ctx, handle, usage.FeatureChat)
		userText, fromPerson := buildUserText(msgs)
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
			lang := d.a.userLang(handle)
			d.out.OfferLocation(d.ctx, replyTo, i18n.T(lang, "router.offer_location_text"), i18n.T(lang, "router.offer_location_button"))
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
