package voice

import (
	"encoding/binary"
	"sync"
	"time"
)

// recorder keeps what the other side said as 16-bit PCM (for debugging:
// `ziz call` transcribes it, so we can hear operator announcements).
type recorder struct {
	mu  sync.Mutex
	pt  int
	pcm []byte
}

func (r *recorder) add(g711 []byte) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pcm) > 8000*2*int(maxCallTime/time.Second) { // cap at the call limit
		return
	}
	for _, b := range g711 {
		var v int16
		if r.pt == 8 {
			v = alaw(b)
		} else {
			v = ulaw(b)
		}
		r.pcm = binary.LittleEndian.AppendUint16(r.pcm, uint16(v))
	}
}

// WAV returns the recording as a 8 kHz mono 16-bit WAV file.
func (r *recorder) WAV() []byte {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.pcm) == 0 {
		return nil
	}
	h := make([]byte, 0, 44+len(r.pcm))
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(r.pcm)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1) // PCM
	h = binary.LittleEndian.AppendUint16(h, 1) // mono
	h = binary.LittleEndian.AppendUint32(h, 8000)
	h = binary.LittleEndian.AppendUint32(h, 16000)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(r.pcm)))
	return append(h, r.pcm...)
}

// G.711 decoders (ITU-T G.711).
func ulaw(b byte) int16 {
	b = ^b
	sign, exp, mant := b&0x80, (b>>4)&0x07, b&0x0F
	v := (int16(mant)<<3 + 0x84) << exp
	v -= 0x84
	if sign != 0 {
		return -v
	}
	return v
}

func alaw(b byte) int16 {
	b ^= 0x55
	sign, exp, mant := b&0x80, (b>>4)&0x07, int16(b&0x0F)
	var v int16
	if exp == 0 {
		v = mant<<4 + 8
	} else {
		v = (mant<<4 + 0x108) << (exp - 1)
	}
	if sign != 0 {
		return v
	}
	return -v
}
