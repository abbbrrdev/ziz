package desktop

import (
	"bytes"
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

// fakeOpenAI: first answer presses keys, second clicks with a safety check,
// third finishes with text. It checks the conversation is chained.
func fakeOpenAI(t *testing.T) (*httptest.Server, *[]map[string]any) {
	var mu sync.Mutex
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk" || r.URL.Path != "/v1/responses" {
			http.Error(w, `{"error":{"message":"nope"}}`, 401)
			return
		}
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		bodies = append(bodies, b)
		n := len(bodies)
		mu.Unlock()
		switch n {
		case 1:
			w.Write([]byte(`{"id":"resp_1","output":[
				{"type":"message","content":[{"type":"output_text","text":"Обновляю страницу"}]},
				{"type":"computer_call","call_id":"call_1","status":"completed","actions":[{"type":"keypress","keys":["F5"]}]}]}`))
		case 2:
			w.Write([]byte(`{"id":"resp_2","output":[{"type":"computer_call","call_id":"call_2","status":"completed",
				"action":{"type":"click","button":"left","x":405,"y":157},
				"pending_safety_checks":[{"id":"sc_1","code":"malicious_instructions","message":"На странице странный текст"}]}]}`))
		default:
			w.Write([]byte(`{"id":"resp_3","output":[{"type":"message","content":[{"type":"output_text","text":"Страница зависла, я её обновил — теперь всё открылось."}]}]}`))
		}
	}))
	return srv, &bodies
}

// fakeComputer polls the hub over HTTP like the real app.
func fakeComputer(ctx context.Context, url, token, os string, seen *[]Job, mu *sync.Mutex) {
	client := &http.Client{Timeout: 30 * time.Second}
	post := func(path string, body any) (*http.Response, error) {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url+path, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		return client.Do(req)
	}
	for ctx.Err() == nil {
		resp, err := post("/desktop/poll?device=PC&os="+os, nil)
		if err != nil {
			return
		}
		if resp.StatusCode == http.StatusNoContent {
			resp.Body.Close()
			continue
		}
		var j Job
		json.NewDecoder(resp.Body).Decode(&j)
		resp.Body.Close()
		mu.Lock()
		*seen = append(*seen, j)
		mu.Unlock()
		switch j.Kind {
		case "screenshot", "step":
			r, _ := post("/desktop/result", Result{ID: j.ID, Screenshot: "UE5H"})
			r.Body.Close()
		case "confirm":
			r, _ := post("/desktop/result", Result{ID: j.ID, OK: true})
			r.Body.Close()
		case "desk":
			// this fake computer has no agent-desktop installed — callers
			// (e.g. Asker.LocateByRef) must fall back gracefully.
			env := `{"version":"0","ok":false,"command":"` + j.Command + `","error":{"code":"INTERNAL","message":"agent-desktop not installed (fake)"}}`
			r, _ := post("/desktop/result", Result{ID: j.ID, Envelope: json.RawMessage(env)})
			r.Body.Close()
		}
	}
}

type fakeSTT struct{ text string }

func (f fakeSTT) Transcribe(_ context.Context, audio []byte, mime string) (string, error) {
	return f.text, nil
}

func setup(t *testing.T) (*Hub, *Registry, *httptest.Server, *[]map[string]any, chan string) {
	t.Helper()
	oai, bodies := fakeOpenAI(t)
	t.Cleanup(oai.Close)
	run := NewOpenAIRunner("sk", "gpt-test")
	run.BaseURL = oai.URL + "/v1"
	reg, err := OpenRegistry(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	hub := NewHub(reg, run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub.PollWait = 300 * time.Millisecond
	done := make(chan string, 4)
	hub.OnDone = func(task Task, result string) {
		done <- task.Device.Name + "|" + task.Helper + "|" + task.Instruction + "|" + result
	}
	srv := httptest.NewServer(hub.Handler())
	t.Cleanup(srv.Close)
	return hub, reg, srv, bodies, done
}

func waitOnline(t *testing.T, hub *Hub, d Device) {
	for range 100 {
		if hub.Status(d).Online {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("computer never came online")
}

func TestHelperTaskOnMomsWindowsPC(t *testing.T) {
	hub, reg, srv, bodies, done := setup(t)
	mom, token, err := reg.Add("Мама", []string{"tg:1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.For("tg:1"); len(got) != 1 || got[0].Name != "Мама" || len(reg.For("tg:2")) != 0 {
		t.Fatalf("For = %+v", got)
	}

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/desktop/poll", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", resp.StatusCode)
	}
	if err := hub.Start(context.Background(), Task{Device: mom, Instruction: "x", Helper: "tg:1"}); err == nil {
		t.Fatal("offline computer must refuse tasks")
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []Job
	var mu sync.Mutex
	go fakeComputer(ctx, srv.URL, token, "windows", &seen, &mu)
	waitOnline(t, hub, mom)
	if st := hub.Status(mom); st.OS != "windows" {
		t.Fatalf("status = %+v", st)
	}

	if err := hub.Start(context.Background(), Task{Device: mom, Instruction: "у мамы завис сайт, обнови", Helper: "tg:1"}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Start(context.Background(), Task{Device: mom, Instruction: "ещё", Helper: "tg:1"}); err == nil {
		t.Fatal("second task while busy must be refused")
	}
	select {
	case got := <-done:
		if got != "Мама|tg:1|у мамы завис сайт, обнови|Страница зависла, я её обновил — теперь всё открылось." {
			t.Fatalf("done = %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("task did not finish")
	}

	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	var kinds []string
	for _, j := range seen {
		kinds = append(kinds, j.Kind)
	}
	jobs := seen
	mu.Unlock()
	if got := strings.Join(kinds, ","); got != "say,screenshot,step,confirm,step,done" {
		t.Fatalf("jobs = %s", got)
	}
	if !strings.Contains(jobs[0].Text, "попросили помочь") {
		t.Fatalf("a helper's task must tell the person at the computer who's acting: %q", jobs[0].Text)
	}
	if a := jobs[2].Actions; len(a) != 1 || a[0].Keys[0] != "F5" || jobs[2].Text != "Обновляю страницу" {
		t.Fatalf("first step = %+v", jobs[2])
	}

	b := *bodies
	if !strings.Contains(b[0]["instructions"].(string), "Это Windows") {
		t.Fatal("the model must know it's Windows")
	}
	if b[1]["previous_response_id"] != "resp_1" || b[2]["previous_response_id"] != "resp_2" {
		t.Fatalf("conversation not chained")
	}
	in := b[2]["input"].([]any)[0].(map[string]any)
	if in["type"] != "computer_call_output" || in["call_id"] != "call_2" || in["acknowledged_safety_checks"] == nil {
		t.Fatalf("output item = %v", in)
	}
}

func TestVoiceRequestAtTheComputer(t *testing.T) {
	hub, reg, srv, _, done := setup(t)
	hub.Speech = fakeSTT{"Сайт не открывается"}
	_, token, _ := reg.Add("Бухгалтерия", []string{"tg:1"})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []Job
	var mu sync.Mutex
	go fakeComputer(ctx, srv.URL, token, "mac", &seen, &mu)
	d, _ := reg.ByToken(token)
	waitOnline(t, hub, d)

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/desktop/voice", bytes.NewReader(make([]byte, 4000)))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "audio/wav")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Started bool
		Text    string
	}
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if !out.Started || out.Text != "Сайт не открывается" {
		t.Fatalf("voice = %+v", out)
	}
	select {
	case got := <-done:
		if !strings.HasPrefix(got, "Бухгалтерия||Сайт не открывается|") {
			t.Fatalf("done = %q (no helper: the person asked)", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("voice task did not finish")
	}
}

func TestStop(t *testing.T) {
	block := make(chan struct{})
	run := runnerFunc(func(ctx context.Context, _ string, _ Hands, _ Info) (string, error) {
		<-ctx.Done()
		close(block)
		return "", ctx.Err()
	})
	reg, _ := OpenRegistry(t.TempDir(), make([]byte, 32))
	d, _, _ := reg.Add("PC", nil)
	hub := NewHub(reg, run, slog.New(slog.NewTextHandler(io.Discard, nil)))
	hub.conn(d.ID).lastSeen = time.Now()
	got := make(chan string, 1)
	hub.OnDone = func(_ Task, r string) { got <- r }
	go func() { // nobody polls: drain what is sent to the screen
		for {
			<-hub.conn(d.ID).jobs
		}
	}()
	hub.remember(d.ID, "Человек: старая просьба до остановки")
	if err := hub.Start(context.Background(), Task{Device: d, Instruction: "долгое"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if !hub.Stop(d, "test") {
		t.Fatal("stop")
	}
	<-block
	if r := <-got; r != "Остановил по команде." {
		t.Fatalf("result = %q", r)
	}
	// задача 46 доводка round 2 п.2: an explicit stop clears this device's
	// short history — the next ask must not fold a cancelled task back in.
	if got := hub.recentContext(d.ID); strings.Contains(got, "старая просьба") {
		t.Fatalf("history not cleared after stop: %q", got)
	}
}

// TestHistoryRemembersRecentTurnsAndTrims covers the mechanism behind
// задача "desktop ux round 2" п.2: a clarifying answer like «Город Астана»
// must be able to reconnect to the original request via a short per-device
// history, capped at historyMaxEntries lines and historyMaxAge old.
func TestHistoryRemembersRecentTurnsAndTrims(t *testing.T) {
	reg, _ := OpenRegistry(t.TempDir(), make([]byte, 32))
	hub := NewHub(reg, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	d, _, _ := reg.Add("PC", nil)

	if got := hub.recentContext(d.ID); got != "" {
		t.Fatalf("empty history must render empty, got %q", got)
	}

	hub.remember(d.ID, "Человек: напиши отчёт о погоде")
	hub.remember(d.ID, "Ziz: какой город?")
	hub.remember(d.ID, "Человек: Астана")
	got := hub.recentContext(d.ID)
	if !strings.Contains(got, "напиши отчёт о погоде") || !strings.Contains(got, "какой город?") || !strings.Contains(got, "Астана") {
		t.Fatalf("recent context missing a turn: %q", got)
	}

	// more than historyMaxEntries lines: only the newest survive.
	for i := 0; i < historyMaxEntries+4; i++ {
		hub.remember(d.ID, "строка "+strings.Repeat("x", i))
	}
	hub.mu.Lock()
	n := len(hub.conn(d.ID).history)
	hub.mu.Unlock()
	if n != historyMaxEntries {
		t.Fatalf("history len = %d, want capped at %d", n, historyMaxEntries)
	}

	// an entry older than historyMaxAge must not survive a trim.
	hub.mu.Lock()
	c := hub.conn(d.ID)
	c.history = []historyEntry{{text: "старое", at: time.Now().Add(-historyMaxAge - time.Minute)}}
	hub.mu.Unlock()
	if got := hub.recentContext(d.ID); strings.Contains(got, "старое") {
		t.Fatalf("stale history line survived a trim: %q", got)
	}
}

func TestRegistry(t *testing.T) {
	dir := t.TempDir()
	reg, _ := OpenRegistry(dir, make([]byte, 32))
	d, token, err := reg.Add("Мама", []string{"tg:1"})
	if err != nil || len(token) != 48 {
		t.Fatal(err)
	}
	if _, _, err := reg.Add("мама", nil); err == nil {
		t.Fatal("duplicate name must be refused")
	}
	// another process (the running server) sees the change
	reg2, _ := OpenRegistry(dir, make([]byte, 32))
	if got, ok := reg2.ByToken(token); !ok || got.ID != d.ID {
		t.Fatal("token lookup")
	}
	if err := reg.AddHelper("Мама", "wa:+77001112233"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	if len(reg2.For("wa:+77001112233")) != 1 {
		t.Fatal("helper not picked up after reload")
	}
	if err := reg.Ensure("Мой Mac", "legacy-token-1234567890", []string{"tg:1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.ByToken("legacy-token-1234567890"); !ok {
		t.Fatal("legacy token")
	}
	if err := reg.Remove("Мама"); err != nil || len(reg.List()) != 1 {
		t.Fatal("remove")
	}
}

type runnerFunc func(ctx context.Context, instruction string, dev Hands, info Info) (string, error)

func (f runnerFunc) Run(ctx context.Context, i string, d Hands, info Info) (string, error) {
	return f(ctx, i, d, info)
}

func postJSON(t *testing.T, url, token string, body any) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{"status": float64(resp.StatusCode)}
	json.NewDecoder(resp.Body).Decode(&out)
	return out
}

func TestRegisterLinkAndRouting(t *testing.T) {
	hub, reg, srv, _, done := setup(t)

	if r := postJSON(t, srv.URL+"/desktop/register", "", map[string]string{"name": "MacBook", "os": "mac"}); r["status"] != float64(403) {
		t.Fatalf("closed registration: %v", r)
	}
	hub.OpenRegistration = true
	r := postJSON(t, srv.URL+"/desktop/register", "", map[string]string{"name": "MacBook", "os": "mac"})
	token, _ := r["token"].(string)
	if r["name"] != "MacBook" || len(token) != 48 {
		t.Fatalf("register: %v", r)
	}
	if r2 := postJSON(t, srv.URL+"/desktop/register", "", map[string]string{"name": "MacBook"}); r2["name"] != "MacBook 2" {
		t.Fatalf("second MacBook: %v", r2)
	}
	if me := postJSON(t, srv.URL+"/desktop/me", token, nil); me["linked"] != false {
		t.Fatalf("me: %v", me)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var seen []Job
	var mu sync.Mutex
	go fakeComputer(ctx, srv.URL, token, "mac", &seen, &mu)
	d, _ := reg.ByToken(token)
	waitOnline(t, hub, d)

	// standalone: a request goes straight to the computer runner
	asked := make(chan string, 1)
	hub.Assistant = func(ctx context.Context, d Device, text string) (string, error) {
		if got, ok := DeviceFrom(ctx); !ok || got.ID != d.ID {
			t.Error("the assistant must know which computer asked")
		}
		asked <- d.Owner + "|" + text
		return "Билеты на Дюну: 19:10 и 21:40. Открыть kino.kz?", nil
	}
	if r := postJSON(t, srv.URL+"/desktop/task", token, map[string]string{"text": "обнови страницу"}); r["started"] != true {
		t.Fatalf("task: %v", r)
	}
	select {
	case got := <-done:
		if !strings.HasPrefix(got, "MacBook||обнови страницу|") {
			t.Fatalf("standalone done = %q", got)
		}
	case <-asked:
		t.Fatal("a standalone computer must not reach the rest of Ziz")
	case <-time.After(10 * time.Second):
		t.Fatal("standalone task did not run")
	}

	// link: the code from the app, sent to Ziz in a chat
	code, _ := postJSON(t, srv.URL+"/desktop/link-code", token, nil)["code"].(string)
	if len(code) != 6 {
		t.Fatalf("code = %q", code)
	}
	if _, err := hub.Link("000000", "tg:1", true); err == nil {
		t.Fatal("a wrong code must fail")
	}
	if d, err := hub.Link(code, "tg:1", true); err != nil || d.Owner != "tg:1" {
		t.Fatalf("link: %+v %v", d, err)
	}
	if _, err := hub.Link(code, "tg:2", true); err == nil {
		t.Fatal("a code works once")
	}
	if me := postJSON(t, srv.URL+"/desktop/me", token, nil); me["linked"] != true {
		t.Fatalf("me after link: %v", me)
	}
	if got := reg.For("tg:1"); len(got) != 1 || got[0].Name != "MacBook" {
		t.Fatalf("owner sees the computer: %+v", got)
	}

	// linked: the same request goes to the whole Ziz, the reply is shown on the computer
	postJSON(t, srv.URL+"/desktop/task", token, map[string]string{"text": "что идёт в кино?"})
	select {
	case got := <-asked:
		if got != "tg:1|что идёт в кино?" {
			t.Fatalf("assistant got %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("linked request did not reach Ziz")
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		last := seen[len(seen)-1]
		mu.Unlock()
		if last.Kind == "answer" {
			if !strings.Contains(last.Text, "Дюну") {
				t.Fatalf("answer = %q", last.Text)
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("the reply was not shown on the computer")
}

func TestHelperLink(t *testing.T) {
	hub, reg, _, _, _ := setup(t)
	d, _, _ := reg.Register("Мама", "windows")
	code := hub.LinkCode(d)
	got, err := hub.Link(code, "tg:1", false)
	if err != nil || got.Owner != "" || len(got.Helpers) != 1 || got.Linked() {
		t.Fatalf("helper link: %+v %v", got, err)
	}
	if len(reg.For("tg:1")) != 1 {
		t.Fatal("helper sees the computer")
	}
}
