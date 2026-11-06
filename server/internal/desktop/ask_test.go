package desktop

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeVision answers the quick decision by keywords in the request, and the
// grounding call (computer model) with a move to 640,412.
func fakeVision(t *testing.T, sawTools *[]string, mu *sync.Mutex) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Model string
			Tools []struct{ Type, Name string }
			Input []struct {
				Content []struct {
					Type     string
					Text     string
					ImageURL string `json:"image_url"`
				}
			}
		}
		json.NewDecoder(r.Body).Decode(&b)
		if b.Model == "computer-test" { // grounding
			if !strings.Contains(b.Input[0].Content[0].Text, "кнопка Отправить") {
				t.Errorf("grounding target = %q", b.Input[0].Content[0].Text)
			}
			w.Write([]byte(`{"id":"r","output":[{"type":"computer_call","call_id":"c","actions":[{"type":"move","x":640,"y":412}]}]}`))
			return
		}
		var names []string
		for _, tl := range b.Tools {
			names = append(names, tl.Name)
		}
		mu.Lock()
		*sawTools = append(*sawTools, strings.Join(names, ","))
		mu.Unlock()
		text := b.Input[0].Content[0].Text
		if len(b.Input[0].Content) < 2 || !strings.HasPrefix(b.Input[0].Content[1].ImageURL, "data:image/jpeg;base64,") {
			t.Errorf("screenshot missing: %+v", b.Input[0].Content)
		}
		call := func(name, args string) {
			w.Write([]byte(`{"id":"r","output":[{"type":"function_call","call_id":"f","name":"` + name + `","arguments":` + strconvQuote(args) + `}]}`))
		}
		switch {
		case strings.Contains(text, "где"):
			call("point_at", `{"target":"кнопка Отправить внизу письма","explanation":"Вот она, внизу справа — нажмите её."}`)
		case strings.Contains(text, "ответь"):
			call("write_text", `{"text":"Здравствуйте! Спасибо, приду в пятницу.","note":"Вставил ответ"}`)
		case strings.Contains(text, "кино"):
			call("ask_ziz", `{"request":"что идёт в кино сегодня"}`)
		default:
			w.Write([]byte(`{"id":"r","output":[{"type":"message","content":[{"type":"output_text","text":"Это настройки звука."}]}]}`))
		}
	}))
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func TestAskPointWriteZiz(t *testing.T) {
	var tools []string
	var mu sync.Mutex
	oai := fakeVision(t, &tools, &mu)
	defer oai.Close()

	reg, _ := OpenRegistry(t.TempDir())
	hub := NewHub(reg, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub.PollWait = 300 * time.Millisecond
	hub.Ask = NewAsker("sk", "vision-test", "computer-test")
	hub.Ask.BaseURL = oai.URL
	srv := httptest.NewServer(hub.Handler())
	defer srv.Close()
	d, token, _ := reg.Register("MacBook", "mac")

	var seen []Job
	var smu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fakeComputer(ctx, srv.URL, token, "mac", &seen, &smu)
	waitOnline(t, hub, d)

	ask := func(text string) Job {
		t.Helper()
		smu.Lock()
		n := len(seen)
		smu.Unlock()
		r := postJSON(t, srv.URL+"/desktop/ask", token, AskRequest{Text: text, Screenshot: "/9j/AAAA", App: "Почта", Width: 1280, Height: 800})
		if r["started"] != true {
			t.Fatalf("ask %q: %v", text, r)
		}
		for range 200 {
			smu.Lock()
			if len(seen) > n {
				j := seen[len(seen)-1]
				smu.Unlock()
				return j
			}
			smu.Unlock()
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("no answer to %q", text)
		return Job{}
	}

	if j := ask("где кнопка отправить?"); j.Kind != "answer" || j.Point == nil || j.Point.X != 640 || j.Point.Y != 412 || !strings.Contains(j.Text, "внизу справа") {
		t.Fatalf("point: %+v %+v", j, j.Point)
	}
	if j := ask("ответь что приду"); j.Paste != "Здравствуйте! Спасибо, приду в пятницу." || j.Text != "Вставил ответ" {
		t.Fatalf("write: %+v", j)
	}
	if j := ask("а это что?"); j.Text != "Это настройки звука." || j.Point != nil || j.Paste != "" {
		t.Fatalf("plain: %+v", j)
	}
	mu.Lock()
	if strings.Contains(tools[0], "ask_ziz") {
		t.Fatal("a standalone computer must not be offered the whole Ziz")
	}
	mu.Unlock()

	// linked: «кино» goes to the whole Ziz
	reg.Link(d.ID, "tg:1", true)
	hub.Assistant = func(ctx context.Context, d Device, text string) (string, error) {
		if _, ok := DeviceFrom(ctx); !ok {
			t.Error("assistant must know the computer")
		}
		return "Сегодня Дюна в 19:10.", nil
	}
	if j := ask("что в кино?"); j.Text != "Сегодня Дюна в 19:10." {
		t.Fatalf("ziz: %+v", j)
	}
	mu.Lock()
	if !strings.Contains(tools[len(tools)-1], "ask_ziz") {
		t.Fatalf("linked tools = %s", tools[len(tools)-1])
	}
	mu.Unlock()
}

func TestTranscribe(t *testing.T) {
	_, reg, srv, _, _ := setup(t)
	_ = reg
	hub2 := NewHub(reg, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub2.Speech = fakeSTT{"привет"}
	srv2 := httptest.NewServer(hub2.Handler())
	defer srv2.Close()
	_, token, _ := reg.Register("PC", "windows")
	req, _ := http.NewRequest(http.MethodPost, srv2.URL+"/desktop/transcribe", strings.NewReader(strings.Repeat("x", 2000)))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct{ Text string }
	json.NewDecoder(resp.Body).Decode(&out)
	if out.Text != "привет" {
		t.Fatalf("transcribe = %q", out.Text)
	}
	_ = srv
}
