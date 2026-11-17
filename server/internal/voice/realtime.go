package voice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/rauan/ziz/internal/redact"
	"github.com/rauan/ziz/internal/ws"
)

// realtime is a session with the OpenAI Realtime API: G.711 audio in and
// out (no resampling needed), server-side turn detection, transcripts and
// function calls.
type realtime struct {
	ws *ws.Conn
}

type rtEvent struct {
	Type       string          `json:"type"`
	Delta      string          `json:"delta"`
	Transcript string          `json:"transcript"`
	Name       string          `json:"name"`
	CallID     string          `json:"call_id"`
	Arguments  string          `json:"arguments"`
	Error      json.RawMessage `json:"error"`
}

type rtConfig struct {
	URL          string // wss://api.openai.com/v1/realtime
	Key, Model   string
	Voice        string
	Instructions string
	Tools        []map[string]any
}

func dialRealtime(ctx context.Context, c rtConfig, pt int) (*realtime, error) {
	u := c.URL + "?model=" + url.QueryEscape(c.Model)
	dctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ws, err := ws.Dial(dctx, u, http.Header{"Authorization": {"Bearer " + c.Key}})
	if err != nil {
		return nil, fmt.Errorf("realtime: %w", redact.Secret(err, c.Key))
	}
	format := "audio/pcmu"
	if pt == 8 {
		format = "audio/pcma"
	}
	update := map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"type":              "realtime",
			"model":             c.Model,
			"instructions":      c.Instructions,
			"output_modalities": []string{"audio"},
			"audio": map[string]any{
				"input": map[string]any{
					"format":        map[string]any{"type": format},
					"transcription": map[string]any{"model": "gpt-4o-transcribe", "language": "ru"},
					// phone lines: plain VAD reacts faster and more predictably than semantic_vad
					"turn_detection": map[string]any{"type": "server_vad", "silence_duration_ms": 500, "prefix_padding_ms": 300},
				},
				"output": map[string]any{
					"format": map[string]any{"type": format},
					"voice":  c.Voice,
				},
			},
			"tools":       c.Tools,
			"tool_choice": "auto",
		},
	}
	r := &realtime{ws: ws}
	if err := r.send(update); err != nil {
		ws.Close()
		return nil, err
	}
	return r, nil
}

func (r *realtime) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return r.ws.WriteText(b)
}

// SetCodec switches input and output to A-law (8) or μ-law (0) — used when
// the session was opened during ringing, before the codec was known.
func (r *realtime) SetCodec(pt int) error {
	format := "audio/pcmu"
	if pt == 8 {
		format = "audio/pcma"
	}
	f := map[string]any{"type": format}
	return r.send(map[string]any{"type": "session.update", "session": map[string]any{"type": "realtime",
		"audio": map[string]any{"input": map[string]any{"format": f}, "output": map[string]any{"format": f}}}})
}

// Audio streams caller audio to the model.
func (r *realtime) Audio(g711 []byte) error {
	return r.send(map[string]any{"type": "input_audio_buffer.append", "audio": base64.StdEncoding.EncodeToString(g711)})
}

// Respond asks the model to speak now (e.g. greet first).
func (r *realtime) Respond() error { return r.send(map[string]any{"type": "response.create"}) }

// UserText injects a text note into the conversation (e.g. «клиент не взял
// трубку — извинись перед оператором») and optionally asks the model to
// speak right away.
func (r *realtime) UserText(text string, speak bool) error {
	err := r.send(map[string]any{"type": "conversation.item.create",
		"item": map[string]any{"type": "message", "role": "user",
			"content": []map[string]any{{"type": "input_text", "text": text}}}})
	if err == nil && speak {
		err = r.Respond()
	}
	return err
}

// ToolResult returns a function call's output to the model.
func (r *realtime) ToolResult(callID, output string, speak bool) error {
	err := r.send(map[string]any{"type": "conversation.item.create",
		"item": map[string]any{"type": "function_call_output", "call_id": callID, "output": output}})
	if err == nil && speak {
		err = r.Respond()
	}
	return err
}

// Events reads server events until the connection ends.
func (r *realtime) Events(ctx context.Context) <-chan rtEvent {
	ch := make(chan rtEvent, 64)
	go func() {
		defer close(ch)
		for {
			msg, err := r.ws.ReadMessage()
			if err != nil {
				return
			}
			var e rtEvent
			if json.Unmarshal(msg, &e) != nil {
				continue
			}
			select {
			case ch <- e:
			case <-ctx.Done():
				return
			}
		}
	}()
	return ch
}

func (r *realtime) Close() { r.ws.Close() }
