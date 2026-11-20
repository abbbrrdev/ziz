// Package desktop lets Ziz operate people's computers — a parent's laptop, a
// colleague's PC — with a real mouse and keyboard. The Ziz Desktop app (Mac:
// desktop/mac, Windows: desktop/windows) is the hands, eyes, ears and voice:
// it long-polls this server for jobs, clicks and types, returns screenshots,
// sends the person's spoken request and reads answers aloud. The server runs
// the thinking — a loop with the OpenAI Responses API `computer` tool — so a
// task can come from the person at the computer (voice) or from a helper in
// Telegram («у мамы завис браузер»), and helpers get a report either way.
//
// Each computer has its own token (data/devices.json, `ziz device add`).
package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/httpx"
	"github.com/rauan/ziz/internal/usage"
)

// Job is what a computer should do next.
type Job struct {
	ID                string   `json:"id"`
	Kind              string   `json:"kind"` // step | screenshot | confirm | say | answer | linked | done | exec | push | desk | paste | open_url | read_file | write_file
	Actions           []Action `json:"actions,omitempty"`
	Text              string   `json:"text,omitempty"`               // status line / question / phrase to speak / final answer
	Point             *Target  `json:"point,omitempty"`              // answer: fly the pointer here (screenshot pixels of the ask)
	Paste             string   `json:"paste,omitempty"`              // answer: paste this where the cursor is
	AllowIrreversible bool     `json:"allow_irreversible,omitempty"` // one approved booking action; never bypasses payment protection

	// exec | push (internal/codeagent, задача 28): run a coding agent's CLI
	// in Dir on a throwaway Branch, or push an already-run Branch.
	Dir    string `json:"dir,omitempty"`
	Agent  string `json:"agent,omitempty"` // codex | claude | cursor
	Branch string `json:"branch,omitempty"`

	// desk (задача 44): run one agent-desktop CLI command. Command is the
	// subcommand (e.g. "click", "set-value"); Args are its positional/flag
	// arguments, in order. Stdin — when non-empty — must be piped to the
	// agent-desktop subprocess's own stdin (its --stdin flag) rather than
	// appended to Args, so a password or any other sensitive text typed or
	// set never sits in that process's argv, where any other local process
	// could read it (e.g. via `ps`).
	Command string   `json:"command,omitempty"`
	Args    []string `json:"args,omitempty"`
	Stdin   string   `json:"stdin,omitempty"`
	// Thought (задача 46): the model's own one-line Russian explanation of
	// what it sees and why it's about to do this step — travels alongside a
	// desk Job purely for logging/visibility on the client (Console/Terminal);
	// the client never acts on it. Older clients that don't know this field
	// simply ignore it (additive JSON field).
	Thought string `json:"thought,omitempty"`

	// open_url: open this address in the system's default browser
	// (NSWorkspace.shared.open on Mac, ShellExecute on Windows) rather than
	// typing it into a browser's address bar — set-value there doesn't focus
	// the field and typing needs Enter afterward, both unreliable through
	// agent-desktop (живой тест, "desktop ux round 2" п.7).
	URL string `json:"url,omitempty"`

	// read_file | write_file (задача 46, документы по образцу): the client
	// fuzzy-finds a file by name in a short allowlist of folders (~/Desktop,
	// ~/Documents, ~/Downloads only) and returns its bytes, or saves bytes
	// there — see files.go for the matching rules both clients share.
	FileQuery string `json:"file_query,omitempty"` // read_file: name to find
	FileName  string `json:"file_name,omitempty"`  // write_file: name to save as
	FileData  string `json:"file_data,omitempty"`  // write_file: base64 bytes to save
}

// Action mirrors the Responses API computer actions.
type Action struct {
	Type    string   `json:"type"` // click | double_click | drag | move | scroll | keypress | type | wait | screenshot
	X       int      `json:"x,omitempty"`
	Y       int      `json:"y,omitempty"`
	Button  string   `json:"button,omitempty"`
	Text    string   `json:"text,omitempty"`
	Keys    []string `json:"keys,omitempty"`
	ScrollX int      `json:"scroll_x,omitempty"`
	ScrollY int      `json:"scroll_y,omitempty"`
	Path    []Point  `json:"path,omitempty"`
}

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Result is a computer's answer to a job.
type Result struct {
	ID         string `json:"id"`
	Screenshot string `json:"screenshot,omitempty"` // base64 PNG
	OK         bool   `json:"ok"`                   // for confirm
	Error      string `json:"error,omitempty"`

	// desk (задача 44): the agent-desktop JSON envelope, exactly as the
	// subprocess printed it — the client never parses or edits it, so a
	// protocol change on agent-desktop's side never needs a client update.
	Envelope json.RawMessage `json:"envelope,omitempty"`

	// read_file (задача 46): exactly one match → FileData (base64) +
	// FileMime/FileName; several plausible matches → FileCandidates, so the
	// server can ask which one instead of guessing.
	FileName       string          `json:"file_name,omitempty"`
	FileMime       string          `json:"file_mime,omitempty"`
	FileData       string          `json:"file_data,omitempty"` // base64
	FileCandidates []FileCandidate `json:"file_candidates,omitempty"`

	// exec | push (задача 28): Diff is `git diff --stat` after the CLI ran;
	// Remote is `git remote get-url origin`, to find owner/repo for the PR.
	Diff   string `json:"diff,omitempty"`
	Remote string `json:"remote,omitempty"`
	// exec only: the device refused to commit (looked like a secret, too
	// large, or the agent touched a branch/ref it shouldn't have) — Reasons
	// says why; Diff/Remote are empty.
	Blocked bool     `json:"blocked,omitempty"`
	Reasons []string `json:"reasons,omitempty"`
}

// Info describes a computer to the runner.
type Info struct {
	Name string
	OS   string // mac | windows
	// AgentDesktop reports whether the client reported an agent-desktop
	// version on its last poll (задача 44) — DispatchRunner (задача 45)
	// refuses with a friendly message instead of running anything when
	// this is false.
	AgentDesktop bool
	// Owner (задача "desktop ux round 3" п.1) is the chat handle content
	// preparation should run as — the task's Helper, or the device's own
	// Owner for a voice/ask request at the computer itself. Empty when
	// neither is known (a standalone, unlinked device) — ContentPreparer
	// implementations should treat that as "can't prepare content".
	Owner string
	// RawText (задача 46 доводка round 2 п.3) is the person's own original
	// wording — before any history-gluing or GUI-instruction rewriting.
	// TemplateDocRunner classifies on this, never on Instruction, because
	// Instruction may already carry stale history or a rewritten plan that
	// no longer resembles what the person actually asked for. Falls back
	// to Instruction in Start when a caller has nothing better (it's
	// already about as "raw" as it gets for those paths).
	RawText string
}

// Task says where a task came from: Helper is the chat handle that asked
// from a chat (empty when the person at the computer asked).
type Task struct {
	Device      Device
	Instruction string
	// RawText is the person's own original wording, set only by callers
	// that actually have it (ask.go's do_on_computer branch, the plain
	// /desktop/task text path) — never written to device history by Start
	// itself (see Start) and threaded into Info.RawText for classification.
	RawText string
	Helper  string
	TaskID  string
}

type deviceKey struct{}

// WithDevice marks a context as «this request was made at that computer».
func WithDevice(ctx context.Context, d Device) context.Context {
	return context.WithValue(ctx, deviceKey{}, d)
}

// DeviceFrom returns the computer a request was made at, if any.
func DeviceFrom(ctx context.Context) (Device, bool) {
	d, ok := ctx.Value(deviceKey{}).(Device)
	return d, ok
}

// Assistant answers a request made at a linked computer with the whole of
// Ziz (memory, cinema, reminders… and this computer). It returns the reply
// to show on the computer.
type Assistant func(ctx context.Context, d Device, text string) (string, error)

// Transcriber turns the person's recorded request into text.
type Transcriber interface {
	Transcribe(ctx context.Context, audio []byte, mime string) (string, error)
}

type Hub struct {
	Reg      *Registry
	Run      Runner
	Speech   Transcriber // nil: no voice requests
	Log      *slog.Logger
	OnDone   func(t Task, result string) // report to helpers
	PollWait time.Duration
	// OpenRegistration lets a freshly installed app register itself.
	OpenRegistration bool
	// Assistant handles requests from linked computers; nil → computer control only.
	Assistant Assistant
	// Ask is the quick «look at the screen and help» path; nil → /desktop/ask is off.
	Ask *Asker

	mu    sync.Mutex
	conns map[string]*conn // by device ID
	codes map[string]linkCode
}

type linkCode struct {
	device string
	exp    time.Time
}

type conn struct {
	jobs         chan Job
	results      map[string]chan Result
	lastSeen     time.Time
	os, host     string
	agentDesktop string // version reported by the client's last poll, "" = legacy client
	cancel       context.CancelFunc
	seq          int
	// history (задача "desktop ux round 2" п.2): the last few lines of
	// conversation at this computer — a clarifying answer like «Город
	// Астана» arrives as its own independent /desktop/ask or /desktop/task
	// request with no memory of what was asked; this lets the classifier
	// and the planner reconnect it to the original request.
	history []historyEntry
	// stopSource (п.5) — who asked to stop the task currently running, set
	// by Stop() right before it cancels the task's context; read back by
	// Start's goroutine once Run returns, for the "desktop: task done" log.
	stopSource string
}

func NewHub(reg *Registry, run Runner, log *slog.Logger) *Hub {
	return &Hub{Reg: reg, Run: run, Log: log, PollWait: 25 * time.Second, conns: map[string]*conn{}, codes: map[string]linkCode{}}
}

func (h *Hub) conn(id string) *conn {
	c := h.conns[id]
	if c == nil {
		c = &conn{jobs: make(chan Job, 1), results: map[string]chan Result{}}
		h.conns[id] = c
	}
	return c
}

// Status of one computer.
type Status struct {
	Device       Device
	Online       bool
	Busy         bool
	OS           string
	AgentDesktop string // version reported by the client, "" = legacy
}

func (h *Hub) Status(d Device) Status {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.conn(d.ID)
	return Status{Device: d, Online: time.Since(c.lastSeen) < 45*time.Second, Busy: c.cancel != nil, OS: c.os, AgentDesktop: c.agentDesktop}
}

// Start runs a task on a computer in the background.
func (h *Hub) Start(ctx context.Context, t Task) error {
	st := h.Status(t.Device)
	if !st.Online {
		return fmt.Errorf("компьютер «%s» не в сети: Ziz Desktop на нём не запущен или компьютер выключен", t.Device.Name)
	}
	h.mu.Lock()
	c := h.conn(t.Device.ID)
	if c.cancel != nil {
		h.mu.Unlock()
		return fmt.Errorf("на компьютере «%s» уже выполняется задача — дождись или скажи «стоп»", t.Device.Name)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Minute)
	owner := t.Helper
	if owner == "" {
		owner = t.Device.Owner // a voice/ask request at the computer itself
	}
	ctx = usage.With(ctx, owner, usage.FeatureComputer)
	c.cancel = cancel
	// RawText (задача 46 доводка round 2 п.3) falls back to Instruction for
	// callers that don't have anything more raw — the chat-triggered
	// computer_task tool, say, whose "instruction" is already a model's
	// own phrasing, same as Instruction always was before this field
	// existed; it's never worse than what classify() used previously.
	rawText := t.RawText
	if rawText == "" {
		rawText = t.Instruction
	}
	info := Info{Name: t.Device.Name, OS: c.os, AgentDesktop: c.agentDesktop != "", Owner: owner, RawText: rawText}
	h.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			h.mu.Lock()
			h.conn(t.Device.ID).cancel = nil
			h.conn(t.Device.ID).stopSource = ""
			h.mu.Unlock()
		}()
		h.Log.Info("desktop: task", "device", t.Device.Name, "from", t.Helper, "instruction", t.Instruction)
		// Start never remembers a "Человек" line itself (задача 46 доводка
		// round 2 п.2) — t.Instruction may already be a rewritten plan (a
		// GUI instruction, history glued onto it) rather than the person's
		// own words, and history must hold only the latter. Callers that
		// have the person's actual words remember them before calling
		// Start (ask.go's do_on_computer branch, the plain-text /desktop/
		// task path); callers that only ever have a model-written
		// instruction (the chat-triggered computer_task tool) simply don't
		// add anything here, rather than mislabel a plan as a reply.
		dev := deviceRef{h, t.Device.ID}
		if t.Helper == "" {
			h.Show(t.Device.ID, "say", "Сейчас посмотрю и помогу. Пока ничего не нажимайте.")
		} else {
			h.Show(t.Device.ID, "say", "Здравствуйте! Меня попросили помочь с компьютером. Сейчас всё сделаю, пока ничего не нажимайте.")
		}
		steps := new(int)
		result, err := h.Run.Run(WithStepCounter(ctx, steps), t.Instruction, dev, info)
		// reason (задача "desktop ux round 2" п.6) — one of done/stopped:
		// <источник>/error/max_steps, so a stuck or wrongly-cancelled task
		// can be told apart from a journal line alone.
		reason := "done"
		switch {
		case errors.Is(ctx.Err(), context.Canceled):
			result = "Остановил по команде."
			h.mu.Lock()
			source := h.conn(t.Device.ID).stopSource
			// задача 46 доводка round 2 п.2: an explicit stop clears this
			// device's short history — the next ask starts clean rather
			// than risk folding a cancelled task back into a new one.
			h.conn(t.Device.ID).history = nil
			h.mu.Unlock()
			reason = "stopped:" + cmpStr(source, "unknown")
		case err != nil:
			result = "Не получилось: " + err.Error()
			reason = "error"
		case strings.Contains(result, "слишком много шагов"):
			reason = "max_steps"
		}
		h.remember(t.Device.ID, "Ziz: "+result)
		h.Log.Info("desktop: task done", "device", t.Device.Name, "steps", *steps, "reason", reason, "result", result)
		h.Show(t.Device.ID, "done", result)
		if h.OnDone != nil {
			h.OnDone(t, result)
		}
	}()
	return nil
}

// request handles something the person at the computer asked: a linked
// computer gets the whole Ziz, a standalone one — computer control only.
func (h *Hub) request(ctx context.Context, d Device, text string) error {
	if !d.Linked() || h.Assistant == nil {
		h.remember(d.ID, "Человек: "+text)
		return h.Start(ctx, Task{Device: d, Instruction: text, RawText: text})
	}
	h.Log.Info("desktop: request to Ziz", "device", d.Name, "owner", d.Owner, "text", text)
	h.remember(d.ID, "Человек: "+text)
	go func() {
		ctx, cancel := context.WithTimeout(WithDevice(context.WithoutCancel(ctx), d), 3*time.Minute)
		defer cancel()
		reply, err := h.Assistant(ctx, d, text)
		if err != nil {
			reply = "Не получилось: " + err.Error()
		}
		if strings.TrimSpace(reply) != "" {
			h.remember(d.ID, "Ziz: "+reply)
			h.Show(d.ID, "answer", reply)
		}
	}()
	return nil
}

// LinkCode makes a short code the person sends to Ziz in a chat
// («связать 482913») to link this computer to their account.
func (h *Hub) LinkCode(d Device) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c, lc := range h.codes { // one live code per computer, drop stale ones
		if lc.device == d.ID || time.Now().After(lc.exp) {
			delete(h.codes, c)
		}
	}
	var code string
	for {
		b := make([]byte, 3)
		_, _ = rand.Read(b)
		code = fmt.Sprintf("%06d", (int(b[0])<<16|int(b[1])<<8|int(b[2]))%1000000)
		if _, taken := h.codes[code]; !taken {
			break
		}
	}
	h.codes[code] = linkCode{device: d.ID, exp: time.Now().Add(10 * time.Minute)}
	return code
}

// Link uses a code: handle becomes the computer's owner («связать») or a
// helper of the person at it («помогать»).
func (h *Hub) Link(code, handle string, asOwner bool) (Device, error) {
	h.mu.Lock()
	lc, ok := h.codes[code]
	if ok {
		delete(h.codes, code)
	}
	h.mu.Unlock()
	if !ok || time.Now().After(lc.exp) {
		return Device{}, errors.New("код не подошёл или устарел — возьми новый в меню Ziz на компьютере")
	}
	d, err := h.Reg.Link(lc.device, handle, asOwner)
	if err != nil {
		return Device{}, err
	}
	h.Show(d.ID, "linked", "")
	return d, nil
}

// Stop cancels the running task on a computer. source (задача "desktop ux
// round 2" п.5) is who asked — the island's Стоп button, Esc, a voice
// «стоп», the hotkey held again — and travels into the "desktop: task done"
// log as reason=stopped:<source>, so a wrongly-cancelled task (e.g. a stray
// click) is visible as such rather than looking identical to a real stop.
func (h *Hub) Stop(d Device, source string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	c := h.conn(d.ID)
	if c.cancel == nil {
		return false
	}
	c.stopSource = cmpStr(source, "unknown")
	c.cancel()
	return true
}

type deviceRef struct {
	h  *Hub
	id string
}

func (d deviceRef) Do(ctx context.Context, j Job) (Result, error) { return d.h.do(ctx, d.id, j) }

func (h *Hub) do(ctx context.Context, id string, j Job) (Result, error) {
	return h.doTimeout(ctx, id, j, 90*time.Second) // a confirm dialog may wait for the person
}

// RunCode dispatches a codeagent (задача 28) exec/push job to d and waits up
// to timeout for it — a CLI run can take far longer than a confirm dialog.
func (h *Hub) RunCode(ctx context.Context, d Device, j Job, timeout time.Duration) (Result, error) {
	if timeout <= 0 {
		timeout = 20 * time.Minute
	}
	return h.doTimeout(ctx, d.ID, j, timeout)
}

func (h *Hub) doTimeout(ctx context.Context, id string, j Job, wait time.Duration) (Result, error) {
	h.mu.Lock()
	c := h.conn(id)
	c.seq++
	j.ID = fmt.Sprintf("j%d", c.seq)
	ch := make(chan Result, 1)
	c.results[j.ID] = ch
	jobs := c.jobs
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(c.results, j.ID)
		h.mu.Unlock()
	}()

	select {
	case jobs <- j:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	timeout := time.NewTimer(wait)
	defer timeout.Stop()
	select {
	case r := <-ch:
		if r.Error != "" {
			return r, errors.New(r.Error)
		}
		return r, nil
	case <-timeout.C:
		return Result{}, errors.New("компьютер не ответил (приложение закрыто или компьютер уснул)")
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

// Show sends a message to a computer without waiting (say / answer / done).
func (h *Hub) Show(id, kind, text string) { h.send(id, Job{Kind: kind, Text: text}) }

// send delivers a job that needs no reply.
func (h *Hub) send(id string, j Job) {
	h.mu.Lock()
	c := h.conn(id)
	c.seq++
	j.ID = fmt.Sprintf("j%d", c.seq)
	jobs := c.jobs
	h.mu.Unlock()
	select {
	case jobs <- j:
	case <-time.After(5 * time.Second):
	}
}

// Handler serves the Ziz Desktop apps.
func (h *Hub) Handler() http.Handler {
	engine := httpx.NewEngine()
	httpx.Handle(engine, "POST /desktop/poll", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		h.mu.Lock()
		c := h.conn(d.ID)
		c.lastSeen = time.Now()
		if v := r.URL.Query().Get("os"); v != "" {
			c.os = v
		}
		if v := r.URL.Query().Get("device"); v != "" {
			c.host = v
		}
		// agent_desktop (задача 44): the client's own agent-desktop version,
		// e.g. "2.6.0" — its presence is what lets DispatchRunner prefer the
		// new engine for this device without breaking an unupdated one.
		c.agentDesktop = r.URL.Query().Get("agent_desktop")
		jobs := c.jobs
		h.mu.Unlock()
		select {
		case j := <-jobs:
			writeJSON(w, http.StatusOK, j)
		case <-time.After(h.PollWait):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	}))
	httpx.Handle(engine, "POST /desktop/result", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		var res Result
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&res); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		h.mu.Lock()
		c := h.conn(d.ID)
		c.lastSeen = time.Now()
		ch := c.results[res.ID]
		h.mu.Unlock()
		if ch != nil {
			select {
			case ch <- res:
			default:
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))
	// a typed request from the person at the computer
	httpx.Handle(engine, "POST /desktop/task", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		var in struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Text) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"text"}`})
			return
		}
		h.touch(d)
		if err := h.request(r.Context(), d, strings.TrimSpace(in.Text)); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"started": true, "text": strings.TrimSpace(in.Text)})
	}))
	// a spoken request: audio in the body (audio/wav, audio/mp4…)
	httpx.Handle(engine, "POST /desktop/voice", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Speech == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "распознавание речи не настроено на сервере"})
			return
		}
		audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
		if err != nil || len(audio) < 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "пустая запись"})
			return
		}
		h.touch(d)
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		text, err := h.Speech.Transcribe(ctx, audio, r.Header.Get("Content-Type"))
		cancel()
		text = strings.TrimSpace(text)
		if err != nil || text == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "не расслышал, скажите ещё раз"})
			return
		}
		if err := h.request(r.Context(), d, text); err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "text": text})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"started": true, "text": text})
	}))
	// the hotkey: a request plus a screenshot — show / write / do / whole Ziz
	httpx.Handle(engine, "POST /desktop/ask", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Ask == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "на сервере не настроен ИИ для экрана"})
			return
		}
		var req AskRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"text", "screenshot"}`})
			return
		}
		h.touch(d)
		go h.handleAsk(r.Context(), d, req)
		writeJSON(w, http.StatusOK, map[string]bool{"started": true})
	}))
	// speech to text only (when the computer can't recognise speech itself)
	httpx.Handle(engine, "POST /desktop/transcribe", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Speech == nil {
			writeJSON(w, http.StatusNotImplemented, map[string]string{"error": "распознавание речи не настроено на сервере"})
			return
		}
		audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
		if err != nil || len(audio) < 1000 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "пустая запись"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		text, err := h.Speech.Transcribe(ctx, audio, r.Header.Get("Content-Type"))
		cancel()
		if err != nil || strings.TrimSpace(text) == "" {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "не расслышал, скажите ещё раз"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": strings.TrimSpace(text)})
	}))
	httpx.Handle(engine, "POST /desktop/register", func(w http.ResponseWriter, r *http.Request) {
		if !h.OpenRegistration {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "сервер не принимает новые компьютеры"})
			return
		}
		var in struct{ Name, OS string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		d, token, err := h.Reg.Register(trimName(in.Name), in.OS)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.Log.Info("desktop: registered", "device", d.Name, "os", in.OS, "from", r.RemoteAddr)
		writeJSON(w, http.StatusOK, map[string]string{"token": token, "id": d.ID, "name": d.Name})
	})
	httpx.Handle(engine, "POST /desktop/me", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		writeJSON(w, http.StatusOK, map[string]any{"name": d.Name, "linked": d.Linked(), "helpers": len(d.Helpers)})
	}))
	httpx.Handle(engine, "POST /desktop/link-code", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		writeJSON(w, http.StatusOK, map[string]any{"code": h.LinkCode(d), "expires_in": 600})
	}))
	httpx.Handle(engine, "POST /desktop/unlink", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if err := h.Reg.Unlink(d.ID); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"unlinked": true})
	}))
	httpx.Handle(engine, "POST /desktop/stop", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		// Source (задача "desktop ux round 2" п.5): optional — an older
		// client posts an empty body and Stop() falls back to "unknown".
		var in struct{ Source string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&in)
		writeJSON(w, http.StatusOK, map[string]bool{"stopped": h.Stop(d, in.Source)})
	}))
	return engine
}

func trimName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func (h *Hub) touch(d Device) {
	h.mu.Lock()
	h.conn(d.ID).lastSeen = time.Now()
	h.mu.Unlock()
}

func (h *Hub) auth(next func(http.ResponseWriter, *http.Request, Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, ok := h.Reg.ByToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "неизвестный компьютер: проверь код подключения"})
			return
		}
		next(w, r, d)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
