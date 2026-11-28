package voice

import (
	"encoding/binary"
	"errors"
	"testing"
)

func vadFrame(pt int, amplitude int16) []byte {
	pcm := make([]int16, filteredFrameBytes)
	for i := range pcm {
		if i%2 == 0 {
			pcm[i] = amplitude
		} else {
			pcm[i] = -amplitude
		}
	}
	return encodeG711(pcm, pt)
}

func TestFilteredVADSegments(t *testing.T) {
	for _, pt := range []int{0, 8} {
		t.Run(string(rune('0'+pt)), func(t *testing.T) {
			v, err := newFilteredVAD(pt)
			if err != nil {
				t.Fatal(err)
			}
			silence, speech := vadFrame(pt, 0), vadFrame(pt, 3000)
			for i := 0; i < 4; i++ {
				if w, e := v.feed(silence); e != nil || w != nil {
					t.Fatal("leading silence", e)
				}
			}
			for i := 0; i < 5; i++ {
				if w, e := v.feed(speech); e != nil || w != nil {
					t.Fatal("speech", e)
				}
			}
			for i := 0; i < filteredSilenceFrames; i++ {
				w, e := v.feed(silence)
				if e != nil {
					t.Fatal(e)
				}
				if i < filteredSilenceFrames-1 && w != nil {
					t.Fatal("early segment")
				}
				if i == filteredSilenceFrames-1 {
					if len(w) != 44+(5+filteredSilenceFrames)*filteredFrameBytes*2 || string(w[:4]) != "RIFF" || binary.LittleEndian.Uint32(w[24:28]) != 8000 || binary.LittleEndian.Uint16(w[22:24]) != 1 {
						t.Fatal("invalid WAV")
					}
				}
			}
			if v.flush() != nil {
				t.Fatal("completed segment retained")
			}
		})
	}
}

func TestFilteredVADPartialAndErrors(t *testing.T) {
	if _, err := newFilteredVAD(9); err == nil {
		t.Fatal("accepted codec")
	}
	v, _ := newFilteredVAD(0)
	if _, err := v.feed(vadFrame(0, 3000)); err != nil {
		t.Fatal(err)
	}
	if _, err := v.feed([]byte{1}); err == nil {
		t.Fatal("accepted short frame")
	}
	if w := v.flush(); len(w) != 44+filteredFrameBytes*2 {
		t.Fatal("partial segment lost")
	}
	if v.flush() != nil {
		t.Fatal("flush did not reset")
	}
}

func TestFilteredVADOverflow(t *testing.T) {
	v, _ := newFilteredVAD(8)
	speech, silence := vadFrame(8, 3000), vadFrame(8, 0)
	for i := 0; i < filteredMaxFrames; i++ {
		if w, err := v.feed(speech); w != nil || err != nil {
			t.Fatal(i, err)
		}
	}
	if w, err := v.feed(speech); w != nil || !errors.Is(err, errFilteredVADOverflow) {
		t.Fatal("expected overflow", err)
	}
	if len(v.rec.pcm) != 0 {
		t.Fatal("overflow retained audio")
	}
	for i := 0; i < filteredSilenceFrames; i++ {
		if w, err := v.feed(silence); w != nil || err != nil {
			t.Fatal("dropping", err)
		}
	}
	if _, err := v.feed(speech); err != nil {
		t.Fatal(err)
	}
	if v.flush() == nil {
		t.Fatal("did not recover")
	}
}
