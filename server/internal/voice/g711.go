package voice

// G.711 encoders (ITU-T G.711) — the decoders ulaw/alaw live in wav.go.
// Encoding is needed to synthesize audio into a call (inband DTMF tones) and
// to transcode between µ-law and A-law when bridging two call legs that
// negotiated different codecs (see bridge.go).

// ulawByte encodes one 16-bit PCM sample as G.711 µ-law.
func ulawByte(v int16) byte {
	const bias = 0x84
	var sign byte
	x := int32(v)
	if x < 0 {
		sign = 0x80
		x = -x
	}
	if x > 32635 {
		x = 32635
	}
	x += bias
	exp := byte(7)
	for mask := int32(0x4000); exp > 0 && x&mask == 0; mask >>= 1 {
		exp--
	}
	mant := byte(x>>(exp+3)) & 0x0F
	return ^(sign | exp<<4 | mant)
}

// alawByte encodes one 16-bit PCM sample as G.711 A-law.
func alawByte(v int16) byte {
	var sign byte
	x := int32(v)
	if x >= 0 {
		sign = 0x80
	} else {
		x = -x - 1
	}
	if x > 32767 {
		x = 32767
	}
	var exp, mant byte
	if x >= 256 {
		exp = 7
		for mask := int32(0x4000); exp > 1 && x&mask == 0; mask >>= 1 {
			exp--
		}
		mant = byte(x>>(exp+3)) & 0x0F
	} else {
		mant = byte(x >> 4)
	}
	return (sign | exp<<4 | mant) ^ 0x55
}

// u2a / a2u are byte-level µ-law↔A-law conversion tables, built once from the
// encoder+decoder pair so the two always agree.
var u2a, a2u [256]byte

func init() {
	for i := range 256 {
		u2a[i] = alawByte(ulaw(byte(i)))
		a2u[i] = ulawByte(alaw(byte(i)))
	}
}

// transcode converts a G.711 payload between payload types 0 (PCMU) and
// 8 (PCMA). Same type in and out returns the payload untouched.
func transcode(p []byte, from, to int) []byte {
	if from == to {
		return p
	}
	table := &u2a
	if from == 8 {
		table = &a2u
	}
	out := make([]byte, len(p))
	for i, b := range p {
		out[i] = table[b]
	}
	return out
}

// encodeG711 encodes 16-bit PCM samples with the codec of payload type pt.
func encodeG711(pcm []int16, pt int) []byte {
	out := make([]byte, len(pcm))
	for i, v := range pcm {
		if pt == 8 {
			out[i] = alawByte(v)
		} else {
			out[i] = ulawByte(v)
		}
	}
	return out
}

// decodeG711 decodes a G.711 payload of payload type pt into 16-bit PCM.
func decodeG711(p []byte, pt int) []int16 {
	out := make([]int16, len(p))
	for i, b := range p {
		if pt == 8 {
			out[i] = alaw(b)
		} else {
			out[i] = ulaw(b)
		}
	}
	return out
}
