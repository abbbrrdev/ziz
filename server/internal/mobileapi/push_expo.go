package mobileapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

const (
	expoPushEndpoint = "https://exp.host/--/api/v2/push/send"

	// pushBodyMaxRunes caps how much of a message's own text may appear on
	// the lock screen. Anything longer (or empty, for a photo/document/
	// voice note with no safe caption to show) falls back to a generic
	// line instead of a truncated, possibly still-revealing snippet — see
	// docs/architecture/mobile-api.md: "без личных подробностей на экране
	// блокировки".
	pushBodyMaxRunes = 120
)

// ExpoMessage is one entry of Expo's push-send request body —
// https://docs.expo.dev/push-notifications/sending-notifications/.
type ExpoMessage struct {
	To    string            `json:"to"`
	Title string            `json:"title,omitempty"`
	Body  string            `json:"body,omitempty"`
	Sound string            `json:"sound,omitempty"`
	Data  map[string]string `json:"data,omitempty"`
}

// ExpoTicket is one entry of Expo's response, in the same order as the
// request's messages.
type ExpoTicket struct {
	Status  string `json:"status"` // "ok" | "error"
	ID      string `json:"id,omitempty"`
	Message string `json:"message,omitempty"`
	Details struct {
		Error string `json:"error,omitempty"` // "DeviceNotRegistered", "MessageTooBig", …
	} `json:"details"`
}

// PushSender delivers a batch of Expo push messages and reports one ticket
// per message, in the same order. Real traffic goes through ExpoClient;
// tests use a fake.
type PushSender interface {
	Send(ctx context.Context, messages []ExpoMessage) ([]ExpoTicket, error)
}

// ExpoClient is the real PushSender, talking to Expo's push service.
type ExpoClient struct {
	HTTPClient *http.Client
	Endpoint   string // defaults to expoPushEndpoint when empty — tests only
}

func (c *ExpoClient) Send(ctx context.Context, messages []ExpoMessage) ([]ExpoTicket, error) {
	if len(messages) == 0 {
		return nil, nil
	}
	endpoint := c.Endpoint
	if endpoint == "" {
		endpoint = expoPushEndpoint
	}
	body, err := json.Marshal(messages)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := c.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("expo push: status %d", resp.StatusCode)
	}
	var out struct {
		Data []ExpoTicket `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

// PushManager ties the token store to a PushSender — internal/app's router
// needs exactly this one call, after a real (non-captured) send succeeds.
type PushManager struct {
	Store   *PushStore
	Sender  PushSender
	PerHour int
}

// pushBody trims text for the lock screen, or substitutes fallback when
// text is empty or would need truncating — see pushBodyMaxRunes.
func pushBody(text, fallback string) string {
	text = strings.TrimSpace(text)
	if text == "" || utf8.RuneCountInString(text) > pushBodyMaxRunes {
		return fallback
	}
	return text
}

// NotifyOutgoing pushes one notification per device registered to handle,
// for a message Ziz just delivered on its own initiative (never call this
// for a reply the mobile app itself requested — see mobileapi.Capture).
// fallback is the already-translated "Новое сообщение от Ziz"-equivalent
// (internal/i18n key "push.fallback_body"). It reports how many devices
// were actually notified; a nil PushManager, no registered device, the
// hourly budget or the short dedup window all quietly return (0, nil) —
// none of these are errors worth surfacing to the caller.
func (m *PushManager) NotifyOutgoing(ctx context.Context, handle, text, fallback string) (int, error) {
	return m.NotifyChat(ctx, handle, text, fallback, "ziz")
}

// NotifyChat sends an initiative notification targeting a specific chat.
func (m *PushManager) NotifyChat(ctx context.Context, handle, text, fallback, chatID string) (int, error) {
	if m == nil || m.Store == nil || m.Sender == nil {
		return 0, nil
	}
	targets := m.Store.TokensFor(handle)
	if len(targets) == 0 {
		return 0, nil
	}
	if !m.Store.ShouldSend(handle, text) {
		return 0, nil
	}
	ok, err := m.Store.Allow(handle, m.PerHour)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	body := pushBody(text, fallback)
	messages := make([]ExpoMessage, len(targets))
	for i, target := range targets {
		messages[i] = ExpoMessage{To: target.Token, Title: "Ziz", Body: body, Sound: "default", Data: map[string]string{"chatId": chatID}}
	}
	tickets, err := m.Sender.Send(ctx, messages)
	if err != nil {
		return 0, err
	}
	sent := 0
	for i, ticket := range tickets {
		if i >= len(targets) {
			break
		}
		if ticket.Status == "ok" {
			sent++
			continue
		}
		if ticket.Details.Error == "DeviceNotRegistered" {
			_, _ = m.Store.RemoveToken(targets[i].Token)
		}
	}
	return sent, nil
}
