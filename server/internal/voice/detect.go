package voice

import "math"

// holdGate decides, frame by frame, whether incoming call audio should reach
// the Realtime model while Ziz waits on hold. The model is what recognises
// «нажмите 2» or a live operator — but streaming an hour of hold music into
// it would burn tokens for nothing. Heuristic: hold music and looped
// announcements are near-continuous sound; human speech always breathes
// (gaps every few seconds). So after a long continuous stretch the gate
// mutes, and wakes the model again when the sound character changes — the
// music stops (an operator is about to speak), a sudden louder sound — or
// periodically, so a slow drift never hides the queue forever.
//
// Frame counts are the only clock (one frame = 20 ms), so tests are
// deterministic and the gate needs no timers.
type holdGate struct {
	frames    int     // frames seen so far
	activeRun int     // consecutive non-silent frames
	silentRun int     // consecutive silent frames
	muted     bool    // true: don't forward to the model
	mutedAt   int     // frames value when muting started
	baseline  float64 // smoothed energy while muted (what "the same music" sounds like)
}

const (
	// gateGraceFrames: never mute during the first 30 s — that's where the
	// IVR menu lives, and the model must hear all of it.
	gateGraceFrames = 30 * 50
	// gateMuteAfterFrames: 8 s of continuous sound → it's music/announcement
	// loop, not a person (people pause), stop feeding the model.
	gateMuteAfterFrames = 8 * 50
	// gateSilentWakeFrames: 600 ms of silence while muted → the music
	// stopped; an operator may be about to speak, wake the model.
	gateSilentWakeFrames = 30
	// gateWakeEveryFrames: wake every 25 s regardless, so the model can
	// re-check what's playing even if nothing obvious changed.
	gateWakeEveryFrames = 25 * 50
	// gateSilenceRMS: below this RMS (16-bit scale) a frame counts as silent.
	gateSilenceRMS = 200
	// gateJumpGuardFrames: ignore the loudness-jump wake for the first
	// second after muting, while the baseline settles.
	gateJumpGuardFrames = 50
)

// feed consumes one incoming 20 ms G.711 frame and reports whether to
// forward it (and the stream right now) to the model.
func (g *holdGate) feed(payload []byte, pt int) bool {
	g.frames++
	e := frameRMS(payload, pt)
	if e > gateSilenceRMS {
		g.activeRun++
		g.silentRun = 0
	} else {
		g.silentRun++
		g.activeRun = 0
	}

	if g.muted {
		switch {
		case g.silentRun >= gateSilentWakeFrames:
			g.unmute()
		case g.frames-g.mutedAt > gateJumpGuardFrames && e > 3*g.baseline && e > 4*gateSilenceRMS:
			g.unmute() // suddenly much louder than the music we muted on
		case g.frames-g.mutedAt >= gateWakeEveryFrames:
			g.unmute() // periodic re-check
		default:
			g.baseline += (e - g.baseline) * 0.05
		}
		return !g.muted
	}

	if g.frames > gateGraceFrames && g.activeRun >= gateMuteAfterFrames {
		g.muted, g.mutedAt, g.baseline = true, g.frames, e
	}
	return !g.muted
}

// unmute starts forwarding again; re-muting needs a fresh continuous stretch.
func (g *holdGate) unmute() {
	g.muted = false
	g.activeRun = 0
}

// frameRMS is the root-mean-square energy of a G.711 frame on the 16-bit
// PCM scale.
func frameRMS(payload []byte, pt int) float64 {
	if len(payload) == 0 {
		return 0
	}
	var sum float64
	for _, b := range payload {
		var v int16
		if pt == 8 {
			v = alaw(b)
		} else {
			v = ulaw(b)
		}
		sum += float64(v) * float64(v)
	}
	return math.Sqrt(sum / float64(len(payload)))
}
