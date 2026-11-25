package app

import (
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
)

// TestExplicitForwardText covers the marker channels without a native
// forward flag (iMessage, the mobile app) rely on: a person typing "Fwd:"
// or "Переслано:" in front of pasted content, the same way a forwarded
// email or chat message already looks in the wild. Ordinary text —
// including a plain "да"/"нет" confirming a prior proposal — must never be
// mistaken for one.
func TestExplicitForwardText(t *testing.T) {
	cases := []struct {
		name    string
		text    string
		wantOK  bool
		wantGot string
	}{
		{"fwd colon", "Fwd: го в кино в субботу?", true, "го в кино в субботу?"},
		{"fw short", "fw: созвонимся завтра в 15:00", true, "созвонимся завтра в 15:00"},
		{"russian marker", "Переслано: не забудь про ДР у Асель 14 марта", true, "не забудь про ДР у Асель 14 марта"},
		{"pересылаю marker, mixed case", "ПересылаЮ:   встреча в офисе в среду", true, "встреча в офисе в среду"},
		{"leading whitespace before marker", "   Fwd: текст", true, "текст"},
		{"ordinary text", "привет, как дела", false, ""},
		{"ordinary text mentioning forward", "перешли это маме, пожалуйста", false, ""},
		{"marker with nothing after it", "Fwd:", false, ""},
		{"marker with only whitespace after it", "Fwd:   ", false, ""},
		{"plain yes", "да", false, ""},
		{"plain no", "нет", false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := explicitForwardText(c.text)
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v", ok, c.wantOK)
			}
			if ok && got != c.wantGot {
				t.Fatalf("content = %q, want %q", got, c.wantGot)
			}
		})
	}
}

// TestIncomingForwardedWrapsNoteForTheModel exercises the native-flag path
// (what Telegram and WhatsApp call directly once they see the protocol's
// own forward signal) end to end: the agent must receive the bracketed
// ForwardedNote, not the raw text, so it treats the content as something to
// understand rather than a direct instruction.
func TestIncomingForwardedWrapsNoteForTheModel(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Похоже, приглашение в кино — сходить вместе?")
	d.forwardSettle = 50 * time.Millisecond // keep the test fast — see TestForwardBatch* for the real window
	text := "го в Дюну в субботу в 19:00, го?"

	a.incomingForwarded(d, router{}, "tg:1", text)

	got := waitForSent(t, sender, 1)
	if got[0] != "tg:1|Похоже, приглашение в кино — сходить вместе?" {
		t.Fatalf("sent = %v", got)
	}
	prompt := llm.lastPrompt()
	if prompt != agent.ForwardedNote(text) {
		t.Fatalf("prompt should be exactly the wrapped forward note:\ngot:  %q\nwant: %q", prompt, agent.ForwardedNote(text))
	}
}

// TestIncomingForwardedEmptyTextNeverReachesTheAgent models a forwarded
// attachment with no caption (a photo or voice note forwarded with nothing
// typed) — there is no text to interpret, so nothing should be queued at
// all. Telegram/WhatsApp never call incomingForwarded for such a message in
// the first place (their own attachment handling runs instead), but the
// guard still matters: an explicit marker with an empty remainder
// ("Fwd:" alone) must not fall through here either.
func TestIncomingForwardedEmptyTextNeverReachesTheAgent(t *testing.T) {
	a, d, sender, _ := newVoiceTestApp(t, nil, "ignored")

	a.incomingForwarded(d, router{}, "tg:1", "   ")

	if _, ok := d.queues["tg:1"]; ok {
		t.Fatal("an empty forwarded text must never reach the dispatcher")
	}
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("nothing should have been sent, got %v", got)
	}
}

// TestIncomingForwardedRespectsAllowList mirrors
// TestIncomingVoiceNotAllowed: a forward from someone outside the allow-list
// must be dropped exactly like any other incoming message, not treated as a
// side channel around access control.
func TestIncomingForwardedRespectsAllowList(t *testing.T) {
	a, d, _, _ := newVoiceTestApp(t, nil, "ignored")
	a.cfg.AllowedHandles = map[string]bool{"+77010000000": true} // "tg:1" is not on it

	a.incomingForwarded(d, router{}, "tg:1", "го в кино?")

	if _, ok := d.queues["tg:1"]; ok {
		t.Fatal("a disallowed sender's forward must never reach the dispatcher")
	}
}

// TestProcessIncomingTextRoutesExplicitForwardMarker checks the channel-
// agnostic path (iMessage, and any other channel with no native forward
// flag) that processIncomingText itself detects: a leading "Fwd:"/
// "Переслано:" switches the message into the forwarded flow, while an
// ordinary message — even an ambiguous one with no clear action — goes
// through completely unwrapped, exactly as it always has.
func TestProcessIncomingTextRoutesExplicitForwardMarker(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Понял, передам дальше")
	d.forwardSettle = 50 * time.Millisecond
	forwardedBody := "может, созвонимся на этой неделе?"

	a.processIncomingText(d, router{}, "tg:1", "Fwd: "+forwardedBody)

	waitForSent(t, sender, 1)
	if prompt := llm.lastPrompt(); prompt != agent.ForwardedNote(forwardedBody) {
		t.Fatalf("explicit marker must route through the forwarded note:\ngot:  %q\nwant: %q", prompt, agent.ForwardedNote(forwardedBody))
	}
}

// TestProcessIncomingTextOrdinaryMessageUnaffected is the regression guard
// for the whole feature: a normal message, including one with no
// obviously understandable intent, must reach the model exactly as typed —
// forward handling must never fire on ordinary chat.
func TestProcessIncomingTextOrdinaryMessageUnaffected(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Уточни, пожалуйста, что имеешь в виду?")
	ambiguous := "ну такое, в общем сам понимаешь" // no clear action — plain chat, not a forward

	a.processIncomingText(d, router{}, "tg:1", ambiguous)

	waitForSent(t, sender, 1)
	if prompt := llm.lastPrompt(); prompt != ambiguous {
		t.Fatalf("an ordinary message must reach the model unwrapped, got %q", prompt)
	}
}

// TestProcessIncomingTextConfirmationNotTreatedAsForward documents that a
// bare "да"/"нет" confirming a prior proposal (the normal confirmation flow
// — ask_choice confirmation, a pending booking, …) is never rerouted
// through forward handling, regardless of what was discussed just before.
func TestProcessIncomingTextConfirmationNotTreatedAsForward(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Готово!")

	a.processIncomingText(d, router{}, "tg:1", "да")
	waitForSent(t, sender, 1)
	if prompt := llm.lastPrompt(); prompt != "да" || strings.Contains(prompt, "переслали") {
		t.Fatalf("a plain confirmation must reach the model as-is, got %q", prompt)
	}
}

// TestForwardBatchMergesConsecutiveForwardsIntoOneReply is the task-49
// follow-up: forwarding several messages at once (Telegram's "forward" on a
// multi-select, or a quick run of "Fwd:" pastes) must read as ONE note and
// get exactly one reply — not the "don't act on this" instruction repeated
// once per message, and not one reply per forward.
func TestForwardBatchMergesConsecutiveForwardsIntoOneReply(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Похоже, три приглашения — все на субботу?")
	d.forwardSettle = 150 * time.Millisecond // short window so the test stays fast, see defaultForwardSettle for production

	texts := []string{"го в кино в субботу?", "а может на боулинг?", "или просто погуляем"}
	for i, text := range texts {
		a.incomingForwarded(d, router{}, "tg:1", text)
		if i < len(texts)-1 {
			time.Sleep(30 * time.Millisecond) // well within forwardSettle — must land in the same batch
		}
	}

	waitForSent(t, sender, 1)
	wantPrompt := agent.ForwardedNote(strings.Join(texts, "\n---\n"))
	if prompt := llm.lastPrompt(); prompt != wantPrompt {
		t.Fatalf("three forwards must collapse into one note:\ngot:  %q\nwant: %q", prompt, wantPrompt)
	}
	if len(llm.reqs) != 1 {
		t.Fatalf("three forwards must trigger exactly one agent call, got %d", len(llm.reqs))
	}

	// Nothing extra should trickle in after — one reply, not three.
	time.Sleep(300 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 1 {
		t.Fatalf("exactly one reply expected for the whole batch, got %v", got)
	}
}

// TestForwardThenImmediateCommentMergesIntoOneReply covers the other half
// of the same requirement: a forward immediately followed by the person's
// own comment ("вот, что скажешь?") must also land in one batch and get one
// reply — the comment is not itself a forward, but it arrives inside the
// same (extended) window a forwarded batch opens.
func TestForwardThenImmediateCommentMergesIntoOneReply(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "Похоже на приглашение — сходим?")
	d.forwardSettle = 150 * time.Millisecond
	forwardedText := "го в Дюну в субботу в 19:00?"
	comment := "вот, что скажешь?"

	a.incomingForwarded(d, router{}, "tg:1", forwardedText)
	time.Sleep(30 * time.Millisecond) // well within forwardSettle
	a.processIncomingText(d, router{}, "tg:1", comment)

	waitForSent(t, sender, 1)
	wantPrompt := agent.ForwardedNote(forwardedText) + "\n" + comment
	if prompt := llm.lastPrompt(); prompt != wantPrompt {
		t.Fatalf("forward + immediate comment must merge into one note:\ngot:  %q\nwant: %q", prompt, wantPrompt)
	}
	if len(llm.reqs) != 1 {
		t.Fatalf("forward + comment must trigger exactly one agent call, got %d", len(llm.reqs))
	}
}

// TestForwardBatchDoesNotMergeAcrossTheWindow checks the other edge: two
// forwards far enough apart are two separate turns — the batching above
// must not silently swallow a second, unrelated forward into stale context.
func TestForwardBatchDoesNotMergeAcrossTheWindow(t *testing.T) {
	a, d, sender, llm := newVoiceTestApp(t, nil, "ок")
	d.forwardSettle = 80 * time.Millisecond

	a.incomingForwarded(d, router{}, "tg:1", "первое приглашение")
	waitForSent(t, sender, 1)

	time.Sleep(200 * time.Millisecond) // well past forwardSettle — the batch above must have already closed
	a.incomingForwarded(d, router{}, "tg:1", "второе, отдельное приглашение")
	waitForSent(t, sender, 2)

	if len(llm.reqs) != 2 {
		t.Fatalf("two forwards far apart must trigger two separate agent calls, got %d", len(llm.reqs))
	}
	if prompt := llm.lastPrompt(); prompt != agent.ForwardedNote("второе, отдельное приглашение") {
		t.Fatalf("the second, later forward must not carry the first one along:\ngot: %q", prompt)
	}
}
