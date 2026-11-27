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
		// A real model reads the whole prompt, but this stub only keys off
		// the current request — recentContext (задача "desktop ux round 2"
		// п.2) prepends older turns, which can carry the same keywords this
		// stub matches on (e.g. a remembered "где…"), so only look at the
		// text after the last "Request: " marker, same as the real model
		// would treat it as the thing to act on right now.
		if i := strings.LastIndex(text, "Request: "); i >= 0 {
			text = text[i+len("Request: "):]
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
		case containsAny(strings.ToLower(text), "открой", "запусти", "создай", "перейди", "нажми"):
			// Явные глаголы действия над компьютером — всегда do_on_computer
			// (задача "desktop ux round 2" п.1), даже когда распознавание
			// речи перепутало название приложения («Google Dogs» вместо
			// «Google Docs») или просьба заодно про текст («…и напиши отчёт»).
			instr, _ := json.Marshal(map[string]string{"instruction": text})
			call("do_on_computer", string(instr))
		default:
			w.Write([]byte(`{"id":"r","output":[{"type":"message","content":[{"type":"output_text","text":"Это настройки звука."}]}]}`))
		}
	}))
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// TestAskDoOnComputerForActionVerbs covers the live-test bug (задача
// "desktop ux round 2" п.1): an explicit action verb over the computer
// («открой», «запусти», «создай», «перейди», «нажми») must dispatch
// do_on_computer, including when speech recognition garbles an app name
// («Google Dogs» for «Google Docs») or the request also mentions writing
// text — that still needs do_on_computer first (open/create), not write_text.
func TestAskDoOnComputerForActionVerbs(t *testing.T) {
	var tools []string
	var mu sync.Mutex
	oai := fakeVision(t, &tools, &mu)
	defer oai.Close()

	reg, _ := OpenRegistry(t.TempDir(), make([]byte, 32))
	var ran []string
	var rmu sync.Mutex
	run := runnerFunc(func(ctx context.Context, instruction string, dev Hands, info Info) (string, error) {
		rmu.Lock()
		ran = append(ran, instruction)
		rmu.Unlock()
		return "Готово.", nil
	})
	hub := NewHub(reg, run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub.PollWait = 300 * time.Millisecond
	hub.Ask = NewAsker("sk", "vision-test", "computer-test")
	hub.Ask.BaseURL = oai.URL
	done := make(chan struct{}, 10)
	hub.OnDone = func(Task, string) { done <- struct{}{} }
	srv := httptest.NewServer(hub.Handler())
	defer srv.Close()
	d, token, _ := reg.Register("MacBook", "mac")

	var seen []Job
	var smu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fakeComputer(ctx, srv.URL, token, "mac", &seen, &smu)
	waitOnline(t, hub, d)

	phrases := []string{
		"Открой Google Docs в браузере, создай документ и напиши туда отчёт о продажах",
		"Открой Google Dogs и создай новый документ", // ASR: «Docs» услышалось как «Dogs»
		"Запусти Заметки и создай заметку Купить хлеб",
		"Перейди на 2gis.kz и найди аптеку рядом",
		"Нажми кнопку отправить в письме",
	}
	for _, text := range phrases {
		r := postJSON(t, srv.URL+"/desktop/ask", token, AskRequest{Text: text, Screenshot: "/9j/AAAA", App: "Safari", Width: 1280, Height: 800})
		if r["started"] != true {
			t.Fatalf("ask %q: %v", text, r)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("do_on_computer task for %q did not finish", text)
		}
	}

	rmu.Lock()
	defer rmu.Unlock()
	if len(ran) != len(phrases) {
		t.Fatalf("do_on_computer dispatched %d/%d action-verb requests: %+v", len(ran), len(phrases), ran)
	}
	for i, text := range phrases {
		if !strings.Contains(ran[i], text) {
			t.Fatalf("instruction %d = %q, want it to contain %q", i, ran[i], text)
		}
	}
}

// TestAskThreeInARowDoNotSnowballHistory is задача 46 доводка round 2 п.2:
// three full, self-contained do_on_computer requests in a row must never
// pile stale history (or a nested «Недавний разговор» block) onto each
// other's instruction — each is new and carries its own full meaning.
func TestAskThreeInARowDoNotSnowballHistory(t *testing.T) {
	var tools []string
	var mu sync.Mutex
	oai := fakeVision(t, &tools, &mu)
	defer oai.Close()

	reg, _ := OpenRegistry(t.TempDir(), make([]byte, 32))
	var ran []string
	var rmu sync.Mutex
	run := runnerFunc(func(ctx context.Context, instruction string, dev Hands, info Info) (string, error) {
		rmu.Lock()
		ran = append(ran, instruction)
		rmu.Unlock()
		return "Готово.", nil
	})
	hub := NewHub(reg, run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub.PollWait = 300 * time.Millisecond
	hub.Ask = NewAsker("sk", "vision-test", "computer-test")
	hub.Ask.BaseURL = oai.URL
	done := make(chan struct{}, 10)
	hub.OnDone = func(Task, string) { done <- struct{}{} }
	srv := httptest.NewServer(hub.Handler())
	defer srv.Close()
	d, token, _ := reg.Register("MacBook", "mac")

	var seen []Job
	var smu sync.Mutex
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go fakeComputer(ctx, srv.URL, token, "mac", &seen, &smu)
	waitOnline(t, hub, d)

	phrases := []string{
		"Открой Google Docs в браузере и создай новый документ для отчёта",
		"Запусти Заметки и создай новую заметку про покупки на завтра",
		"Перейди на сайт 2gis.kz и найди ближайшую аптеку рядом со мной",
	}
	for _, text := range phrases {
		r := postJSON(t, srv.URL+"/desktop/ask", token, AskRequest{Text: text, Screenshot: "/9j/AAAA", App: "Safari", Width: 1280, Height: 800})
		if r["started"] != true {
			t.Fatalf("ask %q: %v", text, r)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatalf("task for %q did not finish", text)
		}
	}

	rmu.Lock()
	defer rmu.Unlock()
	if len(ran) != len(phrases) {
		t.Fatalf("ran %d tasks, want %d: %+v", len(ran), len(phrases), ran)
	}
	for i, instr := range ran {
		if strings.Contains(instr, "Недавний разговор") {
			t.Fatalf("instruction %d carries history despite a full self-contained request: %q", i, instr)
		}
		if n := strings.Count(instr, phrases[i]); n != 1 {
			t.Fatalf("instruction %d = %q, want phrase %d exactly once, got %d", i, instr, i, n)
		}
	}
}

func TestAskPointWriteZiz(t *testing.T) {
	var tools []string
	var mu sync.Mutex
	oai := fakeVision(t, &tools, &mu)
	defer oai.Close()

	reg, _ := OpenRegistry(t.TempDir(), make([]byte, 32))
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

// TestBuildDoInstructionRefusesToDelegateToAnotherAI is задача 46 доводка
// round 2 п.1's live-test bug: the active app (Claude) is screen context,
// never the task's delegate — a classifier that typed the whole request
// into Claude's own reply box and sent it must be overridden back to the
// person's own words, which the rest of the pipeline (TemplateDocRunner,
// agent-desktop) can act on directly.
func TestBuildDoInstructionRefusesToDelegateToAnotherAI(t *testing.T) {
	text := `Мне писали счет на оплату. Нужно сделать служебную записку. На рабочем столе есть файл служебка-пример. Сделай по нему новую служебку по файлу «Счет на оплату» в Google Docs.`
	do := `В текущем окне Claude вставь в поле «Ответить» и отправь этот запрос: «` + text + `»`
	got := buildDoInstruction("Claude", text, do, "")
	if strings.Contains(got, "Claude") {
		t.Fatalf("instruction still delegates to Claude: %q", got)
	}
	if got != text {
		t.Fatalf("got = %q, want the person's own original words", got)
	}
}

// TestBuildDoInstructionAllowsExplicitlyRequestedDelegation: if the person
// themselves asked to use that assistant by name, it's not delegation —
// it's the task.
func TestBuildDoInstructionAllowsExplicitlyRequestedDelegation(t *testing.T) {
	text := "спроси у Claude, как лучше оформить резюме"
	do := "В текущем окне Claude вставь и отправь: как лучше оформить резюме"
	if got := buildDoInstruction("Claude", text, do, ""); got != do {
		t.Fatalf("got = %q, want the instruction unchanged — the person asked for Claude themselves", got)
	}
}

// TestBuildDoInstructionOnlyCarriesHistoryForShortFollowUps is задача 46
// доводка round 2 п.2: a fresh, self-contained request must not be glued
// to stale history — only a short, likely clarifying follow-up should be.
func TestBuildDoInstructionOnlyCarriesHistoryForShortFollowUps(t *testing.T) {
	hist := "Недавний разговор на этом компьютере (от старых к новым):\n- Человек: напиши отчёт о погоде\n"
	full := "Открой Google Docs и напиши туда отчёт о продажах за ноябрь для директора"
	if got := buildDoInstruction("", full, full, hist); got != full {
		t.Fatalf("a full, self-contained request must not carry history: %q", got)
	}
	short := "Астана"
	if got := buildDoInstruction("", short, short, hist); !strings.Contains(got, hist) || !strings.Contains(got, short) {
		t.Fatalf("a short follow-up should carry history forward: %q", got)
	}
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
