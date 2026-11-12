package voice

import "testing"

// loudFrame / quietFrame are synthetic 20 ms G.711 µ-law frames: a square
// wave of the given amplitude (RMS == amplitude), or near-silence.
func toneFrame(amplitude int16) []byte {
	pcm := make([]int16, frameBytes)
	for i := range pcm {
		if i%8 < 4 {
			pcm[i] = amplitude
		} else {
			pcm[i] = -amplitude
		}
	}
	return encodeG711(pcm, 0)
}

func silentFrame() []byte { return toneFrame(0) }

func feedN(g *holdGate, frame []byte, n int) (forwarded int) {
	for range n {
		if g.feed(frame, 0) {
			forwarded++
		}
	}
	return forwarded
}

// TestHoldGateMutesContinuousMusicAndWakesPeriodically: the IVR-menu grace
// window always reaches the model; sustained continuous sound after it gets
// muted; the periodic timer wakes the model for another look.
func TestHoldGateMutesContinuousMusicAndWakesPeriodically(t *testing.T) {
	g := &holdGate{}
	music := toneFrame(4000)

	// the whole grace window is forwarded; sound continuous since the start
	// of the call mutes the moment the grace window ends
	if got := feedN(g, music, gateGraceFrames); got != gateGraceFrames {
		t.Fatalf("forwarded %d frames, want the whole %d-frame grace window", got, gateGraceFrames)
	}
	if g.feed(music, 0) || !g.muted {
		t.Fatal("continuous music past the grace window must mute")
	}
	// while muted, nothing is forwarded until the periodic wake
	if got := feedN(g, music, gateWakeEveryFrames-1); got != 0 {
		t.Fatalf("forwarded %d frames while muted on steady music", got)
	}
	if !g.feed(music, 0) {
		t.Fatal("the periodic wake must forward again")
	}
	// still continuous → mutes again after another continuous stretch
	feedN(g, music, gateMuteAfterFrames)
	if !g.muted {
		t.Fatal("still continuous music must re-mute after the periodic sample")
	}
}

// TestHoldGateWakesWhenMusicStops: 600 ms of silence while muted means the
// music ended — maybe an operator — so the model must hear what comes next.
func TestHoldGateWakesWhenMusicStops(t *testing.T) {
	g := &holdGate{}
	music := toneFrame(4000)
	feedN(g, music, gateGraceFrames+gateMuteAfterFrames)
	if !g.muted {
		t.Fatal("precondition: muted on music")
	}
	feedN(g, silentFrame(), gateSilentWakeFrames)
	if g.muted {
		t.Fatal("silence after music must wake the gate")
	}
	// the operator's voice right after is forwarded
	if !g.feed(toneFrame(5000), 0) {
		t.Fatal("speech after the wake must be forwarded")
	}
}

// TestHoldGateWakesOnLoudnessJump: quiet background music, then something
// much louder (a voice, a beep) — wake even though there was no silence.
func TestHoldGateWakesOnLoudnessJump(t *testing.T) {
	g := &holdGate{}
	quiet := toneFrame(1200)
	feedN(g, quiet, gateGraceFrames+gateMuteAfterFrames)
	if !g.muted {
		t.Fatal("precondition: muted on quiet music")
	}
	feedN(g, quiet, gateJumpGuardFrames+1) // let the baseline settle
	if !g.feed(toneFrame(8000), 0) {
		t.Fatal("a much louder sound must wake the gate")
	}
}

// TestHoldGateNeverMutesSpeech: speech breathes — bursts of sound with
// pauses — so the continuous-sound counter never reaches the mute threshold.
func TestHoldGateNeverMutesSpeech(t *testing.T) {
	g := &holdGate{}
	voice, pause := toneFrame(5000), silentFrame()
	// 3 s of speech, 400 ms pause, repeated well past the grace window
	for range 40 {
		feedN(g, voice, 150)
		feedN(g, pause, 20)
	}
	if g.muted {
		t.Fatal("speech with pauses must never be muted")
	}
}
