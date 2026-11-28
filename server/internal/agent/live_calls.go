package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/livecalls"
)

// liveCallAgent is available only when the server explicitly enables it.
// starter stays nil until the filtered telephony transport is fully wired.
type liveCallAgent struct {
	evidence *livecalls.Evidence
	starter  func(context.Context, string, livecalls.CallRequest) (string, error)
}

// EnableLiveCalls registers only the separate filtered-call tool; it does not
// enable or route the legacy direct-audio path.
func (a *Agent) EnableLiveCalls() {
	if a.liveCalls != nil {
		return
	}
	a.liveCalls = &liveCallAgent{evidence: livecalls.NewEvidence()}
	t := liveCallTool()
	a.toolIndex[t.def.Name] = t
	a.toolDefs = append(a.toolDefs, t.def)
}

// SetLiveCallStarter connects the filtered transport; never use legacy voice.
func (a *Agent) SetLiveCallStarter(f func(context.Context, string, livecalls.CallRequest) (string, error)) {
	if a.liveCalls != nil {
		a.liveCalls.starter = f
	}
}
func (a *Agent) ForgetLiveCallEvidence(owner string) {
	if a.liveCalls != nil {
		a.liveCalls.evidence.ForgetOwner(owner)
	}
}
func (a *Agent) liveCallAllowed(owner string) bool {
	return a.liveCalls != nil && (a.skillGate == nil || a.skillGate(owner, "live_calls"))
}
func liveCallTool() tool {
	return tool{def: claude.Tool{Name: "live_call_business", Description: "Позвонить организации и забронировать столик. Нужны точные дата, время, число людей, имя, название и номер организации. Сервер сам покажет карточку; передачи телефона клиента без отдельного согласия нет.", InputSchema: schema(`{"type":"object","additionalProperties":false,"required":["business","business_phone","booking"],"properties":{"business":{"type":"string"},"business_phone":{"type":"string"},"booking":{"type":"object","additionalProperties":false,"required":["date","time","people","name"],"properties":{"date":{"type":"string","description":"YYYY-MM-DD"},"time":{"type":"string","description":"HH:MM"},"people":{"type":"integer"},"name":{"type":"string"},"phone":{"type":"string"},"phone_consent":{"type":"boolean","description":"предложить передачу телефона в карточке подтверждения"}}}}}`)}, run: runLiveCall}
}
func decodeLiveRequest(raw json.RawMessage) (livecalls.CallRequest, error) {
	var r livecalls.CallRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil {
		return r, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return r, errors.New("invalid live call input")
	}
	return r, nil
}
func runLiveCall(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group != nil || tc.automation || !a.liveCallAllowed(tc.handle) {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] filtered calls are unavailable here")
	}
	r, err := decodeLiveRequest(in)
	if err != nil {
		return nil, err
	}
	if tc.confirmed {
		if a.liveCalls.starter == nil {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] filtered phone calling is not yet available")
		}
		return a.liveCalls.starter(ctx, tc.handle, r)
	}
	human := strings.TrimSpace(tc.userText)
	// Bracketed system/forwarded material is not evidence authored as a direct request.
	if strings.HasPrefix(human, "[") {
		human = ""
	}
	normalized, summary, err := livecalls.Prepare(a.liveCalls.evidence, tc.handle, human, r, tc.now)
	if err != nil {
		return nil, err
	}
	if err = a.ProposePendingAction(ctx, tc, "live_call_business", summary, normalized); err != nil {
		return nil, err
	}
	return map[string]string{"status": "[internal note — do not quote, reply in the user's language] exact call confirmation shown; wait for the person's answer"}, nil
}
