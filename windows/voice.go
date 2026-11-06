//go:build windows

package main

import (
	"encoding/binary"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// recorder captures the microphone through winmm (16 kHz mono 16-bit).
type recorder struct {
	mu      sync.Mutex
	handle  uintptr
	headers []*waveHdr
	bufs    [][]byte
	pcm     []byte
	stop    chan struct{}
	done    chan struct{}

	// voice activity: the bar animation and «the person stopped talking»
	onLevel  func(float64) // 0…1
	onSilent func()        // called once: speech then 1.2 s of silence, or 7 s of nothing
	heard    bool
	lastLoud time.Time
	started  time.Time
	fired    bool
}

// rms of 16-bit little-endian samples, scaled to 0…1 for the UI.
func level(pcm []byte) float64 {
	if len(pcm) < 2 {
		return 0
	}
	var sum float64
	n := len(pcm) / 2
	for i := 0; i < n; i++ {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
		sum += v * v
	}
	return min(1, sqrt(sum/float64(n))/32768*12)
}

func sqrt(x float64) float64 { // Newton, to avoid importing math for one call
	if x <= 0 {
		return 0
	}
	z := x
	for range 30 {
		z = (z + x/z) / 2
	}
	return z
}

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

const (
	sampleRate = 16000
	waveMapper = ^uintptr(0) // WAVE_MAPPER = (UINT)-1
)

func (r *recorder) recording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.handle != 0
}

func (r *recorder) start() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.handle != 0 {
		return nil
	}
	f := waveFormatEx{FormatTag: 1, Channels: 1, SamplesPerSec: sampleRate, AvgBytesPerSec: sampleRate * 2, BlockAlign: 2, BitsPerSample: 16}
	var h uintptr
	if rc, _, _ := pWaveInOpen.Call(uintptr(unsafe.Pointer(&h)), waveMapper, uintptr(unsafe.Pointer(&f)), 0, 0, 0); rc != 0 {
		return errors.New("микрофон не найден или занят")
	}
	r.handle, r.pcm, r.headers, r.bufs = h, nil, nil, nil
	r.heard, r.fired, r.started, r.lastLoud = false, false, time.Now(), time.Now()
	for range 8 {
		buf := make([]byte, sampleRate*2/10) // 0.1 s: a lively animation
		hdr := &waveHdr{Data: uintptr(unsafe.Pointer(&buf[0])), BufferLength: uint32(len(buf))}
		pWaveInPrepareHeader.Call(h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
		pWaveInAddBuffer.Call(h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
		r.bufs = append(r.bufs, buf)
		r.headers = append(r.headers, hdr)
	}
	pWaveInStart.Call(h)
	r.stop, r.done = make(chan struct{}), make(chan struct{})
	go r.collect()
	return nil
}

// collect takes filled buffers and gives them back to the driver.
func (r *recorder) collect() {
	defer close(r.done)
	limit := time.After(35 * time.Second)
	for {
		select {
		case <-r.stop:
			return
		case <-limit:
			return
		case <-time.After(30 * time.Millisecond):
		}
		r.mu.Lock()
		for i, hdr := range r.headers {
			if hdr.Flags&whdrDone != 0 {
				chunk := r.bufs[i][:hdr.BytesRecorded]
				r.pcm = append(r.pcm, chunk...)
				l := level(chunk)
				if r.onLevel != nil {
					go r.onLevel(l)
				}
				now := time.Now()
				if l > 0.08 {
					r.heard, r.lastLoud = true, now
				}
				if !r.fired && r.onSilent != nil && ((r.heard && now.Sub(r.lastLoud) > 1200*time.Millisecond) ||
					(!r.heard && now.Sub(r.started) > 7*time.Second) || now.Sub(r.started) > 30*time.Second) {
					r.fired = true
					go r.onSilent()
				}
				hdr.Flags &^= whdrDone
				hdr.BytesRecorded = 0
				pWaveInAddBuffer.Call(r.handle, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
			}
		}
		r.mu.Unlock()
	}
}

// finish stops recording and returns a WAV file.
func (r *recorder) finish() ([]byte, error) {
	r.mu.Lock()
	if r.handle == 0 {
		r.mu.Unlock()
		return nil, errors.New("запись не шла")
	}
	h := r.handle
	r.mu.Unlock()
	close(r.stop)
	<-r.done
	pWaveInStop.Call(h)
	pWaveInReset.Call(h) // returns partly filled buffers marked done
	r.mu.Lock()
	for i, hdr := range r.headers {
		if hdr.BytesRecorded > 0 {
			r.pcm = append(r.pcm, r.bufs[i][:hdr.BytesRecorded]...)
		}
		pWaveInUnprepareHeader.Call(h, uintptr(unsafe.Pointer(hdr)), unsafe.Sizeof(*hdr))
	}
	pWaveInClose.Call(h)
	r.handle = 0
	pcm := r.pcm
	r.mu.Unlock()
	if len(pcm) < sampleRate || !r.heard { // under half a second, or only silence
		return nil, errors.New("не расслышал — скажите ещё раз или напишите")
	}
	return wav(pcm), nil
}

func wav(pcm []byte) []byte {
	b := make([]byte, 0, 44+len(pcm))
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(36+len(pcm)))
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint32(b, sampleRate)
	b = binary.LittleEndian.AppendUint32(b, sampleRate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(pcm)))
	return append(b, pcm...)
}

// say reads text aloud with the Windows speech synthesizer (a Russian voice
// if one is installed). One phrase at a time: a new one interrupts the old.
var speaking struct {
	mu  sync.Mutex
	cmd *exec.Cmd
}

func say(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	speaking.mu.Lock()
	if speaking.cmd != nil && speaking.cmd.Process != nil {
		_ = speaking.cmd.Process.Kill()
	}
	script := `Add-Type -AssemblyName System.Speech; $s = New-Object System.Speech.Synthesis.SpeechSynthesizer; ` +
		`$ru = $s.GetInstalledVoices() | Where-Object { $_.VoiceInfo.Culture.Name -like 'ru*' } | Select-Object -First 1; ` +
		`if ($ru) { $s.SelectVoice($ru.VoiceInfo.Name) }; $s.Rate = -1; ` +
		`$s.Speak([Console]::In.ReadToEnd())`
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Stdin = strings.NewReader(text)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	speaking.cmd = cmd
	speaking.mu.Unlock()
	go func() { _ = cmd.Run() }()
}
