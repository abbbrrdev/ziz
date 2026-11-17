package imessage

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func newTestRelay(token string) *RelayHub {
	return NewRelayHub(sha256.Sum256([]byte(token)), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func relayRequest(t *testing.T, h *RelayHub, token, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.Handler().ServeHTTP(rec, req)
	return rec
}

func TestRelayPollRetriesUntilAcknowledged(t *testing.T) {
	const token = "12345678901234567890123456789012"
	h := newTestRelay(token)
	if err := h.Send(context.Background(), "+77713061616", "привет"); err != nil {
		t.Fatal(err)
	}

	first := relayRequest(t, h, token, "/imessage/poll", pollRequest{})
	if first.Code != http.StatusOK {
		t.Fatalf("first poll = %d: %s", first.Code, first.Body.String())
	}
	var got pollResponse
	if err := json.NewDecoder(first.Body).Decode(&got); err != nil || got.Message == nil {
		t.Fatalf("first delivery = %#v, %v", got, err)
	}
	second := relayRequest(t, h, token, "/imessage/poll", pollRequest{})
	var retried pollResponse
	if err := json.NewDecoder(second.Body).Decode(&retried); err != nil || retried.Message == nil || retried.Message.ID != got.Message.ID {
		t.Fatalf("retry = %#v, %v", retried, err)
	}
	acked := relayRequest(t, h, token, "/imessage/poll", pollRequest{Ack: got.Message.ID})
	var empty pollResponse
	if err := json.NewDecoder(acked.Body).Decode(&empty); err != nil || empty.Message != nil {
		t.Fatalf("ack response = %#v, %v", empty, err)
	}
}

func TestRelayIncomingDeduplicatesRowIDAndGUID(t *testing.T) {
	const token = "12345678901234567890123456789012"
	h := newTestRelay(token)
	var mu sync.Mutex
	var received []Message
	h.SetIncoming(func(_ context.Context, m Message) {
		mu.Lock()
		received = append(received, m)
		mu.Unlock()
	})
	message := Message{RowID: 7, GUID: "guid-7", Handle: "+77713061616", Text: "привет"}
	if rec := relayRequest(t, h, token, "/imessage/incoming", incomingRequest{Message: message}); rec.Code != http.StatusAccepted {
		t.Fatalf("first incoming = %d", rec.Code)
	}
	if rec := relayRequest(t, h, token, "/imessage/incoming", incomingRequest{Message: message}); rec.Code != http.StatusNoContent {
		t.Fatalf("rowid duplicate = %d", rec.Code)
	}
	message.RowID++ // a duplicate GUID with a different SQLite row is ignored too
	if rec := relayRequest(t, h, token, "/imessage/incoming", incomingRequest{Message: message}); rec.Code != http.StatusNoContent {
		t.Fatalf("guid duplicate = %d", rec.Code)
	}
	message.RowID++
	message.GUID = "guid-9"
	if rec := relayRequest(t, h, token, "/imessage/incoming", incomingRequest{Message: message}); rec.Code != http.StatusAccepted {
		t.Fatalf("new incoming = %d", rec.Code)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(received) != 2 || received[0].RowID != 7 || received[1].RowID != 9 {
		t.Fatalf("received = %#v", received)
	}
}

func TestRelayRequiresBearerToken(t *testing.T) {
	h := newTestRelay("12345678901234567890123456789012")
	if rec := relayRequest(t, h, "wrong", "/imessage/poll", pollRequest{}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token status = %d", rec.Code)
	}
}

func TestRelayClientPollSendsFixedFDAErrorCode(t *testing.T) {
	var got pollRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/imessage/poll" {
			t.Fatalf("path = %q", r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(pollResponse{})
	}))
	defer server.Close()

	client := relayClient{base: server.URL, token: "token", http: server.Client()}
	if _, err := client.poll(context.Background(), "", RelayErrorChatDBAccessDenied); err != nil {
		t.Fatal(err)
	}
	if got.RelayError != RelayErrorChatDBAccessDenied {
		t.Fatalf("relay error = %q", got.RelayError)
	}
}

func TestRelayStateSurvivesRestart(t *testing.T) {
	path := t.TempDir() + "/relay.json"
	s, err := openRelayState(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetCursor(42); err != nil {
		t.Fatal(err)
	}
	if err := s.SetAck("delivery"); err != nil {
		t.Fatal(err)
	}
	reopened, err := openRelayState(path)
	if err != nil || reopened.Cursor() != 42 || reopened.Ack() != "delivery" {
		t.Fatalf("state = cursor %d ack %q err %v", reopened.Cursor(), reopened.Ack(), err)
	}
}
