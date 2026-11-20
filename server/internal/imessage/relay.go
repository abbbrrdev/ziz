package imessage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/httpx"
)

const (
	relayPollWait  = 25 * time.Second
	relayMaxPhoto  = 12 << 20
	relayMaxDoc    = 10 << 20 // задача 30's own MaxFileBytes limit
	relayMaxAudio  = 12 << 20
	relayMaxJSON   = relayMaxPhoto*4/3 + (64 << 10) // base64 image plus metadata
	relayMaxQueued = 256
)

// Delivery is an outgoing item waiting for the macOS relay. GroupID is a
// Messages chat GUID; an empty GroupID addresses a person in To.
type Delivery struct {
	ID           string `json:"id"`
	To           string `json:"to,omitempty"`
	GroupID      string `json:"group_id,omitempty"`
	Text         string `json:"text,omitempty"`
	Photo        []byte `json:"photo,omitempty"`
	PhotoMIME    string `json:"photo_mime,omitempty"`
	Document     []byte `json:"document,omitempty"`
	DocumentName string `json:"document_name,omitempty"`
	Audio        []byte `json:"audio,omitempty"`
	AudioName    string `json:"audio_name,omitempty"`
}

type pollRequest struct {
	Ack        string `json:"ack,omitempty"`
	RelayError string `json:"relay_error,omitempty"`
}

type pollResponse struct {
	Message *Delivery `json:"message,omitempty"`
}

type incomingRequest struct {
	Message Message `json:"message"`
}

// RelayErrorChatDBAccessDenied is the only relay error code accepted by the
// server. Raw macOS/sqlite errors can contain local paths, so they never cross
// the Tailscale boundary.
const RelayErrorChatDBAccessDenied = "chat_db_access_denied"

// RelayStatus is a content-free snapshot for health monitoring.
type RelayStatus struct {
	Started    time.Time
	LastPoll   time.Time
	Queued     int
	Delivered  uint64
	RelayError string
}

// RelayHub is the server side of the iMessage relay protocol. It holds no
// Apple credentials and stores neither message text nor images. The relay
// authenticates every request with a SHA-256 comparison of its bearer token.
type RelayHub struct {
	tokenHash [sha256.Size]byte
	log       *slog.Logger

	mu         sync.Mutex
	incoming   func(context.Context, Message)
	queue      []Delivery
	wake       chan struct{}
	started    time.Time
	lastPoll   time.Time
	delivered  uint64
	relayError string

	lastRowID int64
	seenGUID  map[string]struct{}
	seenGUIDs []string
	now       func() time.Time
}

// NewRelayHub creates the server-side queue. tokenHash must be the SHA-256 of
// ZIZ_IMESSAGE_RELAY_TOKEN; the plaintext token is deliberately not retained.
func NewRelayHub(tokenHash [sha256.Size]byte, log *slog.Logger) *RelayHub {
	if log == nil {
		log = slog.Default()
	}
	now := time.Now
	return &RelayHub{
		tokenHash: tokenHash, log: log, wake: make(chan struct{}, 1),
		started: now(), seenGUID: map[string]struct{}{}, now: now,
	}
}

// SetIncoming installs the app callback for a unique incoming iMessage.
func (h *RelayHub) SetIncoming(fn func(context.Context, Message)) {
	h.mu.Lock()
	h.incoming = fn
	h.mu.Unlock()
}

// Handler serves only the two relay endpoints. It intentionally is not added
// to the unauthenticated HTTP panel.
func (h *RelayHub) Handler() http.Handler {
	engine := httpx.NewEngine()
	httpx.Handle(engine, "POST /imessage/poll", h.handlePoll)
	httpx.Handle(engine, "POST /imessage/incoming", h.handleIncoming)
	return engine
}

// Send queues a personal text message until the relay acknowledges it.
func (h *RelayHub) Send(_ context.Context, to, text string) error {
	return h.enqueue(Delivery{To: to, Text: text})
}

// SendGroup queues a text message to a Messages style-43 chat GUID.
func (h *RelayHub) SendGroup(_ context.Context, chatID, text string) error {
	return h.enqueue(Delivery{GroupID: chatID, Text: text})
}

// SendPhoto queues a personal image plus an optional following text bubble.
func (h *RelayHub) SendPhoto(_ context.Context, to string, photo []byte, caption string) error {
	if len(photo) == 0 || len(photo) > relayMaxPhoto {
		return errors.New("invalid iMessage photo size")
	}
	copyPhoto := append([]byte(nil), photo...)
	return h.enqueue(Delivery{To: to, Text: caption, Photo: copyPhoto, PhotoMIME: http.DetectContentType(photo)})
}

// SendDocument queues an arbitrary file under its real filename (задача 30).
func (h *RelayHub) SendDocument(_ context.Context, to, filename string, data []byte) error {
	if len(data) == 0 || len(data) > relayMaxDoc {
		return errors.New("invalid iMessage document size")
	}
	if strings.TrimSpace(filename) == "" {
		return errors.New("iMessage document needs a filename")
	}
	copyData := append([]byte(nil), data...)
	return h.enqueue(Delivery{To: to, Document: copyData, DocumentName: filename})
}

// SendAudio queues an Ogg/Opus voice note for the Mac relay.
func (h *RelayHub) SendAudio(_ context.Context, to, filename string, data []byte) error {
	if len(data) == 0 || len(data) > relayMaxAudio {
		return errors.New("invalid iMessage audio size")
	}
	if strings.TrimSpace(filename) == "" {
		filename = "voice.ogg"
	}
	return h.enqueue(Delivery{To: to, Audio: append([]byte(nil), data...), AudioName: filename})
}

func (h *RelayHub) enqueue(d Delivery) error {
	if strings.TrimSpace(d.To) == "" && strings.TrimSpace(d.GroupID) == "" {
		return errors.New("iMessage relay has no recipient")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.queue) >= relayMaxQueued {
		return errors.New("iMessage relay queue is full")
	}
	id, err := newDeliveryID()
	if err != nil {
		return err
	}
	d.ID = id
	h.queue = append(h.queue, d)
	h.signalLocked()
	return nil
}

func newDeliveryID() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("iMessage relay id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func (h *RelayHub) handlePoll(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req pollRequest
	if err := decodeRelayJSON(w, r, &req); err != nil {
		return
	}
	delivery := h.poll(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(pollResponse{Message: delivery})
}

func (h *RelayHub) poll(ctx context.Context, req pollRequest) *Delivery {
	acked := false
	for {
		h.mu.Lock()
		if !acked {
			acked = h.ackLocked(req.Ack)
			h.lastPoll = h.now()
			h.relayError = validRelayError(req.RelayError)
		}
		if len(h.queue) > 0 {
			d := cloneDelivery(h.queue[0])
			h.mu.Unlock()
			return &d
		}
		h.mu.Unlock()
		if acked {
			return nil // the next request becomes the long poll
		}

		timer := time.NewTimer(relayPollWait)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return nil
		case <-h.wake:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
			return nil
		}
	}
}

func (h *RelayHub) ackLocked(id string) bool {
	if id == "" || len(h.queue) == 0 || h.queue[0].ID != id {
		return false
	}
	h.queue[0].Photo = nil
	h.queue[0].Document = nil
	h.queue[0].Audio = nil
	h.queue = h.queue[1:]
	h.delivered++
	return true
}

func validRelayError(raw string) string {
	if strings.TrimSpace(raw) == RelayErrorChatDBAccessDenied {
		return RelayErrorChatDBAccessDenied
	}
	return ""
}

// Status returns only transport health and counts, never a queued recipient
// or message body.
func (h *RelayHub) Status() RelayStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return RelayStatus{Started: h.started, LastPoll: h.lastPoll, Queued: len(h.queue), Delivered: h.delivered, RelayError: h.relayError}
}

func cloneDelivery(in Delivery) Delivery {
	in.Photo = append([]byte(nil), in.Photo...)
	in.Document = append([]byte(nil), in.Document...)
	in.Audio = append([]byte(nil), in.Audio...)
	return in
}

func (h *RelayHub) handleIncoming(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req incomingRequest
	if err := decodeRelayJSON(w, r, &req); err != nil {
		return
	}
	if err := validateIncoming(req.Message); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if h.acceptIncoming(r.Context(), req.Message) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.WriteHeader(http.StatusNoContent) // a safe retry after a lost response
}

func validateIncoming(m Message) error {
	if m.RowID <= 0 || strings.TrimSpace(m.Handle) == "" {
		return errors.New("invalid iMessage relay message")
	}
	if len(m.Text) > 32<<10 || len(m.Image) > relayMaxPhoto {
		return errors.New("iMessage relay message is too large")
	}
	if len(m.Image) > 0 && !strings.HasPrefix(strings.ToLower(m.ImageMIME), "image/") {
		return errors.New("iMessage relay image has invalid MIME type")
	}
	return nil
}

func (h *RelayHub) acceptIncoming(ctx context.Context, m Message) bool {
	h.mu.Lock()
	if m.RowID <= h.lastRowID {
		h.mu.Unlock()
		return false
	}
	if m.GUID != "" {
		if _, seen := h.seenGUID[m.GUID]; seen {
			h.mu.Unlock()
			return false
		}
		h.seenGUID[m.GUID] = struct{}{}
		h.seenGUIDs = append(h.seenGUIDs, m.GUID)
		if len(h.seenGUIDs) > 1024 {
			delete(h.seenGUID, h.seenGUIDs[0])
			h.seenGUIDs = h.seenGUIDs[1:]
		}
	}
	h.lastRowID = m.RowID
	fn := h.incoming
	h.mu.Unlock()
	if fn != nil {
		fn(ctx, m)
	}
	return true
}

func (h *RelayHub) authorized(r *http.Request) bool {
	value := strings.TrimSpace(r.Header.Get("Authorization"))
	scheme, token, ok := strings.Cut(value, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
		return false
	}
	sum := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(sum[:], h.tokenHash[:]) == 1
}

func (h *RelayHub) signalLocked() {
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

func decodeRelayJSON(w http.ResponseWriter, r *http.Request, out any) error {
	r.Body = http.MaxBytesReader(w, r.Body, relayMaxJSON)
	defer r.Body.Close()
	if r.ContentLength == 0 {
		return nil
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(out); err != nil {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "bad JSON", http.StatusBadRequest)
		return errors.New("extra JSON value")
	}
	return nil
}
