package telegram

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

func TestPollAndSend(t *testing.T) {
	now := time.Now().Unix()
	var mu sync.Mutex
	var offsets []float64
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/botTOKEN/getUpdates"):
			offsets = append(offsets, body["offset"].(float64))
			if len(offsets) > 1 {
				w.Write([]byte(`{"ok":true,"result":[]}`))
				return
			}
			w.Write([]byte(`{"ok":true,"result":[
				{"update_id":10,"message":{"date":` + itoa(now-3600) + `,"text":"старое","chat":{"id":1,"type":"private"},"from":{"id":1}}},
				{"update_id":11,"message":{"date":` + itoa(now) + `,"text":"в группе","chat":{"id":-5,"type":"group"},"from":{"id":1}}},
				{"update_id":12,"message":{"date":` + itoa(now) + `,"chat":{"id":1,"type":"private"},"from":{"id":1}}},
				{"update_id":13,"message":{"date":` + itoa(now) + `,"text":"хочу в кино","chat":{"id":42,"type":"private"},"from":{"id":42,"username":"rauan","first_name":"Рауан"}}}
			]}`))
		case strings.HasSuffix(r.URL.Path, "/sendMessage"):
			sent = append(sent, body)
			w.Write([]byte(`{"ok":true,"result":{}}`))
		default:
			w.Write([]byte(`{"ok":false,"error_code":404,"description":"Not Found"}`))
		}
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-10*time.Minute)) {
		got = append(got, m)
		break
	}
	if len(got) != 1 || got[0].ChatID != 42 || got[0].Username != "rauan" || got[0].Text != "хочу в кино" {
		t.Fatalf("got %+v", got)
	}

	long := strings.Repeat("я", 3000) // 6000 bytes → two messages
	if err := c.Send(context.Background(), 42, long); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 || sent[0]["chat_id"].(float64) != 42 {
		t.Fatalf("sent %d messages", len(sent))
	}
	for _, s := range sent {
		if !utf8.ValidString(s["text"].(string)) {
			t.Fatal("split broke UTF-8")
		}
	}
}

func TestPollParsesTelegramBusinessUpdates(t *testing.T) {
	now := time.Now().Unix()
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		allowed, _ := body["allowed_updates"].([]any)
		if !slices.ContainsFunc(allowed, func(v any) bool { return v == "business_message" }) || !slices.ContainsFunc(allowed, func(v any) bool { return v == "deleted_business_messages" }) {
			t.Errorf("business updates missing from allowed_updates: %#v", allowed)
		}
		calls++
		if calls > 1 {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{}})
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"business_connection":{"id":"c1","user":{"id":42},"user_chat_id":43,"date":` + itoa(now) + `,"can_reply":true,"is_enabled":true}},
			{"update_id":2,"business_message":{"business_connection_id":"c1","message_id":9,"date":` + itoa(now) + `,"text":"привет","chat":{"id":77,"type":"private"},"from":{"id":77,"first_name":"Аня"}}},
			{"update_id":3,"deleted_business_messages":{"business_connection_id":"c1","chat":{"id":77,"type":"private"},"message_ids":[9]}}
		]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		got = append(got, m)
		if len(got) == 3 {
			break
		}
	}
	if len(got) != 3 || got[0].BusinessConnection == nil || got[0].BusinessConnection.UserChatID != 43 || got[1].BusinessConnectionID != "c1" || got[1].Text != "привет" || len(got[2].BusinessDeletedIDs) != 1 {
		t.Fatalf("business updates = %#v", got)
	}
}

func TestSendBusinessMessageUsesConnectionID(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/sendMessage") {
			t.Errorf("path=%s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{}})
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	if err := c.SendBusinessMessage(context.Background(), 77, "c1", "привет"); err != nil {
		t.Fatal(err)
	}
	if got["chat_id"] != float64(77) || got["business_connection_id"] != "c1" {
		t.Fatalf("sendMessage = %#v", got)
	}
}

func TestSendFallsBackToPlainTextAfterEntityParseError(t *testing.T) {
	var sent []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body)
		if len(sent) == 1 {
			_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: can't parse entities"}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	if err := c.Send(context.Background(), 42, "**важно**"); err != nil {
		t.Fatal(err)
	}
	if len(sent) != 2 {
		t.Fatalf("sent %d requests, want 2", len(sent))
	}
	if got := sent[0]["parse_mode"]; got != "HTML" {
		t.Fatalf("first parse_mode = %v, want HTML", got)
	}
	if _, ok := sent[1]["parse_mode"]; ok {
		t.Fatalf("plain fallback retained parse_mode: %#v", sent[1])
	}
	if got := sent[1]["text"]; got != "важно" {
		t.Fatalf("fallback text = %q, want plain", got)
	}
}

func TestPollParsesVoiceAndAudio(t *testing.T) {
	now := time.Now().Unix()
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		calls++
		if calls > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"message":{"date":` + itoa(now) + `,"voice":{"file_id":"v1","mime_type":"audio/ogg","duration":7},"chat":{"id":1,"type":"private"},"from":{"id":1}}},
			{"update_id":2,"message":{"date":` + itoa(now) + `,"audio":{"file_id":"a1","mime_type":"audio/mpeg","duration":200},"chat":{"id":2,"type":"private"},"from":{"id":2}}}
		]}`))
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-10*time.Minute)) {
		got = append(got, m)
		if len(got) == 2 {
			break
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(got), got)
	}
	v, a := got[0], got[1]
	if v.Voice == nil || v.Voice.FileID != "v1" || v.Voice.MIME != "audio/ogg" || v.Voice.Duration != 7*time.Second {
		t.Fatalf("voice: %+v", v.Voice)
	}
	if a.Voice == nil || a.Voice.FileID != "a1" || a.Voice.MIME != "audio/mpeg" || a.Voice.Duration != 200*time.Second {
		t.Fatalf("audio: %+v", a.Voice)
	}
}

func TestPollParsesPhotoAndImageDocument(t *testing.T) {
	now := time.Now().Unix()
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		calls++
		if calls > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"message":{"date":` + itoa(now) + `,"caption":"чек","photo":[{"file_id":"small","width":90,"height":90},{"file_id":"large","width":1280,"height":900}],"chat":{"id":1,"type":"private"},"from":{"id":1}}},
			{"update_id":2,"message":{"date":` + itoa(now) + `,"caption":"квитанция","document":{"file_id":"doc","mime_type":"image/png"},"chat":{"id":2,"type":"private"},"from":{"id":2}}}
		]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		got = append(got, m)
		if len(got) == 2 {
			break
		}
	}
	if len(got) != 2 || got[0].Photo == nil || got[0].Photo.FileID != "large" || got[0].Photo.MIME != "image/jpeg" || got[0].Text != "чек" || got[1].Photo == nil || got[1].Photo.FileID != "doc" || got[1].Photo.MIME != "image/png" {
		t.Fatalf("photos = %#v", got)
	}
}

func TestPollParsesPDFDocumentWithoutDownloadingIt(t *testing.T) {
	now := time.Now().Unix()
	called := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		called++
		if called > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[{"update_id":1,"message":{"date":` + itoa(now) + `,"caption":"за квартал","document":{"file_id":"pdf","mime_type":"application/pdf","file_name":"kaspi.pdf"},"chat":{"id":1,"type":"private"},"from":{"id":1}}}]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for got := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		if got.Document == nil || got.Document.FileID != "pdf" || got.Document.FileName != "kaspi.pdf" || got.Text != "за квартал" {
			t.Fatalf("document = %#v", got)
		}
		return
	}
	t.Fatal("PDF document was not delivered")
}

func TestPollParsesGroupReplyAndPollAnswer(t *testing.T) {
	now := time.Now().Unix()
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		calls++
		if calls > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"message":{"message_id":11,"date":` + itoa(now) + `,"text":"@ziz привет","reply_to_message":{"message_id":9,"text":"прошлый ответ","from":{"is_bot":true}},"chat":{"id":-5,"type":"supergroup"},"from":{"id":42,"first_name":"Рауан"}}},
			{"update_id":2,"poll_answer":{"poll_id":"poll-1","user":{"id":42,"first_name":"Рауан"},"option_ids":[1]}}
		]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL, c.IncludeGroups = srv.URL, true
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		got = append(got, m)
		if len(got) == 2 {
			break
		}
	}
	if len(got) != 2 || !got[0].ReplyToBot || got[0].MessageID != 11 || got[1].PollAnswer == nil || got[1].PollAnswer.PollID != "poll-1" || got[1].PollAnswer.OptionIDs[0] != 1 {
		t.Fatalf("messages = %#v", got)
	}
}

func TestDownloadFile(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getFile"):
			w.Write([]byte(`{"ok":true,"result":{"file_id":"v1","file_unique_id":"u1","file_size":9,"file_path":"voice/file_0.oga"}}`))
		case strings.Contains(r.URL.Path, "/file/botTOKEN/voice/file_0.oga"):
			w.Write([]byte("oggbytes!"))
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	data, err := c.DownloadFile(context.Background(), "v1")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "oggbytes!" {
		t.Fatalf("data = %q", data)
	}
}

func TestDownloadFileNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: file not found"}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	if _, err := c.DownloadFile(context.Background(), "missing"); err == nil {
		t.Fatal("expected error")
	}
}

func TestAPIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		w.Write([]byte(`{"ok":false,"error_code":401,"description":"Unauthorized"}`))
	}))
	defer srv.Close()
	c := New("bad", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL
	if _, err := c.Me(context.Background()); err == nil || !strings.Contains(err.Error(), "Unauthorized") {
		t.Fatalf("err = %v", err)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestSendWidgetSendsFieldsAndParsesMessageID(t *testing.T) {
	var method string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{"message_id":55}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	id, err := c.SendWidget(context.Background(), 1, "<html>x</html>", 320, 240, `{"s":1}`, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if id != 55 {
		t.Fatalf("message id = %d, want 55", id)
	}
	if !strings.HasSuffix(method, "/sendWidget") {
		t.Fatalf("method = %s", method)
	}
	if sent["html"] != "<html>x</html>" || sent["width"] != 320.0 || sent["height"] != 240.0 ||
		sent["chat_data"] != `{"s":1}` || sent["allow_queries"] != true {
		t.Fatalf("sent = %#v", sent)
	}
	if _, has := sent["public_data"]; has {
		t.Fatalf("empty public_data must be omitted: %#v", sent)
	}
}

func TestEditWidgetDataSendsChatAndMessageID(t *testing.T) {
	var method string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	if err := c.EditWidgetData(context.Background(), 1, 55, `{"s":2}`, `{"p":1}`); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(method, "/editMessageWidgetData") {
		t.Fatalf("method = %s", method)
	}
	if sent["chat_id"] != 1.0 || sent["message_id"] != 55.0 || sent["chat_data"] != `{"s":2}` || sent["public_data"] != `{"p":1}` {
		t.Fatalf("sent = %#v", sent)
	}
}

func TestAnswerWidgetQuerySendsID(t *testing.T) {
	var method string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	if err := c.AnswerWidgetQuery(context.Background(), "wq1", "ok"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(method, "/answerWidgetQuery") {
		t.Fatalf("method = %s", method)
	}
	if sent["widget_query_id"] != "wq1" || sent["data"] != "ok" {
		t.Fatalf("sent = %#v", sent)
	}
}

func TestPollParsesWidgetQuery(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		calls++
		if calls > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"widget_query":{"id":"wq1","message_id":55,"data":"opt:a1","chat":{"id":42,"type":"private"},"from":{"id":42,"first_name":"Рауан"}}}
		]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		got = append(got, m)
		break
	}
	if len(got) != 1 || got[0].ChatID != 42 || got[0].WidgetQueryID != "wq1" || got[0].WidgetData != "opt:a1" || got[0].WidgetMessageID != 55 {
		t.Fatalf("got %+v", got)
	}
}

func TestSendCardBuildsInlineKeyboard(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	rows := [][]InlineButton{{{Text: "Выбрать 1", Data: "opt:a1"}, {Text: "🎟 Билеты", URL: "https://kino.kz/x"}}}
	if err := c.SendCard(context.Background(), 1, "**Дюна**", rows); err != nil {
		t.Fatal(err)
	}
	markup, ok := sent["reply_markup"].(map[string]any)
	if !ok {
		t.Fatalf("no reply_markup: %#v", sent)
	}
	keyboard := markup["inline_keyboard"].([]any)[0].([]any)
	first := keyboard[0].(map[string]any)
	if first["callback_data"] != "opt:a1" {
		t.Fatalf("button 1 = %#v", first)
	}
	second := keyboard[1].(map[string]any)
	if second["url"] != "https://kino.kz/x" {
		t.Fatalf("button 2 = %#v", second)
	}
	if text, _ := sent["text"].(string); !strings.Contains(text, "<b>Дюна</b>") {
		t.Fatalf("text not rendered as HTML: %v", sent["text"])
	}
}

func TestClearMessageButtonsEditsInlineKeyboard(t *testing.T) {
	var method string
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method = r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	if err := c.ClearMessageButtons(context.Background(), 42, 9); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(method, "/editMessageReplyMarkup") || sent["chat_id"] != 42.0 || sent["message_id"] != 9.0 {
		t.Fatalf("request = %s %#v", method, sent)
	}
	markup, ok := sent["reply_markup"].(map[string]any)
	if !ok || markup["inline_keyboard"] == nil {
		t.Fatalf("reply_markup = %#v", sent["reply_markup"])
	}
}

func TestAnswerCallbackAlertSetsShowAlert(t *testing.T) {
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		w.Write([]byte(`{"ok":true,"result":{}}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL

	if err := c.AnswerCallbackAlert(context.Background(), "cb1", "это выбор для Ани"); err != nil {
		t.Fatal(err)
	}
	if sent["show_alert"] != true || sent["text"] != "это выбор для Ани" {
		t.Fatalf("sent = %#v", sent)
	}
}

func TestPollYieldsPrivateCallbackButNotGroupCallbackWithoutIncludeGroups(t *testing.T) {
	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/getUpdates") {
			w.Write([]byte(`{"ok":true,"result":{}}`))
			return
		}
		calls++
		if calls > 1 {
			w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		w.Write([]byte(`{"ok":true,"result":[
			{"update_id":1,"callback_query":{"id":"cb1","data":"opt:a1","message":{"chat":{"id":42,"type":"private"}},"from":{"id":42,"first_name":"Рауан"}}},
			{"update_id":2,"callback_query":{"id":"cb2","data":"opt:a2","message":{"chat":{"id":-5,"type":"group"}},"from":{"id":7,"first_name":"Бек"}}}
		]}`))
	}))
	defer srv.Close()
	c := New("TOKEN", slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = srv.URL // IncludeGroups left false: the group callback must be skipped

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var got []Message
	for m := range c.Poll(ctx, time.Now().Add(-time.Minute)) {
		got = append(got, m)
		break
	}
	if len(got) != 1 || got[0].ChatID != 42 || got[0].CallbackData != "opt:a1" {
		t.Fatalf("got %+v", got)
	}
}
