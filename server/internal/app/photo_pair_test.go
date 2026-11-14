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

func TestPhotoPairerJoinsReferenceTextWithFollowingPhoto(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	p := newPhotoPairerWithAfter(func() time.Time { return now }, func(_ time.Duration, _ func()) func() bool {
		return func() bool { return true }
	})
	var delivered int
	text := "где купить такую футболку?"
	p.holdText("+77710000000", text, func() { delivered++ })
	now = now.Add(7 * time.Second)
	caption, release, fresh := p.takeText("+77710000000")
	if !fresh || release == nil || caption != text {
		t.Fatalf("text pairing = caption %q, fresh %v, release %v", caption, fresh, release != nil)
	}
	// The following photo consumes the text as its caption, not as a separate
	// message to the dispatcher.
	if delivered != 0 {
		t.Fatalf("reference text dispatched before photo: %d", delivered)
	}
}

func TestPhotoPairerDeliversReferenceTextWhenPhotoDoesNotArrive(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	var after time.Duration
	var expire func()
	p := newPhotoPairerWithAfter(func() time.Time { return now }, func(d time.Duration, fn func()) func() bool {
		after, expire = d, fn
		return func() bool { return true }
	})
	var delivered int
	p.holdText("+77710000000", "что это?", func() { delivered++ })
	if after != textPhotoJoinWindow {
		t.Fatalf("text wait = %s, want %s", after, textPhotoJoinWindow)
	}
	expire()
	if delivered != 1 {
		t.Fatalf("reference text deliveries = %d, want 1", delivered)
	}
}

func TestPhotoReferenceTextRecognizesOnlyIndicators(t *testing.T) {
	for _, text := range []string{"доброе утро", "поставь напоминание на семь", "спасибо!"} {
		if photoReferenceText(text) {
			t.Fatalf("ordinary text %q must not wait for a photo", text)
		}
	}
	for _, text := range []string{"такую хочу", "где купить?", "что это?", "на фото вот этот"} {
		if !photoReferenceText(text) {
			t.Fatalf("photo reference %q must wait briefly", text)
		}
	}
}
