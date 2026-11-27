package mail

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testClient(t *testing.T, mux *http.ServeMux) *Client {
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &Client{HTTP: srv.Client(), BaseURL: srv.URL}
}

func TestSearch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "from:kaspi.kz" {
			t.Fatalf("q=%q", r.URL.Query().Get("q"))
		}
		json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]string{{"id": "m1", "threadId": "t1"}}})
	})
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("format") != "metadata" {
			t.Fatalf("format=%q", r.URL.Query().Get("format"))
		}
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1", "threadId": "t1", "snippet": "привет", "labelIds": []string{"INBOX"},
			"internalDate": "1700000000000",
			"payload": map[string]any{"headers": []map[string]string{
				{"name": "Subject", "value": "Тема"},
				{"name": "From", "value": "a@b.kz"},
			}},
		})
	})
	c := testClient(t, mux)
	got, err := c.Search(context.Background(), "tok", "from:kaspi.kz", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Subject != "Тема" || got[0].From != "a@b.kz" || got[0].ThreadID != "t1" {
		t.Fatalf("%+v", got)
	}
}

func TestGetPlainTextPreferredOverHTML(t *testing.T) {
	plain := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte("hello plain"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1", "threadId": "t1",
			"payload": map[string]any{
				"mimeType": "multipart/alternative",
				"headers":  []map[string]string{{"name": "Message-ID", "value": "<abc@x>"}},
				"parts": []map[string]any{
					{"mimeType": "text/html", "body": map[string]string{"data": base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte("<b>hi</b>"))}},
					{"mimeType": "text/plain", "body": map[string]string{"data": plain}},
				},
			},
		})
	})
	c := testClient(t, mux)
	got, err := c.Get(context.Background(), "tok", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Body != "hello plain" {
		t.Fatalf("body=%q", got.Body)
	}
	if got.MessageID != "<abc@x>" {
		t.Fatalf("message-id=%q", got.MessageID)
	}
}

func TestGetFallsBackToHTMLAndSkipsAttachments(t *testing.T) {
	html := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte("<p>Hello <b>world</b></p>"))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"id": "m1",
			"payload": map[string]any{
				"parts": []map[string]any{
					{"mimeType": "application/pdf", "filename": "invoice.pdf", "body": map[string]string{"data": "ignored"}},
					{"mimeType": "text/html", "body": map[string]string{"data": html}},
				},
			},
		})
	})
	c := testClient(t, mux)
	got, err := c.Get(context.Background(), "tok", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(got.Body, "<") {
		t.Fatalf("HTML tags leaked: %q", got.Body)
	}
	if !strings.Contains(got.Body, "Hello") || !strings.Contains(got.Body, "world") {
		t.Fatalf("body=%q", got.Body)
	}
}

func TestGetTruncatesLongBody(t *testing.T) {
	long := strings.Repeat("a", maxBodyChars+500)
	data := base64.URLEncoding.WithPadding(base64.NoPadding).EncodeToString([]byte(long))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /messages/m1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "m1", "payload": map[string]any{
			"mimeType": "text/plain", "body": map[string]string{"data": data},
		}})
	})
	c := testClient(t, mux)
	got, err := c.Get(context.Background(), "tok", "m1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Body) > maxBodyChars+100 {
		t.Fatalf("body not truncated: %d chars", len(got.Body))
	}
	if !strings.Contains(got.Body, "обрезано") {
		t.Fatalf("missing truncation note: %q", got.Body[len(got.Body)-60:])
	}
}

func TestCreateDraftHeaders(t *testing.T) {
	var gotRaw string
	var gotThread string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /drafts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message struct {
				ThreadID string `json:"threadId"`
				Raw      string `json:"raw"`
			} `json:"message"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		gotRaw, gotThread = in.Message.Raw, in.Message.ThreadID
		json.NewEncoder(w).Encode(map[string]string{"id": "draft-1"})
	})
	c := testClient(t, mux)
	id, err := c.CreateDraft(context.Background(), "tok", Draft{
		To: "ask@ar.kz", Subject: "встреча", Body: "перенесём на пятницу",
		ThreadID: "t1", InReplyTo: "<orig@x>", References: "<older@x>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "draft-1" {
		t.Fatalf("id=%q", id)
	}
	if gotThread != "t1" {
		t.Fatalf("threadId=%q", gotThread)
	}
	raw, err := base64.URLEncoding.DecodeString(gotRaw)
	if err != nil {
		t.Fatal(err)
	}
	msg := string(raw)
	if !strings.Contains(msg, "To: ask@ar.kz") {
		t.Fatalf("missing To: %s", msg)
	}
	if !strings.Contains(msg, "In-Reply-To: <orig@x>") {
		t.Fatalf("missing In-Reply-To: %s", msg)
	}
	if !strings.Contains(msg, "References: <older@x> <orig@x>") {
		t.Fatalf("References should carry forward and append In-Reply-To: %s", msg)
	}
	if !strings.Contains(msg, "Subject: =?UTF-8?B?") {
		t.Fatalf("Cyrillic subject should be RFC2047-encoded: %s", msg)
	}
	if !strings.Contains(msg, "перенесём на пятницу") {
		t.Fatalf("body missing: %s", msg)
	}
}

func TestCreateDraftAddsRePrefixOnce(t *testing.T) {
	var gotRaw string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /drafts", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Message struct {
				Raw string `json:"raw"`
			} `json:"message"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		gotRaw = in.Message.Raw
		json.NewEncoder(w).Encode(map[string]string{"id": "d1"})
	})
	c := testClient(t, mux)
	if _, err := c.CreateDraft(context.Background(), "tok", Draft{Subject: "Re: hi", Body: "ok"}); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.URLEncoding.DecodeString(gotRaw)
	if strings.Count(string(raw), "Re:") != 1 {
		t.Fatalf("subject should not double the Re: prefix: %s", raw)
	}
}

func TestSendDraft(t *testing.T) {
	var got string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /drafts/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ ID string }
		json.NewDecoder(r.Body).Decode(&in)
		got = in.ID
	})
	c := testClient(t, mux)
	if err := c.SendDraft(context.Background(), "tok", "draft-1"); err != nil {
		t.Fatal(err)
	}
	if got != "draft-1" {
		t.Fatalf("got %q", got)
	}
}

func TestHistoryPagination(t *testing.T) {
	calls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("GET /history", func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Query().Get("pageToken") == "" {
			json.NewEncoder(w).Encode(map[string]any{
				"history":       []map[string]any{{"messagesAdded": []map[string]any{{"message": map[string]string{"id": "m1"}}}}},
				"historyId":     "200",
				"nextPageToken": "p2",
			})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"history":   []map[string]any{{"messagesAdded": []map[string]any{{"message": map[string]string{"id": "m2"}}}}},
			"historyId": "201",
		})
	})
	c := testClient(t, mux)
	ids, newID, err := c.History(context.Background(), "tok", "100")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 pages, got %d calls", calls)
	}
	if newID != "201" {
		t.Fatalf("newID=%q", newID)
	}
	if len(ids) != 2 || ids[0] != "m1" || ids[1] != "m2" {
		t.Fatalf("ids=%v", ids)
	}
}

func TestProfile(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"emailAddress": "me@gmail.com", "historyId": "999"})
	})
	c := testClient(t, mux)
	hid, email, err := c.Profile(context.Background(), "tok")
	if err != nil {
		t.Fatal(err)
	}
	if hid != "999" || email != "me@gmail.com" {
		t.Fatalf("got %q %q", hid, email)
	}
}

func TestErrorStatusSurfacedWithoutProviderBodyOrMessageID(t *testing.T) {
	const providerSecret = "provider-detail-should-not-escape"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /profile", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(providerSecret))
	})
	mux.HandleFunc("GET /messages", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"messages": []map[string]string{{"id": "private-message-id"}}})
	})
	mux.HandleFunc("GET /messages/private-message-id", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		w.Write([]byte(providerSecret))
	})
	c := testClient(t, mux)
	if _, _, err := c.Profile(context.Background(), "bad"); err == nil || strings.Contains(err.Error(), providerSecret) {
		t.Fatalf("profile error=%v; must not expose provider body", err)
	}
	if _, err := c.Search(context.Background(), "bad", "", 1); err == nil || strings.Contains(err.Error(), providerSecret) || strings.Contains(err.Error(), "private-message-id") {
		t.Fatalf("search error=%v; must not expose body or message id", err)
	}
}
