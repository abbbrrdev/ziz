package voice

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"net"
	"sync"
	"sync/atomic"
	"time"
)

const (
	frameBytes = 160 // 20 ms of 8 kHz G.711
	frameTime  = 20 * time.Millisecond
)

// silence returns the G.711 byte for silence: μ-law 0xFF, A-law 0xD5.
func silence(pt int) byte {
	if pt == 8 {
		return 0xD5
	}
	return 0xFF
}

// rtpSession sends and receives G.711 audio. Outgoing audio is queued and
// paced at real time (20 ms frames); when the queue is empty it sends
// silence, which also keeps the office NAT open.
type rtpSession struct {
	conn   *net.UDPConn
	pt     int
	mu     sync.Mutex
	remote *net.UDPAddr
	// expectedIP, when set by filtered calls, prevents another source from hijacking media.
	expectedIP net.IP
	queue      []byte
	ssrc       uint32
	seq        uint16
	ts         uint32

	// dtmfPT is the negotiated RFC 4733 telephone-event payload type (see
	// dtmfPayloadType); 0 means not negotiated — SendDigits falls back to
	// inband tones. dtmfQueue/dtmfFrame/dtmfTS drive one digit at a time,
	// one packet per 20 ms tick, in place of that tick's audio frame.
	dtmfPT    int
	dtmfQueue []byte // pending event codes
	dtmfFrame int    // ticks already spent on dtmfQueue[0]
	dtmfTS    uint32 // RTP timestamp of the current event's start

	onAudio func([]byte) // incoming G.711 payloads

	In, Out, Voiced atomic.Int64 // packets received / sent / sent with model speech (not silence)
}

func newRTP(conn *net.UDPConn, remote *net.UDPAddr, pt int, onAudio func([]byte)) *rtpSession {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return &rtpSession{conn: conn, remote: remote, pt: pt, onAudio: onAudio,
		ssrc: binary.BigEndian.Uint32(b[:4]), seq: binary.BigEndian.Uint16(b[4:6]), ts: binary.BigEndian.Uint32(b[4:8])}
}

// Play queues audio to send.
func (r *rtpSession) Play(audio []byte) {
	r.mu.Lock()
	r.queue = append(r.queue, audio...)
	r.mu.Unlock()
}

// SetSink redirects incoming audio to a new consumer — how an established
// leg is re-pointed from the Realtime model to the other leg of a bridge
// (see bridge.go). Safe to call while the session runs.
func (r *rtpSession) SetSink(f func([]byte)) {
	r.mu.Lock()
	r.onAudio = f
	r.mu.Unlock()
}

// Flush drops queued audio (the other side started talking over us).
func (r *rtpSession) Flush() {
	r.mu.Lock()
	r.queue = r.queue[:0]
	r.mu.Unlock()
}

// Pending is how much queued audio is still to be sent.
func (r *rtpSession) Pending() time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return time.Duration(len(r.queue)/frameBytes) * frameTime
}

// SendDigits presses DTMF digits into the call: RFC 4733 telephone-event
// packets when the provider negotiated them, inband dual tones otherwise.
// Non-dialable characters are dropped (see cleanDigits).
func (r *rtpSession) SendDigits(digits string) {
	digits = cleanDigits(digits)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.dtmfPT > 0 {
		for _, c := range digits {
			ev, _ := dtmfEvent(c)
			r.dtmfQueue = append(r.dtmfQueue, ev)
		}
		return
	}
	r.queue = append(r.queue, inbandDigits(digits, r.pt)...)
}

// nextDTMF advances the telephone-event state machine by one 20 ms tick.
// It returns the packet to send instead of this tick's audio frame, or
// sending=false when this tick should carry ordinary audio (no event
// pending, or the inter-digit gap). Call with r.mu held.
func (r *rtpSession) nextDTMF() (payload []byte, ts uint32, marker, sending bool) {
	if r.dtmfPT == 0 || len(r.dtmfQueue) == 0 {
		return nil, 0, false, false
	}
	f := r.dtmfFrame
	r.dtmfFrame++
	switch {
	case f == 0: // first packet of the event: marker, timestamp latched
		r.dtmfTS = r.ts
		return rfc4733Payload(r.dtmfQueue[0], false, frameTS), r.dtmfTS, true, true
	case f < dtmfToneFrames:
		return rfc4733Payload(r.dtmfQueue[0], false, uint16((f+1)*frameTS)), r.dtmfTS, false, true
	case f < dtmfToneFrames+dtmfEndRepeats:
		return rfc4733Payload(r.dtmfQueue[0], true, dtmfToneFrames*frameTS), r.dtmfTS, false, true
	case f < dtmfToneFrames+dtmfEndRepeats+dtmfGapFrames-1:
		return nil, 0, false, false // inter-digit gap: ordinary audio
	default: // gap over — next tick starts the next digit
		r.dtmfQueue = r.dtmfQueue[1:]
		r.dtmfFrame = 0
		return nil, 0, false, false
	}
}

// Run sends and receives until ctx ends.
func (r *rtpSession) Run(ctx context.Context) {
	go r.receive(ctx)
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	pkt := make([]byte, 12+frameBytes)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		r.mu.Lock()
		pt, ts, marker := r.pt, r.ts, false
		out := pkt[:12+frameBytes]
		if event, eventTS, eventMarker, sending := r.nextDTMF(); sending {
			// a telephone-event packet replaces this tick's audio frame; the
			// audio timestamp still advances below, so audio after the digits
			// stays on the real-time clock
			pt, ts, marker = r.dtmfPT, eventTS, eventMarker
			out = pkt[:12+copy(pkt[12:], event)]
		} else {
			payload := out[12:]
			n := copy(payload, r.queue)
			if n > 0 {
				r.Voiced.Add(1)
			}
			r.queue = r.queue[n:]
			for i := n; i < frameBytes; i++ {
				payload[i] = silence(r.pt)
			}
		}
		remote := r.remote
		r.mu.Unlock()

		pkt[0] = 0x80 // V=2
		pkt[1] = byte(pt)
		if marker {
			pkt[1] |= 0x80
		}
		binary.BigEndian.PutUint16(pkt[2:], r.seq)
		binary.BigEndian.PutUint32(pkt[4:], ts)
		binary.BigEndian.PutUint32(pkt[8:], r.ssrc)
		r.seq++
		r.ts += frameBytes
		if remote != nil {
			if _, err := r.conn.WriteToUDP(out, remote); err == nil {
				r.Out.Add(1)
			}
		}
	}
}

func (r *rtpSession) receive(ctx context.Context) {
	buf := make([]byte, 2048)
	for ctx.Err() == nil {
		_ = r.conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		n, from, err := r.conn.ReadFromUDP(buf)
		if err != nil {
			continue
		}
		payload, pt, ok := rtpPayload(buf[:n])
		if ok {
			r.In.Add(1)
		}
		if !ok || pt != r.pt || (r.expectedIP != nil && !r.expectedIP.Equal(from.IP)) {
			continue // DTMF, comfort noise, RTCP
		}
		// symmetric RTP: answer to where the audio actually comes from (NAT on their side too)
		r.mu.Lock()
		if r.remote == nil || !r.remote.IP.Equal(from.IP) || r.remote.Port != from.Port {
			r.remote = from
		}
		sink := r.onAudio
		r.mu.Unlock()
		if sink != nil {
			sink(append([]byte(nil), payload...))
		}
	}
}

func rtpPayload(p []byte) (payload []byte, pt int, ok bool) {
	if len(p) < 12 || p[0]>>6 != 2 {
		return nil, 0, false
	}
	pt = int(p[1] & 0x7f)
	if pt >= 72 && pt <= 76 { // RTCP on the same port
		return nil, 0, false
	}
	off := 12 + 4*int(p[0]&0x0f)
	if p[0]&0x10 != 0 { // header extension
		if len(p) < off+4 {
			return nil, 0, false
		}
		off += 4 + 4*int(binary.BigEndian.Uint16(p[off+2:]))
	}
	end := len(p)
	if p[0]&0x20 != 0 && end > off { // padding
		end -= int(p[end-1])
	}
	if off > end {
		return nil, 0, false
	}
	return p[off:end], pt, true
}
