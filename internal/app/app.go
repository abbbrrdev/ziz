// Package app wires Ziz together: config, the agent, channels, the scheduler
// and the local HTTP panel. cmd/ziz and channel plugins call Main.
package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/httpapi"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/scheduler"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/telegram"
)

// Version is set at build time with -ldflags "-X github.com/rauan/ziz/internal/app.Version=…".
var Version = "dev"

// Main runs the ziz command line. Plugins add extra channels (e.g. WhatsApp).
//
//	ziz            run the bot on the configured channels
//	ziz chat       talk to Ziz in the terminal
//	ziz doctor     check keys, channels and kino.kz
//	ziz send TO TEXT   send one message as Ziz (TO = +7…, email, tg:<id>, wa:<jid>)
func Main(plugins ...Channel) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	var err error
	switch cmd {
	case "serve":
		err = serve(ctx, plugins)
	case "chat":
		err = chat(ctx)
	case "doctor":
		err = doctor(ctx, plugins)
	case "send":
		if len(os.Args) < 4 {
			err = errors.New("usage: ziz send <+7…|email|tg:id|wa:jid> <text>")
			break
		}
		err = sendOnce(ctx, plugins, os.Args[2], strings.Join(os.Args[3:], " "))
	case "version", "-v", "--version":
		names := []string{"telegram", "imessage"}
		for _, p := range plugins {
			names = append(names, p.Name())
		}
		fmt.Printf("ziz %s (channels: %s)\n", Version, strings.Join(names, ", "))
	default:
		err = fmt.Errorf("unknown command %q (serve | chat | doctor | send | version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ziz:", err)
		os.Exit(1)
	}
}

func newLogger() *slog.Logger {
	level := slog.LevelInfo
	if strings.EqualFold(os.Getenv("ZIZ_LOG"), "debug") {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
}

type app struct {
	cfg   *config.Config
	log   *slog.Logger
	store *store.Store
	agent *agent.Agent
}

func setup() (*app, error) {
	cfg, err := config.Load(".env")
	if err != nil {
		return nil, err
	}
	log := newLogger()
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	ag := agent.New(newLLM(cfg), kino.New(), st, cfg.Location, cfg.DefaultCity, log)
	return &app{cfg: cfg, log: log, store: st, agent: ag}, nil
}

func newLLM(cfg *config.Config) agent.LLM {
	if cfg.Provider == config.ProviderOpenAI {
		return openai.New(cfg.APIKey, cfg.Model, cfg.Reasoning)
	}
	return claude.New(cfg.APIKey, cfg.Model)
}

// enabledPlugins returns the plugins switched on in ZIZ_CHANNEL and fails on
// channels this binary was built without.
func enabledPlugins(cfg *config.Config, plugins []Channel) ([]Channel, error) {
	var out []Channel
	for _, name := range cfg.Channels {
		if name == config.ChannelTelegram || name == config.ChannelIMessage {
			continue
		}
		found := false
		for _, p := range plugins {
			if p.Name() == name {
				out = append(out, p)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("this ziz build has no %s channel — build it from the %s/ folder (see README)", name, name)
		}
	}
	return out, nil
}

// ---------- outgoing messages: one Sender for every channel ----------

// router delivers a message to the right channel by the recipient's handle:
// "tg:<id>" → Telegram, plugin prefixes (e.g. "wa:") → plugin, anything else → iMessage.
type router struct {
	tg      *telegram.Client
	im      *imessage.Bridge
	plugins []Channel
}

func (r router) plugin(to string) Channel {
	for _, p := range r.plugins {
		if strings.HasPrefix(to, p.Prefix()) {
			return p
		}
	}
	return nil
}

func (r router) Send(ctx context.Context, to, text string) error {
	if p := r.plugin(to); p != nil {
		return p.Send(ctx, to, text)
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		return r.tg.Send(ctx, chatID, text)
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver to %q", to)
	}
	return r.im.Send(ctx, to, text)
}

func (r router) Typing(ctx context.Context, to string) {
	if p := r.plugin(to); p != nil {
		p.Typing(ctx, to)
		return
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok && r.tg != nil {
		if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
			r.tg.Typing(ctx, chatID)
		}
	}
}

// ---------- serve ----------

// host implements Host for plugins.
type host struct {
	a *app
	d *dispatcher
	r router
}

func (h *host) Config() *config.Config { return h.a.cfg }
func (h *host) Log() *slog.Logger      { return h.a.log }

func (h *host) Incoming(handle, text string, identities ...string) {
	h.a.incoming(h.d, h.r, handle, text, identities...)
}

// incoming applies the allow-list and hands a message to the dispatcher.
func (a *app) incoming(d *dispatcher, r router, handle, text string, identities ...string) {
	if !a.cfg.Allowed(append([]string{handle}, identities...)...) {
		a.log.Info("not on allow-list", "handle", handle, "ids", identities)
		_ = r.Send(d.ctx, handle, "Привет! Я Ziz, сейчас в закрытом тесте 🔒\nТвой id: "+handle+
			"\nПопроси создателя добавить его в список.")
		return
	}
	a.log.Info("message", "from", handle, "text", trim(text, 80))
	d.dispatch(handle, handle, text)
}

func serve(ctx context.Context, plugins []Channel) error {
	a, err := setup()
	if err != nil {
		return err
	}
	if len(a.cfg.AllowedHandles) == 0 {
		a.log.Warn("ZIZ_ALLOWED_HANDLES is empty — anyone can talk to Ziz (and spend your API credits)")
	}

	var r router
	if r.plugins, err = enabledPlugins(a.cfg, plugins); err != nil {
		return err
	}
	if a.cfg.Has(config.ChannelTelegram) {
		r.tg = telegram.New(a.cfg.TelegramToken, a.log)
		name, err := r.tg.Me(ctx)
		if err != nil {
			return fmt.Errorf("telegram token rejected: %w", err)
		}
		a.log.Info("telegram connected", "bot", "@"+name)
	}
	if a.cfg.Has(config.ChannelIMessage) {
		r.im = &imessage.Bridge{DBPath: a.cfg.ChatDB, Log: a.log}
		if err := r.im.Check(ctx); err != nil {
			return err
		}
	}

	var wg sync.WaitGroup
	defer wg.Wait()

	srv := &http.Server{Addr: a.cfg.HTTPAddr, Handler: httpapi.New(a.agent, r, time.Now()), ReadHeaderTimeout: 5 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.log.Info("http listening", "addr", a.cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.log.Error("http", "err", err)
		}
	}()
	context.AfterFunc(ctx, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	})

	sched := &scheduler.Scheduler{
		Store: a.store, Sender: r, Log: a.log, Interval: 15 * time.Second,
		OnSent: func(rem store.Reminder) {
			_ = a.store.AppendHistory(rem.Handle, store.Turn{Role: "assistant", Text: rem.Text, At: time.Now()})
		},
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = sched.Run(ctx) }()

	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan string{}, wg: &wg}

	for _, p := range r.plugins {
		if err := p.Start(ctx, &host{a: a, d: d, r: r}); err != nil {
			return fmt.Errorf("%s: %w", p.Name(), err)
		}
	}

	if r.tg != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Skip what piled up while Ziz was offline for long; answer recent messages.
			for m := range r.tg.Poll(ctx, time.Now().Add(-10*time.Minute)) {
				handle := fmt.Sprintf("tg:%d", m.ChatID)
				text := m.Text
				if strings.HasPrefix(text, "/start") {
					text = "Привет! (я только что открыл бота" + nameHint(m.FirstName) + ")"
				}
				var ids []string
				if m.Username != "" {
					ids = append(ids, "@"+m.Username)
				}
				a.incoming(d, r, handle, text, ids...)
			}
		}()
	}

	if r.im != nil {
		cursor := a.store.Cursor()
		if cursor == 0 { // first start: don't answer the whole history
			if cursor, err = r.im.MaxRowID(ctx); err != nil {
				return err
			}
			_ = a.store.SetCursor(cursor)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range r.im.Poll(ctx, cursor, a.cfg.PollInterval) {
				handle := config.NormalizeHandle(m.Handle)
				switch {
				case !a.cfg.Allowed(handle):
					a.log.Info("imessage: not on allow-list", "from", m.Handle)
				case m.Text == "":
					a.log.Info("imessage: skipped non-text message", "from", m.Handle)
				default:
					a.log.Info("message", "channel", "imessage", "from", handle, "text", trim(m.Text, 80))
					d.dispatch(m.Handle, handle, m.Text)
				}
				if err := a.store.SetCursor(m.RowID); err != nil {
					a.log.Error("save cursor", "err", err)
				}
			}
		}()
	}

	a.log.Info("Ziz is online 🟢", "version", Version, "channels", strings.Join(a.cfg.Channels, ","),
		"provider", a.cfg.Provider, "model", a.cfg.Model)
	<-ctx.Done()
	a.log.Info("shutting down")
	return nil
}

func nameHint(first string) string {
	if first == "" {
		return ""
	}
	return ", меня зовут " + first
}

// ---------- dispatcher: one worker per contact ----------

type sender interface {
	Send(ctx context.Context, to, text string) error
	Typing(ctx context.Context, to string)
}

type dispatcher struct {
	ctx    context.Context
	a      *app
	out    sender
	mu     sync.Mutex
	queues map[string]chan string
	wg     *sync.WaitGroup
}

// dispatch queues a message for its sender's worker. replyTo is the address the
// channel expects; handle is the canonical id used for memory and history.
func (d *dispatcher) dispatch(replyTo, handle, text string) {
	d.mu.Lock()
	q, ok := d.queues[replyTo]
	if !ok {
		q = make(chan string, 32)
		d.queues[replyTo] = q
		d.wg.Add(1)
		go func() { defer d.wg.Done(); d.worker(replyTo, handle, q) }()
	}
	d.mu.Unlock()
	select {
	case q <- text:
	default:
		d.a.log.Warn("queue full, dropping message", "from", replyTo)
	}
}

// worker answers one contact in order. People often send several bubbles in a
// row ("привет" / "хочу в кино" / "завтра вечером"), so it waits a moment and
// answers them together.
func (d *dispatcher) worker(replyTo, handle string, q <-chan string) {
	const settle = 1500 * time.Millisecond
	for {
		var parts []string
		select {
		case <-d.ctx.Done():
			return
		case t := <-q:
			parts = append(parts, t)
		}
	collect:
		for {
			select {
			case t := <-q:
				parts = append(parts, t)
			case <-time.After(settle):
				break collect
			case <-d.ctx.Done():
				return
			}
		}

		typingCtx, stopTyping := context.WithCancel(d.ctx)
		go func() {
			for {
				d.out.Typing(typingCtx, replyTo)
				select {
				case <-typingCtx.Done():
					return
				case <-time.After(4 * time.Second):
				}
			}
		}()
		replies, err := d.a.agent.Handle(d.ctx, handle, strings.Join(parts, "\n"))
		stopTyping()

		if err != nil {
			d.a.log.Error("agent", "from", handle, "err", err)
			replies = []string{"Секунду, у меня что-то подвисло 🙈 Напиши ещё раз чуть позже"}
		}
		for i, text := range replies {
			if i > 0 {
				time.Sleep(700 * time.Millisecond)
			}
			if err := d.out.Send(d.ctx, replyTo, text); err != nil {
				d.a.log.Error("send", "to", replyTo, "err", err)
				break
			}
		}
	}
}

// ---------- chat: talk to Ziz in the terminal ----------

type consoleSender struct{}

func (consoleSender) Send(_ context.Context, _ string, text string) error {
	fmt.Printf("\n⏰ Ziz: %s\nты: ", text)
	return nil
}

func chat(ctx context.Context) error {
	a, err := setup()
	if err != nil {
		return err
	}
	const me = "console"
	go (&scheduler.Scheduler{Store: a.store, Sender: consoleSender{}, Log: a.log, Interval: 5 * time.Second}).Run(ctx)

	fmt.Println("Ziz в терминале. Пиши сообщения, /reset — забыть переписку, Ctrl+C — выход.")
	in := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("ты: ")
		if !in.Scan() {
			return nil
		}
		text := strings.TrimSpace(in.Text())
		if text == "" {
			continue
		}
		replies, err := a.agent.Handle(ctx, me, text)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			fmt.Println("⚠️ ", err)
			continue
		}
		for _, r := range replies {
			fmt.Println("Ziz:", r)
		}
	}
}

// ---------- doctor & send ----------

func doctor(ctx context.Context, plugins []Channel) error {
	ok := func(name string, err error) {
		if err != nil {
			fmt.Printf("❌ %s: %v\n", name, err)
		} else {
			fmt.Printf("✅ %s\n", name)
		}
	}
	cfg, err := config.Load(".env")
	ok(".env и API-ключ", err)
	if err != nil {
		return nil
	}
	fmt.Printf("   %s / %s, каналы: %s, город %d, белый список: %d\n",
		cfg.Provider, cfg.Model, strings.Join(cfg.Channels, ","), cfg.DefaultCity, len(cfg.AllowedHandles))

	if cfg.Has(config.ChannelTelegram) {
		name, err := telegram.New(cfg.TelegramToken, newLogger()).Me(ctx)
		if err == nil {
			fmt.Printf("✅ Telegram: бот @%s\n", name)
		} else {
			ok("Telegram", err)
		}
	}
	if cfg.Has(config.ChannelIMessage) {
		bridge := &imessage.Bridge{DBPath: cfg.ChatDB, Log: newLogger()}
		ok("доступ к Messages (chat.db)", bridge.Check(ctx))
	}
	enabled, err := enabledPlugins(cfg, plugins)
	if err != nil {
		ok("каналы", err)
	}
	for _, p := range enabled {
		status, err := p.Check(ctx, cfg)
		if err == nil {
			fmt.Printf("✅ %s: %s\n", p.Name(), status)
		} else {
			ok(p.Name(), err)
		}
	}

	resp, err := newLLM(cfg).Create(ctx, claude.Request{
		MaxTokens: 32, Messages: []claude.Message{claude.UserText("Скажи одно слово: «работаю»")},
	})
	if err == nil {
		fmt.Printf("✅ модель %s отвечает: %q\n", cfg.Model, trim(resp.Text(), 60))
	} else {
		ok("модель "+cfg.Model, err)
	}

	movies, err := kino.New().Movies(ctx, cfg.DefaultCity, time.Now(), time.Now().AddDate(0, 0, 3))
	if err == nil {
		fmt.Printf("✅ kino.kz: %d фильмов в прокате\n", len(movies))
	} else {
		ok("kino.kz", err)
	}
	return nil
}

func sendOnce(ctx context.Context, plugins []Channel, to, text string) error {
	r := router{im: &imessage.Bridge{Log: newLogger()}}
	if strings.HasPrefix(to, "tg:") {
		cfg, err := config.Load(".env")
		if err != nil {
			return err
		}
		r.tg = telegram.New(cfg.TelegramToken, newLogger())
	}
	for _, p := range plugins {
		if strings.HasPrefix(to, p.Prefix()) {
			return errors.New("use `ziz serve` to send through " + p.Name())
		}
	}
	if err := r.Send(ctx, to, text); err != nil {
		return err
	}
	fmt.Println("отправлено ✅")
	return nil
}

func trim(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}
