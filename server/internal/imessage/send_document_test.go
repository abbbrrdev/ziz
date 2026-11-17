package imessage

import (
	"context"
	"testing"
)

func TestRelayHubSendDocumentEnqueuesAndClearsOnAck(t *testing.T) {
	h := newTestRelay("secret")
	data := []byte("pk\x03\x04-fake-xlsx-bytes")
	if err := h.SendDocument(context.Background(), "+77011234567", "Расходы ноябрь 2026.xlsx", data); err != nil {
		t.Fatal(err)
	}
	if len(h.queue) != 1 || h.queue[0].DocumentName != "Расходы ноябрь 2026.xlsx" {
		t.Fatalf("queue = %+v", h.queue)
	}
	d := h.poll(context.Background(), pollRequest{})
	if d == nil || string(d.Document) != string(data) {
		t.Fatalf("polled delivery = %+v", d)
	}
	// Acknowledging the delivery must drop the payload from the queue entry
	// itself (not just advance past it) — same privacy posture as Photo.
	h.poll(context.Background(), pollRequest{Ack: d.ID})
	if len(h.queue) != 0 {
		t.Fatalf("queue after ack = %+v", h.queue)
	}
}

func TestRelayHubSendDocumentRejectsEmptyOrOversized(t *testing.T) {
	h := newTestRelay("secret")
	if err := h.SendDocument(context.Background(), "+77011234567", "x.xlsx", nil); err == nil {
		t.Fatal("expected an error for an empty document")
	}
	if err := h.SendDocument(context.Background(), "+77011234567", "x.xlsx", make([]byte, relayMaxDoc+1)); err == nil {
		t.Fatal("expected an error for an oversized document")
	}
	if err := h.SendDocument(context.Background(), "+77011234567", "", []byte("x")); err == nil {
		t.Fatal("expected an error for a missing filename")
	}
}

func TestRelayHubSendAudioEnqueuesAndClearsPayload(t *testing.T) {
	h := newTestRelay("secret")
	data := []byte("OggS-fake-opus")
	if err := h.SendAudio(context.Background(), "+77011234567", "voice.ogg", data); err != nil {
		t.Fatal(err)
	}
	d := h.poll(context.Background(), pollRequest{})
	if d == nil || d.AudioName != "voice.ogg" || string(d.Audio) != string(data) {
		t.Fatalf("delivery=%+v", d)
	}
	h.poll(context.Background(), pollRequest{Ack: d.ID})
	if len(h.queue) != 0 {
		t.Fatalf("queue after ack = %+v", h.queue)
	}
}
