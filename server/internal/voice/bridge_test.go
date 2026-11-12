package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"testing"
	"time"
)

// TestBridgeRelaysAndTranscodes wires two live rtpSessions into a bridge
// with different codecs on each side (µ-law leg ↔ A-law leg) and checks
// that audio sent into one leg comes out of the other, transcoded.
func TestBridgeRelaysAndTranscodes(t *testing.T) {
	newPair := func() (*net.UDPConn, *net.UDPConn) {
		leg, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { leg.Close(); peer.Close() })
		return leg, peer
	}
	legAConn, peerA := newPair() // the business side, µ-law
	legBConn, peerB := newPair() // the person side, A-law

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	legA := newRTP(legAConn, peerA.LocalAddr().(*net.UDPAddr), 0, nil)
	legB := newRTP(legBConn, peerB.LocalAddr().(*net.UDPAddr), 8, nil)
	bridgeAudio(legA, legB)
	go legA.Run(ctx)
	go legB.Run(ctx)

	// the operator says something: one µ-law frame with a recognizable tone
	spoken := encodeG711(decodeG711(toneFrame(6000), 0), 0)
	pkt := make([]byte, 12+frameBytes)
	pkt[0], pkt[1] = 0x80, 0
	binary.BigEndian.PutUint16(pkt[2:], 7)
	copy(pkt[12:], spoken)
	if _, err := peerA.WriteToUDP(pkt, legAConn.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatal(err)
	}

	// the person's phone must receive it as A-law within a few frames
	want := transcode(spoken, 0, 8)
	deadline := time.Now().Add(3 * time.Second)
	buf := make([]byte, 2048)
	for time.Now().Before(deadline) {
		_ = peerB.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, _, err := peerB.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		payload, pt, ok := rtpPayload(buf[:n])
		if !ok || pt != 8 {
			t.Fatalf("person leg got payload type %d, want 8 (PCMA)", pt)
		}
		if bytes.Equal(payload, want) {
			return // relayed and transcoded
		}
		// silence filler frames before our audio is paced out are expected
	}
	t.Fatal("the bridged frame never reached the other leg")
}

// TestBridgeBothDirections: the reverse path works too, with the opposite
// transcoding.
func TestBridgeBothDirections(t *testing.T) {
	a := &rtpSession{pt: 0}
	b := &rtpSession{pt: 8}
	bridgeAudio(a, b)

	spokenB := []byte{0xD5, 0x55, 0xAA} // some A-law bytes from the person
	b.onAudio(spokenB)
	if !bytes.Equal(a.queue, transcode(spokenB, 8, 0)) {
		t.Fatalf("a.queue = %v, want transcoded %v", a.queue, transcode(spokenB, 8, 0))
	}
	spokenA := []byte{0xFF, 0x7F} // µ-law from the operator
	a.onAudio(spokenA)
	if !bytes.Equal(b.queue, transcode(spokenA, 0, 8)) {
		t.Fatalf("b.queue = %v, want transcoded %v", b.queue, transcode(spokenA, 0, 8))
	}
}
