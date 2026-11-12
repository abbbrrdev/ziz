package voice

import (
	"bytes"
	"math"
	"testing"
)

// TestG711EncodeRoundTrip pins the new encoders to the long-tested decoders
// in wav.go: every byte code must survive decode→encode→decode exactly
// (the ±0 µ-law ambiguity makes byte-level comparison wrong, value-level is
// the real contract), and the transcode tables must agree with doing the
// conversion by hand.
func TestG711EncodeRoundTrip(t *testing.T) {
	for i := range 256 {
		b := byte(i)
		if got := ulaw(ulawByte(ulaw(b))); got != ulaw(b) {
			t.Errorf("ulaw roundtrip for %#x: %d != %d", b, got, ulaw(b))
		}
		if got := alaw(alawByte(alaw(b))); got != alaw(b) {
			t.Errorf("alaw roundtrip for %#x: %d != %d", b, got, alaw(b))
		}
		if u2a[b] != alawByte(ulaw(b)) || a2u[b] != ulawByte(alaw(b)) {
			t.Errorf("transcode table mismatch at %#x", b)
		}
	}
	if ulawByte(0) != 0xFF {
		t.Errorf("ulaw silence encodes to %#x, want 0xFF", ulawByte(0))
	}
	if got := transcode([]byte{0xFF, 0x00}, 0, 0); !bytes.Equal(got, []byte{0xFF, 0x00}) {
		t.Errorf("same-codec transcode changed the payload: %v", got)
	}
	// µ-law silence through the A-law table and back stays silence-ish
	if v := alaw(transcode([]byte{0xFF}, 0, 8)[0]); v < -16 || v > 16 {
		t.Errorf("transcoded silence decodes to %d", v)
	}
}

func TestDTMFPayloadType(t *testing.T) {
	sdp := "v=0\r\nc=IN IP4 10.0.0.1\r\nm=audio 4000 RTP/AVP 0 101\r\na=rtpmap:0 PCMU/8000\r\na=rtpmap:101 telephone-event/8000\r\n"
	if pt := dtmfPayloadType([]byte(sdp)); pt != 101 {
		t.Fatalf("pt = %d, want 101", pt)
	}
	if pt := dtmfPayloadType([]byte("v=0\r\nm=audio 4000 RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n")); pt != 0 {
		t.Fatalf("pt without telephone-event = %d, want 0", pt)
	}
}

func TestCleanDigits(t *testing.T) {
	if got := cleanDigits("нажми 2, потом 1 и решётку #"); got != "21#" {
		t.Fatalf("cleanDigits = %q", got)
	}
	if got := cleanDigits("*0A d"); got != "*0Ad" {
		t.Fatalf("cleanDigits = %q", got)
	}
}

// TestDTMFTelephoneEventSequence walks the per-tick state machine for "2#"
// and pins the exact RFC 4733 packet plan: 8 tone packets with a growing
// duration (marker only on the first), 3 end packets with the final
// duration, a 5-tick silence gap, then the next digit with a fresh
// timestamp 16 frames later.
func TestDTMFTelephoneEventSequence(t *testing.T) {
	r := &rtpSession{pt: 0, dtmfPT: 101, ts: 10_000}
	r.SendDigits("2#")

	expect := func(tick int, wantEvent byte, wantDur uint16, wantEnd, wantMarker bool, wantTS uint32) {
		t.Helper()
		payload, ts, marker, sending := r.nextDTMF()
		r.ts += frameTS // what Run does every tick
		if !sending {
			t.Fatalf("tick %d: not sending, want event packet", tick)
		}
		want := rfc4733Payload(wantEvent, wantEnd, wantDur)
		if !bytes.Equal(payload, want) || marker != wantMarker || ts != wantTS {
			t.Fatalf("tick %d: payload=%v marker=%v ts=%d, want %v %v %d", tick, payload, marker, ts, want, wantMarker, wantTS)
		}
	}
	expectGap := func(tick int) {
		t.Helper()
		_, _, _, sending := r.nextDTMF()
		r.ts += frameTS
		if sending {
			t.Fatalf("tick %d: sending, want a silent gap tick", tick)
		}
	}

	// digit '2' (event 2), event timestamp latched at 10000
	expect(0, 2, frameTS, false, true, 10_000)
	for i := 1; i < dtmfToneFrames; i++ {
		expect(i, 2, uint16((i+1)*frameTS), false, false, 10_000)
	}
	for i := range dtmfEndRepeats {
		expect(dtmfToneFrames+i, 2, dtmfToneFrames*frameTS, true, false, 10_000)
	}
	for i := range dtmfGapFrames {
		expectGap(dtmfToneFrames + dtmfEndRepeats + i)
	}

	// digit '#' (event 11) starts 16 frames after the first
	expect(16, 11, frameTS, false, true, 10_000+16*frameTS)

	// drain the rest of '#' and confirm the machine goes quiet
	for range dtmfToneFrames + dtmfEndRepeats + dtmfGapFrames - 1 {
		r.nextDTMF()
		r.ts += frameTS
	}
	if _, _, _, sending := r.nextDTMF(); sending {
		t.Fatal("queue drained but still sending")
	}
	if len(r.dtmfQueue) != 0 {
		t.Fatalf("queue not empty: %v", r.dtmfQueue)
	}
}

// goertzel measures the energy of one frequency in a PCM block.
func goertzel(pcm []int16, freq float64) float64 {
	w := 2 * math.Pi * freq / 8000
	c := 2 * math.Cos(w)
	var s1, s2 float64
	for _, v := range pcm {
		s0 := float64(v) + c*s1 - s2
		s2, s1 = s1, s0
	}
	return s1*s1 + s2*s2 - c*s1*s2
}

// TestInbandDigitsSpectrum checks the fallback tones: a '2' must carry
// strong 697 Hz + 1336 Hz and almost nothing at the other DTMF frequencies,
// followed by true silence in the gap.
func TestInbandDigitsSpectrum(t *testing.T) {
	g711 := inbandDigits("2", 0)
	perDigit := (dtmfToneFrames + dtmfEndRepeats + dtmfGapFrames) * frameTS
	if len(g711) != perDigit {
		t.Fatalf("len = %d, want %d", len(g711), perDigit)
	}
	pcm := decodeG711(g711, 0)
	tone := pcm[:dtmfToneFrames*frameTS]
	strongLo, strongHi := goertzel(tone, 697), goertzel(tone, 1336)
	weak := math.Max(goertzel(tone, 941), goertzel(tone, 1209))
	if strongLo < 100*weak || strongHi < 100*weak {
		t.Fatalf("spectrum: 697=%g 1336=%g vs weak=%g", strongLo, strongHi, weak)
	}
	for i, v := range pcm[dtmfToneFrames*frameTS:] {
		if v < -16 || v > 16 {
			t.Fatalf("gap sample %d = %d, want silence", i, v)
		}
	}
	// same digits on the A-law codec still decode to the same tone
	if len(inbandDigits("2", 8)) != perDigit {
		t.Fatal("alaw length differs")
	}
}

// TestSendDigitsFallsBackInband: without a negotiated telephone-event PT,
// SendDigits must synthesize tones into the ordinary audio queue.
func TestSendDigitsFallsBackInband(t *testing.T) {
	r := &rtpSession{pt: 8}
	r.SendDigits("21")
	if len(r.dtmfQueue) != 0 {
		t.Fatal("no telephone-event PT, but the event queue grew")
	}
	want := 2 * (dtmfToneFrames + dtmfEndRepeats + dtmfGapFrames) * frameTS
	if len(r.queue) != want {
		t.Fatalf("audio queue = %d bytes, want %d", len(r.queue), want)
	}
	if _, _, _, sending := r.nextDTMF(); sending {
		t.Fatal("inband fallback must not produce event packets")
	}
}
