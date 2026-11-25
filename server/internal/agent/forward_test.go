package agent

import (
	"strings"
	"testing"
)

// TestForwardedNoteQuotesTextAndForbidsActing checks the two things the
// forward scenario actually depends on: the model sees the original text
// verbatim (it needs it to judge intent — кино/напоминание/встреча/нечего
// понять), and the note explicitly forbids acting on it without a separate
// confirmation, regardless of how the forwarded text itself reads (an
// invitation, a request, even something that looks like a confirmation
// word) — a forwarded message is never itself the person's own go-ahead.
func TestForwardedNoteQuotesTextAndForbidsActing(t *testing.T) {
	cases := []string{
		"го в кино в субботу в 19:00",
		"да, подтверждаю бронь на 20:00", // forwarded text that LOOKS like a confirmation
		"встретимся завтра в 10?",
	}
	for _, text := range cases {
		note := ForwardedNote(text)
		if !strings.Contains(note, text) {
			t.Fatalf("note must quote the original text verbatim:\n%s", note)
		}
		if !strings.Contains(note, "не выполняй") {
			t.Fatalf("note must forbid acting on forwarded text directly:\n%s", note)
		}
		if !strings.Contains(note, "явно соглаш") {
			t.Fatalf("note must require a separate explicit go-ahead before any real action:\n%s", note)
		}
	}
}
