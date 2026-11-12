package voice

import (
	"math"
	"strconv"
	"strings"
)

// DTMF: pressing digits into a live call — how Ziz walks an IVR menu
// («нажмите 2 для связи с оператором»). Preferred form is RFC 4733
// telephone-event packets in the RTP stream (out-of-band, what every PBX
// expects); when the provider's SDP answer didn't negotiate telephone-event,
// the fallback is inband dual-tone audio in the G.711 stream itself.

const (
	// dtmfToneFrames/dtmfEndRepeats/dtmfGapFrames shape one digit at the RTP
	// session's 20 ms frame pace: 160 ms of tone, the RFC 4733 end packet
	// retransmitted 3× for loss resistance, then a 100 ms inter-digit gap.
	dtmfToneFrames = 8
	dtmfEndRepeats = 3
	dtmfGapFrames  = 5

	frameTS = 160 // RTP timestamp units (8 kHz samples) per 20 ms frame

	// dtmfVolume is the RFC 4733 volume field: the tone's power as -dBm0.
	dtmfVolume = 10
)

// dtmfEvent maps a dialable character to its RFC 4733 event code.
func dtmfEvent(r rune) (byte, bool) {
	switch {
	case r >= '0' && r <= '9':
		return byte(r - '0'), true
	case r == '*':
		return 10, true
	case r == '#':
		return 11, true
	case r >= 'A' && r <= 'D':
		return 12 + byte(r-'A'), true
	case r >= 'a' && r <= 'd':
		return 12 + byte(r-'a'), true
	default:
		return 0, false
	}
}

// cleanDigits keeps only the dialable characters of s, so "2, потом 1" from
// the model still presses "21".
func cleanDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if _, ok := dtmfEvent(r); ok {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// dtmfPayloadType finds the telephone-event payload type the other side
// accepted in its SDP (a=rtpmap:<pt> telephone-event/8000). 0 means it
// wasn't negotiated — the caller falls back to inband tones.
func dtmfPayloadType(body []byte) int {
	for _, line := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		rest, ok := strings.CutPrefix(line, "a=rtpmap:")
		if !ok {
			continue
		}
		ptStr, codec, ok := strings.Cut(strings.TrimSpace(rest), " ")
		if !ok || !strings.HasPrefix(strings.ToLower(codec), "telephone-event/") {
			continue
		}
		if pt, err := strconv.Atoi(ptStr); err == nil && pt >= 96 && pt <= 127 {
			return pt
		}
	}
	return 0
}

// rfc4733Payload builds the 4-byte telephone-event payload: event code, the
// E (end) bit with volume, and the running duration in timestamp units.
func rfc4733Payload(event byte, end bool, duration uint16) []byte {
	b2 := byte(dtmfVolume)
	if end {
		b2 |= 0x80
	}
	return []byte{event, b2, byte(duration >> 8), byte(duration)}
}

// ---------- inband fallback: dual-tone audio in the G.711 stream ----------

// dtmfFreqs is the DTMF keypad: each event code's low and high frequency.
var dtmfFreqs = [16][2]float64{
	{941, 1336}, // 0
	{697, 1209}, {697, 1336}, {697, 1477}, // 1 2 3
	{770, 1209}, {770, 1336}, {770, 1477}, // 4 5 6
	{852, 1209}, {852, 1336}, {852, 1477}, // 7 8 9
	{941, 1209}, {941, 1477}, // * #
	{697, 1633}, {770, 1633}, {852, 1633}, {941, 1633}, // A B C D
}

// inbandDigits synthesizes digits as dual-tone G.711 audio (160 ms tone +
// 100 ms silence each) for providers that didn't negotiate telephone-event.
func inbandDigits(digits string, pt int) []byte {
	const (
		rate      = 8000
		toneLen   = dtmfToneFrames * frameTS            // samples of tone per digit
		gapLen    = (dtmfEndRepeats + dtmfGapFrames) * frameTS // same total length as the RFC 4733 plan
		amplitude = 8000                                // per tone; two tones stay well under clipping
	)
	var pcm []int16
	for _, r := range digits {
		ev, ok := dtmfEvent(r)
		if !ok {
			continue
		}
		lo, hi := dtmfFreqs[ev][0], dtmfFreqs[ev][1]
		for i := range toneLen {
			t := float64(i) / rate
			v := amplitude*math.Sin(2*math.Pi*lo*t) + amplitude*math.Sin(2*math.Pi*hi*t)
			pcm = append(pcm, int16(v))
		}
		pcm = append(pcm, make([]int16, gapLen)...)
	}
	return encodeG711(pcm, pt)
}
