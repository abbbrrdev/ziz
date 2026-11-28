package voice

import (
	"encoding/binary"
	"errors"
)

// phonePCM converts 24 kHz, mono signed 16-bit LE samples into 8 kHz G.711.
// Each group of three samples is averaged before downsampling. No untrusted
// model audio is accepted here: callers must pass only server-selected TTS.
func phonePCM(pcm []byte, pt int) ([]byte, error) {
	if len(pcm) < 6 || len(pcm)%2 != 0 || len(pcm) > 12<<20 {
		return nil, errors.New("invalid phone PCM")
	}
	if pt != 0 && pt != 8 {
		return nil, errors.New("unsupported telephone codec")
	}
	out := make([]byte, len(pcm)/6)
	for i := range out {
		start := i * 6
		sum := int32(int16(binary.LittleEndian.Uint16(pcm[start:]))) + int32(int16(binary.LittleEndian.Uint16(pcm[start+2:]))) + int32(int16(binary.LittleEndian.Uint16(pcm[start+4:])))
		sample := int16(sum / 3)
		if pt == 8 {
			out[i] = alawByte(sample)
		} else {
			out[i] = ulawByte(sample)
		}
	}
	return out, nil
}
