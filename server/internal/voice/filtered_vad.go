package voice

import "errors"

// filteredVAD segments 20 ms, 8 kHz G.711 frames using a fixed RMS threshold.
// It is owned by one stream and must not be called concurrently. A segment is
// returned only after 600 ms of silence; flush explicitly returns a partial one.
// Long uninterrupted audio is discarded until silence to avoid partial messages.
type filteredVAD struct {
	pt       int
	rec      recorder
	frames   int
	silence  int
	dropping bool
}

const (
	filteredFrameBytes    = 160
	filteredSilenceFrames = 30
	filteredMaxFrames     = 15 * 50
	filteredSpeechRMS     = 200
)

var errFilteredVADOverflow = errors.New("voice segment exceeds duration limit")

func newFilteredVAD(pt int) (*filteredVAD, error) {
	if pt != 0 && pt != 8 {
		return nil, errors.New("unsupported G.711 payload type")
	}
	return &filteredVAD{pt: pt, rec: recorder{pt: pt}}, nil
}

// feed validates before changing state. Returned WAV belongs to the caller.
func (v *filteredVAD) feed(frame []byte) ([]byte, error) {
	if len(frame) != filteredFrameBytes {
		return nil, errors.New("expected one 20 ms G.711 frame")
	}
	speech := frameRMS(frame, v.pt) > filteredSpeechRMS
	if v.dropping {
		if speech {
			v.silence = 0
		} else {
			v.silence++
			if v.silence >= filteredSilenceFrames {
				v.reset()
			}
		}
		return nil, nil
	}
	if v.frames == 0 && !speech {
		return nil, nil
	}
	if v.frames == filteredMaxFrames {
		v.reset()
		v.dropping = true
		if !speech {
			v.silence = 1
		}
		return nil, errFilteredVADOverflow
	}
	v.rec.add(frame)
	v.frames++
	if speech {
		v.silence = 0
	} else {
		v.silence++
	}
	if v.silence >= filteredSilenceFrames {
		return v.flush(), nil
	}
	return nil, nil
}

// flush returns an incomplete segment at end of stream, if any. Overflowed
// segments are never returned. Reset releases retained audio in either case.
func (v *filteredVAD) flush() []byte {
	var wav []byte
	if !v.dropping {
		wav = v.rec.WAV()
	}
	v.reset()
	return wav
}

func (v *filteredVAD) reset() {
	v.rec.pcm = nil
	v.frames = 0
	v.silence = 0
	v.dropping = false
}
