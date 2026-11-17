package imessage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// RelayConfig configures the small process that runs on the Mac signed in to
// Messages. StatePath contains only its last chat.db ROWID and an outbound ack.
type RelayConfig struct {
	Bridge    *Bridge
	Server    string
	Token     string
	StatePath string
	Interval  time.Duration
	Log       *slog.Logger
	HTTP      *http.Client
}

// RunRelay keeps inbound chat.db polling and outbound long-poll delivery
// alive independently. Both loops retry transport failures until ctx ends.
func RunRelay(ctx context.Context, cfg RelayConfig) error {
	if cfg.Bridge == nil {
		return errors.New("iMessage relay needs a bridge")
	}
	if strings.TrimSpace(cfg.Token) == "" {
		return errors.New("iMessage relay token is empty")
	}
	base, err := relayServerURL(cfg.Server)
	if err != nil {
		return err
	}
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	if cfg.HTTP == nil {
		cfg.HTTP = &http.Client{}
	}
	health := &relayHealth{}
	if err := cfg.Bridge.Check(ctx); err != nil {
		if code := relayErrorCode(err); code == "" {
			return err
		} else {
			health.set(code)
			cfg.Log.Warn("imessage relay chat.db unavailable; keeping heartbeat alive", "err", err)
		}
	}
	state, err := openRelayState(cfg.StatePath)
	if err != nil {
		return err
	}
	needsSeed := state.Cursor() == 0
	client := relayClient{base: base, token: cfg.Token, http: cfg.HTTP}
	go relayIncomingLoop(ctx, cfg, state, client, health, needsSeed)
	return relayOutgoingLoop(ctx, cfg, state, client, health)
}

func relayServerURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("--server must be an http(s) URL without a path")
	}
	return u.String(), nil
}

type relayClient struct {
	base  string
	token string
	http  *http.Client
}

func (c relayClient) poll(ctx context.Context, ack, relayError string) (*Delivery, error) {
	var response pollResponse
	if err := c.post(ctx, "/imessage/poll", pollRequest{Ack: ack, RelayError: relayError}, &response); err != nil {
		return nil, err
	}
	return response.Message, nil
}

func (c relayClient) incoming(ctx context.Context, message Message) error {
	return c.post(ctx, "/imessage/incoming", incomingRequest{Message: message}, nil)
}

func (c relayClient) post(ctx context.Context, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(b))
	if err != nil {
		return redact.Secret(err, c.token)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return redact.Secret(err, c.token)
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("relay server returned %s", resp.Status)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, relayMaxJSON)).Decode(out); err != nil {
		return fmt.Errorf("decode relay response: %w", err)
	}
	return nil
}

func relayIncomingLoop(ctx context.Context, cfg RelayConfig, state *relayState, client relayClient, health *relayHealth, needsSeed bool) {
	for ctx.Err() == nil {
		if needsSeed {
			cursor, err := cfg.Bridge.MaxRowID(ctx)
			if err != nil {
				health.observe(err)
				cfg.Log.Warn("imessage relay incoming retry", "err", err)
				if !relayWait(ctx, 3*time.Second) {
					return
				}
				continue
			}
			if err := state.SetCursor(cursor); err != nil {
				cfg.Log.Warn("imessage relay incoming retry", "err", err)
				if !relayWait(ctx, 3*time.Second) {
					return
				}
				continue
			}
			health.clear()
			needsSeed = false
		}
		messages, err := cfg.Bridge.ReadSince(ctx, state.Cursor())
		if err == nil {
			health.clear()
		} else {
			health.observe(err)
		}
		if err == nil {
			for _, message := range messages {
				if err = client.incoming(ctx, message); err != nil {
					break
				}
				if err = state.SetCursor(message.RowID); err != nil {
					break
				}
			}
		}
		if err != nil && ctx.Err() == nil {
			cfg.Log.Warn("imessage relay incoming retry", "err", err)
			if !relayWait(ctx, 3*time.Second) {
				return
			}
			continue
		}
		if len(messages) == 50 {
			continue
		}
		if !relayWait(ctx, cfg.Interval) {
			return
		}
	}
}

func relayOutgoingLoop(ctx context.Context, cfg RelayConfig, state *relayState, client relayClient, health *relayHealth) error {
	for ctx.Err() == nil {
		ack := state.Ack()
		pollCtx, cancel := context.WithTimeout(ctx, relayPollWait+10*time.Second)
		delivery, err := client.poll(pollCtx, ack, health.code())
		cancel()
		if err != nil {
			cfg.Log.Warn("imessage relay outgoing retry", "err", err)
			if !relayWait(ctx, 3*time.Second) {
				break
			}
			continue
		}
		if ack != "" {
			if err := state.ClearAck(ack); err != nil {
				return err
			}
		}
		if delivery == nil {
			continue
		}
		if err := sendDelivery(ctx, cfg.Bridge, *delivery); err != nil {
			cfg.Log.Warn("imessage relay send retry", "err", err)
			if !relayWait(ctx, 3*time.Second) {
				break
			}
			continue
		}
		if err := state.SetAck(delivery.ID); err != nil {
			return err
		}
	}
	return nil
}

// relayHealth is shared only between the Mac's reader and its poll loop. The
// server receives one fixed code, never the original local error text.
type relayHealth struct {
	mu    sync.Mutex
	error string
}

func (h *relayHealth) observe(err error) {
	if code := relayErrorCode(err); code != "" {
		h.set(code)
	}
}

func (h *relayHealth) set(code string) {
	h.mu.Lock()
	h.error = code
	h.mu.Unlock()
}

func (h *relayHealth) clear() {
	h.mu.Lock()
	h.error = ""
	h.mu.Unlock()
}

func (h *relayHealth) code() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.error
}

func relayErrorCode(err error) string {
	if err == nil {
		return ""
	}
	text := strings.ToLower(err.Error())
	for _, marker := range []string{"authorization denied", "not authorized", "permission denied", "operation not permitted", "access denied"} {
		if strings.Contains(text, marker) {
			return RelayErrorChatDBAccessDenied
		}
	}
	return ""
}

func sendDelivery(ctx context.Context, bridge *Bridge, d Delivery) error {
	if d.GroupID != "" {
		if len(d.Photo) > 0 || len(d.Document) > 0 || len(d.Audio) > 0 {
			return errors.New("iMessage group attachments are unsupported")
		}
		return bridge.SendGroup(ctx, d.GroupID, d.Text)
	}
	if len(d.Document) > 0 {
		return bridge.SendDocument(ctx, d.To, d.DocumentName, d.Document)
	}
	if len(d.Audio) > 0 {
		return bridge.SendAudio(ctx, d.To, d.AudioName, d.Audio)
	}
	if len(d.Photo) > 0 {
		return bridge.SendPhoto(ctx, d.To, d.Photo, d.Text)
	}
	return bridge.Send(ctx, d.To, d.Text)
}

func relayWait(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

type relayDiskState struct {
	Cursor int64  `json:"cursor"`
	Ack    string `json:"ack,omitempty"`
}

type relayState struct {
	mu   sync.Mutex
	path string
	disk relayDiskState
}

func openRelayState(path string) (*relayState, error) {
	if path == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(base, "Ziz", "imessage-relay.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	s := &relayState{path: path}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("parse relay state: %w", err)
	}
	return s, nil
}

func (s *relayState) Cursor() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disk.Cursor
}

func (s *relayState) Ack() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.disk.Ack
}

func (s *relayState) SetCursor(cursor int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cursor <= s.disk.Cursor {
		return nil
	}
	s.disk.Cursor = cursor
	return s.saveLocked()
}

func (s *relayState) SetAck(ack string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disk.Ack = ack
	return s.saveLocked()
}

func (s *relayState) ClearAck(ack string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.Ack != ack {
		return nil
	}
	s.disk.Ack = ""
	return s.saveLocked()
}

func (s *relayState) saveLocked() error {
	b, err := json.Marshal(s.disk)
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
