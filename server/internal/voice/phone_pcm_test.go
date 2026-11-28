package voice

import (
	"encoding/binary"
	"testing"
)

func TestPhonePCM(t *testing.T) {
	pcm := make([]byte, 12)
	for i, v := range []int16{300, 600, 900, -300, -600, -900} {
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	for _, pt := range []int{0, 8} {
		out, err := phonePCM(pcm, pt)
		if err != nil || len(out) != 2 {
			t.Fatalf("pt=%d data=%v err=%v", pt, out, err)
		}
		want := []byte{ulawByte(600), ulawByte(-600)}
		if pt == 8 {
			want = []byte{alawByte(600), alawByte(-600)}
		}
		if out[0] != want[0] || out[1] != want[1] {
			t.Fatalf("pt=%d got=%v want=%v", pt, out, want)
		}
	}
	for _, bad := range [][]byte{nil, {1, 2}, {1, 2, 3}} {
		if _, err := phonePCM(bad, 0); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	if _, err := phonePCM(pcm, 42); err == nil {
		t.Fatal("invalid codec accepted")
	}
}
