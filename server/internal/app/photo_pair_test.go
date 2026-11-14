package app

import (
	"testing"
	"time"
)

func TestPhotoPairerJoinsFollowingTextInsideMinute(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	p := newPhotoPairerWithAfter(func() time.Time { return now }, func(_ time.Duration, _ func()) func() bool {
		return func() bool { return true }
	})
	var captions []string
	p.hold("+77710000000", func(caption string) { captions = append(captions, caption) })
	now = now.Add(59 * time.Second)
	paired, stale := p.take("+77710000000")
	if paired == nil || stale != nil {
		t.Fatalf("pairing = paired %v, stale %v", paired != nil, stale != nil)
	}
	paired("где купить такую футболку?")
	if len(captions) != 1 || captions[0] != "где купить такую футболку?" {
		t.Fatalf("captions = %#v", captions)
	}
}

func TestPhotoPairerDoesNotJoinTextAtMinuteBoundary(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	p := newPhotoPairerWithAfter(func() time.Time { return now }, func(_ time.Duration, _ func()) func() bool {
		return func() bool { return true }
	})
	var captions []string
	p.hold("+77710000000", func(caption string) { captions = append(captions, caption) })
	now = now.Add(photoTextJoinWindow)
	paired, stale := p.take("+77710000000")
	if paired != nil || stale == nil {
		t.Fatalf("pairing at boundary = paired %v, stale %v", paired != nil, stale != nil)
	}
	stale("")
	if len(captions) != 1 || captions[0] != "" {
		t.Fatalf("captions = %#v", captions)
	}
}
