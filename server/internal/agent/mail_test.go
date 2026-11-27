package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/outreach"
)

func testSecretKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

// connectedMail spins up fake OAuth and Gmail servers, connects "tg:1" to
// them, and wires the result into a. Returns the fake Gmail mux so tests can
// add routes.
func connectedMail(t *testing.T, a *Agent, mode, testTo string) *http.ServeMux {
	t.Helper()
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": "https://www.googleapis.com/auth/gmail.readonly https://www.googleapis.com/auth/gmail.compose https://www.googleapis.com/auth/gmail.send",
		})
	}))
	t.Cleanup(oauth.Close)

	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL
	gsvc.RevokeEndpoint = oauth.URL

	raw, err := gsvc.Connect("tg:1", mailScopes)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:] // short /oauth/google/start/<state> link now, not a query param
	if _, _, err := testAgentGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	gmail := httptest.NewServer(mux)
	t.Cleanup(gmail.Close)

	a.SetMail(gsvc, &mail.Client{HTTP: gmail.Client(), BaseURL: gmail.URL}, mode, testTo)
	return mux
}

func TestEmailToolsWithoutMailConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"connect_email", "email_search", "email_read", "email_draft_reply", "email_send_draft", "email_disconnect"} {
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name, Input: json.RawMessage(`{"query":"x","id":"x","message_id":"x","body":"x","draft_id":"x"}`)})
		if !res.IsError || !strings.Contains(res.Content, "set up") {
			t.Fatalf("%s without mail configured = %+v", name, res)
		}
	}
}

func TestConnectEmailReturnsURL(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedMail(t, a, outreach.ModeOff, "")
	// "tg:2" has never connected: should get a fresh connect_url.
	res := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_email", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "connect_url") {
		t.Fatalf("%+v", res)
	}
}

func TestConnectEmailAlreadyConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedMail(t, a, outreach.ModeOff, "")
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_email", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "already_connected") {
		t.Fatalf("%+v", res)
	}
}

func TestEmailSearchAndRead(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	mux := connectedMail(t, a, outreach.ModeOff, "")
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "is:unread" {
			t.Fatalf("q=%q", r.URL.Query().Get("q"))
		}
		json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]string{{"id": "m1"}}})
	})
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1", "threadId": "t1",
			"payload": map[string]any{"headers": []map[string]string{
				{"name": "Subject", "value": "Привет"}, {"name": "From", "value": "Аскар <askar@x.kz>"},
				{"name": "Message-ID", "value": "<m1@x>"},
			}, "mimeType": "text/plain", "body": map[string]string{"data": "aGk"}},
		})
	})

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "email_search", Input: json.RawMessage(`{"query":"is:unread"}`)})
	if res.IsError || !strings.Contains(res.Content, "Привет") {
		t.Fatalf("search: %+v", res)
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "email_read", Input: json.RawMessage(`{"id":"m1"}`)})
	if res.IsError || !strings.Contains(res.Content, "askar@x.kz") {
		t.Fatalf("read: %+v", res)
	}
}

func TestEmailDraftReplyLiveMode(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	mux := connectedMail(t, a, outreach.ModeOff, "")
	var gotRaw string
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "m1", "threadId": "t1", "payload": map[string]any{
			"headers": []map[string]string{{"name": "From", "value": "askar@x.kz"}, {"name": "Subject", "value": "Встреча"}},
		}})
	})
	mux.HandleFunc("POST /drafts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message struct {
				ThreadID string `json:"threadId"`
				Raw      string `json:"raw"`
			} `json:"message"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		gotRaw = in.Message.Raw
		json.NewEncoder(w).Encode(map[string]string{"id": "draft-1"})
	})

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "email_draft_reply",
			Input: json.RawMessage(`{"message_id":"m1","body":"встреча переносится на пятницу"}`)})
	if res.IsError || !strings.Contains(res.Content, "draft_id") {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "test_mode") {
		t.Fatalf("live mode must not mention test_mode: %s", res.Content)
	}
	if !strings.Contains(res.Content, "askar@x.kz") {
		t.Fatalf("preview should show the real recipient: %s", res.Content)
	}
	if gotRaw == "" {
		t.Fatal("draft was never created")
	}
}

func TestEmailDraftReplyTestModeRedirects(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	mux := connectedMail(t, a, outreach.ModeTest, "owner@test.kz")
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "m1", "payload": map[string]any{
			"headers": []map[string]string{{"name": "From", "value": "stranger@x.kz"}, {"name": "Subject", "value": "Привет"}},
		}})
	})
	var gotRaw string
	mux.HandleFunc("POST /drafts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message struct {
				Raw string `json:"raw"`
			} `json:"message"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		gotRaw = in.Message.Raw
		json.NewEncoder(w).Encode(map[string]string{"id": "draft-1"})
	})

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "email_draft_reply",
			Input: json.RawMessage(`{"message_id":"m1","body":"привет"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(res.Content, "test_mode") {
		t.Fatalf("test mode should flag test_mode: %s", res.Content)
	}
	if !strings.Contains(res.Content, "stranger@x.kz") {
		t.Fatalf("preview should still show the real recipient: %s", res.Content)
	}
	rawBytes, err := base64.URLEncoding.DecodeString(gotRaw)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(rawBytes)
	if !strings.Contains(raw, "To: owner@test.kz") {
		t.Fatalf("test mode must actually send to ZIZ_MAIL_TEST_TO: %s", raw)
	}
	if !strings.Contains(raw, "stranger@x.kz") {
		t.Fatalf("test mode body should name the real recipient: %s", raw)
	}
}

// TestEmailSendDraft also covers docs/security-audit-2026-11.md #9:
// email_send_draft is pending-gated, so calling it must not send anything
// by itself — only RunConfirmedTool, standing in for internal/app's
// resolution of a verified Да, does.
func TestEmailSendDraft(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	mux := connectedMail(t, a, outreach.ModeOff, "")
	var got string
	mux.HandleFunc("POST /drafts/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		json.NewDecoder(r.Body).Decode(&in)
		got = in.ID
	})
	a.rememberMailDraft("draft-1", mailDraftPreview{To: "aigul@x.kz", Subject: "Re: встреча", Body: "буду в 15:00"})
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)

	shown := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "email_send_draft", Input: json.RawMessage(`{"draft_id":"draft-1"}`)})
	if shown.IsError || len(gate.calls) != 1 || !strings.Contains(gate.calls[0].summary, "aigul@x.kz") {
		t.Fatalf("shown=%+v calls=%+v", shown, gate.calls)
	}
	if got != "" {
		t.Fatal("nothing must be sent before a verified Да")
	}

	if _, err := a.RunConfirmedTool(context.Background(), "email_send_draft", "tg:1", "", gate.calls[0].args); err != nil {
		t.Fatal(err)
	}
	if got != "draft-1" {
		t.Fatalf("got=%q", got)
	}
}

func TestEmailDisconnectAndSetMailNotify(t *testing.T) {
	a, st := newTestAgent(t, &scriptedLLM{})
	connectedMail(t, a, outreach.ModeOff, "")
	_ = st.SetMailNotify("tg:1", true)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "set_mail_notify", Input: json.RawMessage(`{"on":false}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if st.User("tg:1", 0).MailNotify {
		t.Fatal("should be off")
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "email_disconnect", Input: json.RawMessage(`{}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if a.google.Connected("tg:1") {
		t.Fatal("should be disconnected")
	}
}
