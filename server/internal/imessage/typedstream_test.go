package imessage

import (
	"strings"
	"testing"
)

func archive(text string) []byte {
	b := []byte("\x04\x0bstreamtyped\x81\xe8\x03\x84\x01@\x84\x84\x84\x12NSAttributedString\x00\x84\x84\x08NSObject\x00\x85\x92\x84\x84\x84\x08NSString")
	b = append(b, 0x01, 0x94, 0x84, 0x01, 0x2b)
	n := len(text)
	switch {
	case n < 0x81:
		b = append(b, byte(n))
	default:
		b = append(b, 0x81, byte(n), byte(n>>8))
	}
	b = append(b, text...)
	return append(b, 0x86, 0x84, 0x02, 0x69, 0x49)
}

func TestDecodeAttributedBody(t *testing.T) {
	for _, want := range []string{
		"Хочу на Шымыр завтра вечером",
		"hi",
		strings.Repeat("длинное сообщение ", 20), // > 128 bytes → 0x81 length
	} {
		if got := decodeAttributedBody(archive(want)); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	if got := decodeAttributedBody([]byte("garbage")); got != "" {
		t.Errorf("garbage: got %q", got)
	}
	if got := decodeAttributedBody(append([]byte("NSString\x01\x94\x84\x01\x2b"), 0x40, 'a')); got != "" {
		t.Errorf("truncated: got %q", got)
	}
}

func TestAppleTime(t *testing.T) {
	ns := appleTime(784000000000000000) // nanoseconds
	s := appleTime(784000000)           // seconds
	if !ns.Equal(s) || ns.Year() != 2025 {
		t.Fatalf("appleTime mismatch: %v vs %v", ns, s)
	}
}
