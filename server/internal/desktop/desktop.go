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
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/desktop/prompts"
	"github.com/rauan/ziz/internal/usage"
)

// mustLoadPrompt reads one of prompts/*.md at package init — embed.FS
// content never changes at runtime, so a read error here means a broken
// build, not a runtime condition.
func mustLoadPrompt(file string) string {
	b, err := prompts.Files.ReadFile(file)
	if err != nil {
		panic("desktop/prompts: " + file + ": " + err.Error())
	}
	return strings.TrimRight(string(b), "\n")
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
