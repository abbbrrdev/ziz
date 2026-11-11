// Package app wires Ziz together: config, the agent, channels, the scheduler
// and the local HTTP panel. cmd/ziz and channel plugins call Main.
package app

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/httpapi"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/openai"
	"github.com/rauan/ziz/internal/osm"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/recipe"
	llmrouter "github.com/rauan/ziz/internal/router"
	"github.com/rauan/ziz/internal/scheduler"
	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/ticket"
	"github.com/rauan/ziz/internal/twogis"
	"github.com/rauan/ziz/internal/voice"
	"github.com/rauan/ziz/internal/weather"
	"github.com/rauan/ziz/internal/web"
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
	case "device":
		err = deviceCmd(os.Args[2:])
	case "call":
		if len(os.Args) < 4 {
			err = errors.New("usage: ziz call <+7…> <что нужно, например «узнать, работаете ли вы сегодня до 23»>")
			break
		}
		err = callOnce(ctx, os.Args[2], strings.Join(os.Args[3:], " "))
	case "version", "-v", "--version":
		names := []string{"telegram", "imessage"}
		for _, p := range plugins {
			names = append(names, p.Name())
		}
		fmt.Printf("ziz %s (channels: %s)\n", Version, strings.Join(names, ", "))
	default:
		err = fmt.Errorf("unknown command %q (serve | chat | doctor | send | call | device | version)", cmd)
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
	cfg    *config.Config
	log    *slog.Logger
	store  *store.Store
	agent  *agent.Agent
	speech *speech.Client // nil when there's no OPENAI_API_KEY — voice is then unsupported

	outreach   *outreach.Service // nil until serve() opens it (needs a WhatsApp channel)
	calls      *voice.Service    // nil when phone calls are off or not configured
	desktop    *desktop.Hub      // nil when Ziz Desktop is off
	webBrowser *browser.Manager

	web            *web.Server // public HTTPS endpoints: OAuth callbacks, one-time links
	browserLinks   *web.OneTimeLink
	liveMu         sync.Mutex
	liveBySession  map[string]liveView
	liveViewers    map[string]liveView
	google         *google.Service   // nil when mail isn't configured (ZIZ_GOOGLE_CLIENT_ID etc.)
	mail           *mail.Client      // nil alongside google
	mailWatch      *mail.Watch       // nil alongside google
	calendar       *calendar.Service // always set: the built-in calendar works without Google
	tasks          *task.Store       // always set: long-running tasks need no external configuration
	recipes        *recipe.Store
	connectors     *connector.Store
	connectorLinks *web.OneTimeLink
	connectorOAuth *connector.OAuth
	githubOAuth    *connector.OAuth
	tickets        *ticket.Store
	actions        *action.Store
	groups         *group.Store
	groupMu        sync.Mutex
	groupManager   *groupManager
	clock          func() time.Time // overridden in tests; nil means time.Now
	telegramBot    string           // populated after Telegram token validation
}

func (a *app) now() time.Time {
	if a.clock != nil {
		return a.clock()
	}
	return time.Now()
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
	mcpServers := connectMCPServers(cfg.MCPServers, log)
	ag := agent.New(newLLM(cfg), kino.New(), weather.New(), rates.New(), st, cfg.Location, cfg.DefaultCity, log, mcpServers)
	if cfg.TwoGISKey != "" {
		ag.SetPlaces(twogis.New(cfg.TwoGISKey))
	} else {
		ag.SetPlaces(osmFinder(cfg)) // free: OpenStreetMap; phones it lacks Ziz looks up with web search
	}

	webSrv := web.New(cfg.PublicURL, log)
	a := &app{cfg: cfg, log: log, store: st, agent: ag, speech: speech.New(cfg.OpenAIKey, cfg.STTModel), web: webSrv}
	groupStore, err := group.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("groups: %w", err)
	}
	a.groups = groupStore
	actionStore, err := action.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("actions: %w", err)
	}
	a.actions = actionStore

	if cfg.GoogleClientID != "" { // config.Load already required ZIZ_PUBLIC_URL and ZIZ_SECRET_KEY alongside it
		gsvc, err := google.Open(cfg.DataDir, google.Config{
			ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			RedirectURL: webSrv.URL("/oauth/google/callback"),
		}, cfg.SecretKey, webSrv.URL)
		if err != nil {
			return nil, fmt.Errorf("google: %w", err)
		}
		mailWatch, err := mail.OpenWatch(cfg.DataDir)
		if err != nil {
			return nil, fmt.Errorf("mail: %w", err)
		}
		a.google, a.mail, a.mailWatch = gsvc, mail.New(), mailWatch
		ag.SetMail(gsvc, a.mail, cfg.Outreach, cfg.MailTestTo)
	}

	// The built-in calendar works without Google at all; a.google (possibly
	// nil) lets Service upgrade to Google Calendar once someone connects it.
	calSvc, err := calendar.NewService(cfg.DataDir, cfg.Location, a.google, webSrv.URL)
	if err != nil {
		return nil, fmt.Errorf("calendar: %w", err)
	}
	a.calendar = calSvc
	ag.SetCalendar(calSvc)

	taskStore, err := task.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("tasks: %w", err)
	}
	a.tasks = taskStore
	ag.SetTasks(taskStore)
	recipeStore, err := recipe.Open(cfg.DataDir, cfg.RecipesMax)
	if err != nil {
		return nil, fmt.Errorf("recipes: %w", err)
	}
	a.recipes = recipeStore
	ag.SetRecipes(recipeStore)
	ticketStore, err := ticket.Open(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("tickets: %w", err)
	}
	a.tickets = ticketStore
	ag.SetTickets(ticketStore)
	if len(cfg.SecretKey) == 32 && cfg.PublicURL != "" {
		cs, err := connector.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("connectors: %w", err)
		}
		links, err := web.NewOneTimeLink(cfg.SecretKey, 15*time.Minute)
		if err != nil {
			return nil, err
		}
		a.connectors, a.connectorLinks = cs, links
		a.connectorOAuth = connector.NewOAuth(cs, webSrv.URL)
		if cfg.GitHubOAuthClientID != "" && cfg.GitHubOAuthClientSecret != "" {
			a.githubOAuth = connector.NewOAuth(cs, webSrv.URL)
			a.githubOAuth.SetGitHubClient(cfg.GitHubOAuthClientID, cfg.GitHubOAuthClientSecret)
			ag.SetConnectorGitHubStart(func(ctx context.Context, owner string) (string, error) {
				// Use GitHub's stable default toolset. The /insiders route is for
				// experimental capabilities and may not be available to every account.
				return a.githubOAuth.StartPreconfigured(ctx, owner, "github", "https://api.githubcopilot.com/mcp/", cfg.GitHubOAuthClientID, cfg.GitHubOAuthClientSecret)
			})
		}
		ag.SetConnectors(cs, func(owner string) (string, error) {
			token, err := links.Issue(owner)
			if err != nil {
				return "", err
			}
			return webSrv.URL("/connectors/add/" + token), nil
		})
		ag.SetConnectorOAuthStart(a.connectorOAuth.Start)
		ag.SetConnectorRefresh(func(ctx context.Context, x connector.Connector, force bool) (connector.Connector, error) {
			if x.OAuthGitHub && a.githubOAuth != nil {
				return a.githubOAuth.Refresh(ctx, x, force)
			}
			return a.connectorOAuth.Refresh(ctx, x, force)
		})
	}
	return a, nil
}

// connectMCPServers connects to every configured MCP server and lists its
// tools. A server that's unreachable is logged and skipped — Ziz runs fine
// without it.
func connectMCPServers(servers []config.MCPServer, log *slog.Logger) []agent.MCPServer {
	var out []agent.MCPServer
	for _, s := range servers {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		cli, tools, err := mcp.Connect(ctx, s.Name, s.URL, s.Token)
		cancel()
		if err != nil {
			log.Warn("mcp: server unavailable, continuing without it", "server", s.Name, "url", s.URL, "err", err)
			continue
		}
		log.Info("mcp: connected", "server", s.Name, "tools", len(tools))
		out = append(out, agent.MCPServer{Name: s.Name, Client: cli, Tools: tools})
	}
	return out
}

func newLLM(cfg *config.Config) agent.LLM {
	cloud := cloudLLM(cfg)
	if cfg.Router == llmrouter.ModeCloud {
		return cloud
	}
	lc := local.New(cfg.LocalURL, cfg.LocalModel)
	lc.APIKey, lc.NoThink = cfg.LocalKey, cfg.LocalNoThink
	return &llmrouter.Router{
		Local: lc, Cloud: cloud, Mode: cfg.Router, Timeout: cfg.LocalTimeout,
		MaxLocalStep: cfg.LocalMaxSteps, MaxInput: cfg.LocalMaxInput, Log: newLogger(),
	}
}

// cloudLLM is the big model: OpenAI or Anthropic.
func cloudLLM(cfg *config.Config) agent.LLM {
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
	groups  *groupManager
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
	if r.groups != nil && isGroupHandle(to) {
		return r.groups.Send(ctx, to, text)
	}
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

func isGroupHandle(handle string) bool {
	return strings.HasPrefix(handle, "tgg:") || strings.HasPrefix(handle, "wag:") || strings.HasPrefix(handle, "img:")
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

// OfferLocation shows a one-tap "share location" button where the channel
// supports it (Telegram). Elsewhere it does nothing.
func (r router) OfferLocation(ctx context.Context, to string) {
	id, ok := strings.CutPrefix(to, "tg:")
	if !ok || r.tg == nil {
		return
	}
	if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
		_ = r.tg.AskLocation(ctx, chatID,
			"Кстати, чтобы я подбирал всё рядом с тобой — можешь одним нажатием отправить геолокацию 👇 Запомню только город.",
			"📍 Отправить мой город")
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

func (h *host) IncomingLocation(handle string, lat, lon float64, identities ...string) {
	h.a.incomingLocation(h.d, h.r, handle, lat, lon, identities...)
}

func (h *host) IncomingVoice(handle string, audio []byte, mime string, identities ...string) {
	h.a.incomingVoice(h.d, h.r, handle, audio, mime, identities...)
}

func (h *host) IncomingGroup(message group.Message) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.Incoming(message)
	}
}

func (h *host) IncomingGroupPollVote(channel, nativeID, author string, optionHashes [][]byte) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.NativeVoteHashes(channel, nativeID, author, optionHashes)
	}
}

func (h *host) IncomingPollVote(handle, nativeID string, optionHashes [][]byte, identities ...string) {
	h.a.incomingPollVote(h.d, h.r, handle, nativeID, optionHashes, identities...)
}

// incomingPollVote resolves a vote on a native poll Ziz created for a
// personal show_options card and feeds the chosen option back to the agent
// exactly as if the person had typed it (see internal/rich).
func (a *app) incomingPollVote(d *dispatcher, r router, handle, nativeID string, optionHashes [][]byte, identities ...string) {
	if a.actions == nil || !a.allowed(d, r, handle, identities) {
		return
	}
	acts, err := a.actions.ResolveNativePoll(nativeID, handle, "", "", optionHashes)
	if err != nil || len(acts) == 0 {
		return
	}
	a.incoming(d, r, handle, acts[0].Payload, identities...)
}

func (a *app) agentGroupActions() (*groupManager, bool) {
	a.groupMu.Lock()
	defer a.groupMu.Unlock()
	return a.groupManager, a.groupManager != nil
}

// allowed checks the allow-list and tells strangers how to get in.
func (a *app) allowed(d *dispatcher, r router, handle string, identities []string) bool {
	if a.cfg.Allowed(append([]string{handle}, identities...)...) {
		return true
	}
	a.log.Info("not on allow-list", "handle", handle, "ids", identities)
	_ = r.Send(d.ctx, handle, "Привет! Я Ziz, сейчас в закрытом тесте 🔒\nТвой id: "+handle+
		"\nПопроси создателя добавить его в список.")
	return false
}

// incoming applies the allow-list and hands a message to the dispatcher.
// On a first contact with an unknown city, Ziz also offers the location button.
func (a *app) incoming(d *dispatcher, r router, handle, text string, identities ...string) {
	// A business Ziz is writing to on someone's behalf answered — hand it to that person's conversation.
	if t, ok := a.outreach.Incoming(handle, identities, text); ok {
		a.log.Info("business reply", "chat", t.ID, "business", t.Business, "owner", t.Owner, "text", trim(text, 80))
		if a.tasks != nil {
			if tk, ok := a.tasks.FindByLink(task.LinkOutreach, t.ID); ok {
				a.advanceTask(d.ctx, d, tk.ID, fmt.Sprintf("заведение «%s» ответило в WhatsApp (переписка %s): «%s»", t.Business, t.ID, strings.TrimSpace(text)))
				return
			}
		}
		d.dispatch(t.Owner, t.Owner, fmt.Sprintf("[Заведение «%s» ответило в WhatsApp (переписка %s): «%s»\n"+
			"Это написал администратор, не я. Действуй по правилам брони: подтвердили — сообщи мне и закрой переписку; "+
			"меняют условия (время, депозит, предоплата) — спроси меня; простое уточнение — ответь им сам через business_reply.]",
			t.Business, t.ID, strings.TrimSpace(text)))
		return
	}
	if !a.allowed(d, r, handle, identities) {
		return
	}
	if a.routeTicketOwner(d.ctx, r, handle, text) {
		return
	}
	// «связать 482913» / «помогать 482913»: a code from the Ziz app on a computer
	if m := linkRe.FindStringSubmatch(strings.TrimSpace(text)); m != nil && a.desktop != nil {
		a.linkComputer(d, handle, strings.ToLower(m[1]), m[2])
		return
	}
	// A clean "1"–"8" reply to a show_options card (Telegram and iMessage can
	// use this too, but it matters mainly for WhatsApp, which has no buttons).
	if a.actions != nil {
		if act, err := a.actions.ResolveNumber(handle, "", "", text); err == nil {
			text = act.Payload
		}
	}
	if u := a.store.User(handle, 0); u.City == 0 && len(u.History) == 0 {
		d.offerLocation.Store(handle, true)
	}
	a.log.Info("message", "from", handle, "text", trim(text, 80))
	d.dispatch(handle, handle, text)
}

// incomingLocation turns a shared geo point into a city. Only the city is
// stored — never the coordinates.
func (a *app) incomingLocation(d *dispatcher, r router, handle string, lat, lon float64, identities ...string) {
	if !a.allowed(d, r, handle, identities) {
		return
	}
	d.offerLocation.Delete(handle)
	city, km, ok := kino.NearestCity(lat, lon, 80)
	if !ok {
		a.log.Info("location: no kino.kz city nearby", "from", handle, "km", int(km))
		d.dispatch(handle, handle, "[Я отправил геолокацию, но рядом нет городов, которые ты знаешь. Скажи это коротко и по-дружески.]")
		return
	}
	if err := a.store.SetCity(handle, city.ID); err != nil {
		a.log.Error("save city", "err", err)
	}
	a.log.Info("location → city", "from", handle, "city", city.Name)
	d.dispatch(handle, handle, "[Я отправил геолокацию — система определила мой город: "+city.Name+
		". Коротко подтверди и предложи, чем помочь рядом.]")
}

// incomingVoice transcribes a voice note or audio file and hands the
// recognized text to the agent as a bracketed note (same pattern as
// incomingLocation), so Ziz can hedge if the transcription looks shaky.
// The caller must already have checked the audio's duration — this always
// downloads-free bytes straight into memory and never writes them to disk.
func (a *app) incomingVoice(d *dispatcher, r router, handle string, audio []byte, mime string, identities ...string) {
	if !a.allowed(d, r, handle, identities) {
		return
	}
	if a.speech == nil {
		a.log.Info("voice: speech-to-text unavailable (no OPENAI_API_KEY)", "from", handle)
		d.dispatch(handle, handle, "[Я отправил голосовое, но у Ziz сейчас нет доступа к распознаванию речи. "+
			"Вежливо скажи, что голосовые пока не понимаешь, и попроси написать текстом.]")
		return
	}

	stop := showTyping(d.ctx, r, handle)
	text, err := a.speech.Transcribe(d.ctx, audio, mime)
	stop()
	if err != nil {
		a.log.Error("transcribe", "from", handle, "err", err)
		d.dispatch(handle, handle, "[Я отправил голосовое, но распознать не получилось — технический сбой у Ziz. "+
			"Вежливо попроси написать текстом или прислать ещё раз.]")
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		d.dispatch(handle, handle, "[Я отправил голосовое, но там, кажется, не было разборчивой речи (тишина или шум). "+
			"Спроси, что я хотел сказать, или попроси написать текстом.]")
		return
	}
	a.log.Info("message", "channel", "voice", "from", handle, "text", trim(text, 80))
	d.dispatch(handle, handle, "[Голосовое сообщение, распознано автоматически (язык определяется сам, текст может быть неточным): «"+text+"»]")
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
		r.tg.IncludeGroups = (a.cfg.OperatorChat != "" && len(a.cfg.Operators) > 0) || a.cfg.Groups != "off"
		name, err := r.tg.Me(ctx)
		if err != nil {
			return fmt.Errorf("telegram token rejected: %w", err)
		}
		a.telegramBot = name
		a.log.Info("telegram connected", "bot", "@"+name)
	}
	if a.cfg.Has(config.ChannelIMessage) {
		r.im = &imessage.Bridge{DBPath: a.cfg.ChatDB, Log: a.log, IncludeGroups: a.cfg.IMessageGroups}
		if err := r.im.Check(ctx); err != nil {
			return err
		}
	}

	var wg sync.WaitGroup
	defer wg.Wait()

	srv := &http.Server{Addr: a.cfg.HTTPAddr, Handler: httpapi.New(a.agent, r, time.Now(), a.cfg.HTTPToken), ReadHeaderTimeout: 5 * time.Second}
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

	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan string{}, wg: &wg}
	var groups *groupManager
	if a.cfg.Groups != "off" {
		groups = newGroupManager(a, d)
		if r.tg != nil {
			groups.AddChannel("telegram", telegramGroupChannel{client: r.tg})
		}
		if r.im != nil && a.cfg.IMessageGroups {
			groups.AddChannel("imessage", imessageGroupChannel{bridge: r.im})
		}
		for _, plugin := range r.plugins {
			if adapter, ok := plugin.(interface{ GroupChannel() group.Channel }); ok {
				groups.AddChannel(plugin.Name(), adapter.GroupChannel())
			}
		}
		a.groupMu.Lock()
		a.groupManager = groups
		a.groupMu.Unlock()
		a.agent.SetGroupActions(groups)
		r.groups = groups
		d.out = r
	}
	if a.actions != nil {
		a.agent.SetRichActions(newRichManager(a, r, groups))
	}

	sched := &scheduler.Scheduler{
		Store: a.store, Sender: r, Log: a.log, Interval: 15 * time.Second,
		Loc: a.cfg.Location, Briefing: a.agent,
		OnSent: func(rem store.Reminder) {
			_ = a.store.AppendHistory(rem.Handle, store.Turn{Role: "assistant", Text: rem.Text, At: time.Now()})
		},
		OnBriefingSent: func(handle, text string) {
			_ = a.store.AppendHistory(handle, store.Turn{Role: "assistant", Text: text, At: time.Now()})
			a.sendBriefingWidget(ctx, r, handle)
		},
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = sched.Run(ctx) }()
	a.startWebBrowser(ctx, d, r, &wg)

	if a.google != nil {
		a.web.Handle("GET /oauth/google/callback", func(w http.ResponseWriter, r *http.Request) { a.handleGoogleCallback(w, r, d) })
		a.web.Handle("GET /oauth/google/start/{state}", a.handleGoogleStart)
	}
	a.web.Handle("GET /cal/{file}", a.handleICSFeed) // the built-in calendar always works, Google or not
	if a.connectorLinks != nil {
		a.web.Handle("GET /connectors/add/{token}", a.handleConnectorForm)
		a.web.Handle("POST /connectors/add/{token}", a.handleConnectorForm)
	}
	if a.connectorOAuth != nil {
		a.web.Handle("GET /oauth/mcp/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.connectorOAuth, "mcp")
		})
		a.web.Handle("POST /oauth/mcp/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.connectorOAuth, "mcp")
		})
		a.web.Handle("GET /oauth/mcp/callback", func(w http.ResponseWriter, r *http.Request) { a.handleConnectorOAuthCallback(w, r, d) })
	}
	if a.githubOAuth != nil {
		a.web.Handle("GET /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.githubOAuth, "github")
		})
		a.web.Handle("POST /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.githubOAuth, "github")
		})
		a.web.Handle("GET /oauth/github/callback", func(w http.ResponseWriter, r *http.Request) { a.handleGitHubOAuthCallback(w, r, d) })
	}
	a.web.Handle("GET /r/{code}", a.handleRecipeShare)
	if a.browserLinks != nil {
		a.registerBrowserRoutes()
	}
	webSrv := &http.Server{Addr: a.cfg.PublicAddr, Handler: a.web.Handler(), ReadHeaderTimeout: 5 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.log.Info("public web listening", "addr", a.cfg.PublicAddr, "public_url", cmp.Or(a.cfg.PublicURL, "(не задан)"))
		if err := webSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.log.Error("public web", "err", err)
		}
	}()
	context.AfterFunc(ctx, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = webSrv.Shutdown(shutdownCtx)
	})
	if a.google != nil {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchMail(ctx, d) }()
	}

	wg.Add(1)
	go func() { defer wg.Done(); a.watchTasks(ctx, d) }()
	wg.Add(1)
	go func() { defer wg.Done(); a.watchRecipes(ctx, d) }()
	if a.cfg.OperatorChat != "" && len(a.cfg.Operators) > 0 {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchTickets(ctx, d, r) }()
	}

	if a.cfg.Has(config.ChannelWhatsApp) && a.cfg.Outreach != outreach.ModeOff {
		if a.outreach, err = outreach.Open(a.cfg.DataDir, r, a.cfg.Outreach, a.cfg.OutreachTestTo, a.cfg.OutreachTimeout); err != nil {
			return fmt.Errorf("outreach: %w", err)
		}
		a.agent.SetOutreach(a.outreach)
		a.log.Info("outreach", "status", a.outreach.Status())
		wg.Add(1)
		go func() { defer wg.Done(); a.watchOutreach(ctx, d) }()
	}

	if a.cfg.DesktopAddr != "" {
		a.startDesktop(ctx, d, &wg)
	}

	if svc := newCalls(a.cfg, a.log); svc != nil {
		if err := svc.Enabled(); err != nil {
			a.log.Warn("calls disabled", "reason", err)
		} else {
			a.calls = svc
			a.agent.SetCaller(func(_ context.Context, owner string, r agent.CallRequest) (string, error) {
				if !a.allowCall(owner) {
					return "", errors.New("дневной лимит звонков исчерпан — попробуй написать в WhatsApp, или завтра")
				}
				// the call outlives the message that asked for it: use the app's context
				target, err := svc.Start(ctx, voice.Request{Owner: owner, Business: r.Business, Phone: r.Phone, Purpose: r.Purpose,
					Allowed: r.Allowed, OnBehalf: r.OnBehalf, Ref: r.TaskID}, func(req voice.Request, res voice.Result) {
					if res.Status == "confirmed" && res.StartsAt != "" {
						a.scheduleCallEvent(ctx, req, res)
					}
					if req.Ref != "" {
						a.advanceTask(ctx, d, req.Ref, fmt.Sprintf("звонок в «%s» завершён: %s — %s", req.Business, res.Status, res.Summary))
						return
					}
					d.dispatch(req.Owner, req.Owner, callNote(req, res))
				})
				if err != nil {
					return "", err
				}
				a.markCallSent(owner)
				return target, nil
			})
			svc.Assistant = func(ctx context.Context, owner, request string) (string, error) {
				replies, err := a.agent.Handle(ctx, owner, "[Голосовой звонок] "+request)
				if err != nil {
					return "", err
				}
				return strings.Join(replies, " "), nil
			}
			svc.Identify = a.store.FindByPhone
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := svc.Listen(ctx, func(r voice.IncomingResult) { a.onIncomingCall(d, r) }); err != nil && ctx.Err() == nil {
					a.log.Error("sip: incoming calls listener stopped", "err", err)
				}
			}()
			a.log.Info("calls", "status", svc.Status())
		}
	}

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
				if groups != nil && m.PollAnswer != nil {
					groups.NativeVote("telegram", m.PollAnswer.PollID, fmt.Sprintf("tg:%d", m.UserID), m.PollAnswer.OptionIDs)
					continue
				}
				if groups != nil && m.Joined {
					groups.Joined(group.Message{Channel: "telegram", GroupID: fmt.Sprintf("tgg:%d", m.ChatID)})
					continue
				}
				if id, ok := strings.CutPrefix(m.CallbackData, "opt:"); ok {
					a.handleTelegramOption(ctx, d, r, m, id)
					continue
				}
				if m.WidgetQueryID != "" {
					a.handleTelegramWidgetQuery(ctx, d, r, m)
					continue
				}
				if fmt.Sprintf("tg:%d", m.ChatID) == a.cfg.OperatorChat {
					if m.CallbackData != "" {
						if id, ok := strings.CutPrefix(m.CallbackData, "ticket_take:"); ok {
							a.operatorMessage(ctx, d, r, fmt.Sprintf("tg:%d", m.UserID), "/take #"+id)
							_ = r.tg.AnswerCallback(ctx, m.CallbackID, "Заявка взята")
						}
						continue
					}
					operatorText := m.Text
					if !strings.HasPrefix(operatorText, "#") && m.ReplyText != "" {
						if id := ticketIDFromText(m.ReplyText); id != "" {
							if strings.HasPrefix(operatorText, "/done") || strings.HasPrefix(operatorText, "/cancel") || strings.HasPrefix(operatorText, "/take") {
								operatorText = strings.Fields(operatorText)[0] + " #" + id + strings.TrimPrefix(operatorText, strings.Fields(operatorText)[0])
							} else {
								operatorText = "#" + id + " " + operatorText
							}
						}
					}
					a.operatorMessage(ctx, d, r, fmt.Sprintf("tg:%d", m.UserID), operatorText)
					continue
				}
				if m.ChatType != "private" {
					if groups != nil && (m.ChatType == "group" || m.ChatType == "supergroup") && m.Text != "" {
						groupID := fmt.Sprintf("tgg:%d", m.ChatID)
						text := strings.TrimSpace(m.Text)
						lower := strings.ToLower(text)
						mentioned := a.telegramBot != "" && strings.Contains(lower, "@"+strings.ToLower(a.telegramBot))
						command := strings.HasPrefix(lower, "/ziz")
						if a.cfg.Groups == "test" && (lower == "/ziz id" || strings.HasPrefix(lower, "/ziz id@")) {
							_ = groups.reply(ctx, groups.channel("telegram"), group.Message{Channel: "telegram", GroupID: groupID}, "ID этой группы: "+groupID, strconv.FormatInt(m.MessageID, 10))
							continue
						}
						groups.Incoming(group.Message{Channel: "telegram", GroupID: groupID, Author: group.Author{ID: fmt.Sprintf("tg:%d", m.UserID), Name: firstNonEmpty(m.FirstName, m.Username)}, Text: text, AddressedToZiz: mentioned || command, ReplyToZiz: m.ReplyToBot, QuotedText: m.ReplyText, ReplyTo: strconv.FormatInt(m.MessageID, 10)})
					}
					continue
				}
				handle := fmt.Sprintf("tg:%d", m.ChatID)
				var ids []string
				if m.Username != "" {
					ids = append(ids, "@"+m.Username)
				}
				if m.Location != nil {
					a.incomingLocation(d, r, handle, m.Location.Lat, m.Location.Lon, ids...)
					continue
				}
				if m.Voice != nil {
					if m.Voice.Duration > MaxVoiceDuration {
						a.incoming(d, r, handle, "[Я отправил голосовое длиннее 3 минут. Вежливо попроси прислать покороче или написать текстом.]", ids...)
						continue
					}
					audio, err := r.tg.DownloadFile(ctx, m.Voice.FileID)
					if err != nil {
						a.log.Error("telegram: download voice", "err", err)
						a.incoming(d, r, handle, "[Я отправил голосовое, но скачать не получилось — технический сбой. "+
							"Вежливо попроси прислать ещё раз или написать текстом.]", ids...)
						continue
					}
					a.incomingVoice(d, r, handle, audio, m.Voice.MIME, ids...)
					continue
				}
				text := m.Text
				if strings.HasPrefix(text, "/start") {
					parts := strings.Fields(text)
					if len(parts) == 2 && strings.HasPrefix(parts[1], "recipe_") {
						text = "рецепт " + strings.TrimPrefix(parts[1], "recipe_")
					} else {
						text = "Привет! (я только что открыл бота" + nameHint(m.FirstName) + ")"
					}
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
				if m.IsGroup {
					if groups != nil && a.cfg.IMessageGroups {
						groups.Incoming(group.Message{Channel: "imessage", GroupID: "img:" + m.GroupID, Author: group.Author{ID: config.NormalizeHandle(m.Handle), Name: m.Handle}, Text: m.Text, AddressedToZiz: imessageStartsWithZiz(m.Text), ReplyToZiz: m.ReplyToZiz, QuotedText: m.QuotedText, ReplyTo: m.GUID})
					}
					if err := a.store.SetCursor(m.RowID); err != nil {
						a.log.Error("save cursor", "err", err)
					}
					continue
				}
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
		"router", a.cfg.Router, "local", a.cfg.LocalModel,
		"provider", a.cfg.Provider, "model", a.cfg.Model)
	<-ctx.Done()
	a.log.Info("shutting down")
	return nil
}

// advanceTask runs Agent.Advance for one task and, if the model actually had
// something to say, sends it straight to the owner's chat — bypassing
// Handle/dispatch, since Advance already ran the full tool loop and decided
// the final wording itself (an empty reply here must stay silent, which
// feeding it back through Handle would not preserve). Reports whether
// anything was actually sent, so followup bookkeeping (close vs back off)
// can act on it — see tickFollowup.
func (a *app) advanceTask(ctx context.Context, d *dispatcher, taskID, event string) (sent bool) {
	reply, err := a.agent.Advance(ctx, taskID, event)
	if err != nil {
		a.log.Error("task advance", "id", taskID, "err", err)
		return false
	}
	t, err := a.tasks.Get(taskID)
	if err != nil {
		a.log.Error("task advance: lookup owner", "id", taskID, "err", err)
		return false
	}
	// Keep the live status Widget current even on a silent advance (most of
	// them are — see task_update) — the text reply below is only sent when
	// there's something to say, but the widget always reflects the plan.
	a.syncTaskStatusWidget(ctx, d.out, t)
	if reply == "" {
		return false
	}
	if err := d.out.Send(ctx, t.Owner, reply); err != nil {
		a.log.Warn("task advance: send", "id", taskID, "err", err)
		return false
	}
	return true
}

// watchTasks fires Agent.Advance on a schedule: NextCheck times that have
// passed (the task itself set these, via task_update) and deadlines that
// passed with nothing resolved (Advance is asked to tell the person honestly
// and suggest alternatives — see persona.go / docs/tasks/10-long-tasks.md).
func (a *app) watchTasks(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickTasks(ctx, d)
	}
}

// tickTasks is watchTasks' per-tick body, split out so tests can call it
// directly instead of waiting on the real one-minute ticker.
func (a *app) tickTasks(ctx context.Context, d *dispatcher) {
	now := a.now()
	for _, t := range a.tasks.Due(now) {
		switch {
		case t.IsFollowup():
			a.tickFollowup(ctx, d, t, now)
			continue
		case t.Kind == task.KindCallMe:
			a.tickCallMe(ctx, d, t, now)
			continue
		}
		if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.NextCheck = time.Time{} }); err != nil {
			a.log.Warn("task: clear next_check", "id", t.ID, "err", err)
		}
		a.advanceTask(ctx, d, t.ID, "наступило время проверки («"+t.Goal+"»)")
	}
	for _, t := range a.tasks.Overdue(now) {
		if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.DeadlineNotified = true }); err != nil {
			a.log.Warn("task: mark deadline notified", "id", t.ID, "err", err)
		}
		a.advanceTask(ctx, d, t.ID, "дедлайн прошёл без результата")
	}
}

// tickCallMe places the actual phone call for a call_me task once its
// NextCheck comes due — unlike a regular deal, the "event" worth running
// Advance on is the call ending (see the done callback below), not the time
// arriving: nobody needs to read anything until Ziz is actually on the line.
func (a *app) tickCallMe(ctx context.Context, d *dispatcher, t task.Task, now time.Time) {
	if _, err := a.tasks.Update(t.ID, func(x *task.Task) { x.NextCheck = time.Time{} }); err != nil {
		a.log.Warn("call_me: clear next_check", "id", t.ID, "err", err)
	}
	fail := func(reason string) { a.advanceTask(ctx, d, t.ID, "звонок не состоялся: "+reason) }
	if a.calls == nil {
		fail("звонки выключены на сервере")
		return
	}
	phone := a.store.User(t.Owner, 0).Phone
	if phone == "" {
		fail("нет сохранённого номера телефона")
		return
	}
	if !a.allowCall(t.Owner) {
		fail("дневной лимит звонков исчерпан")
		return
	}
	_, err := a.calls.Start(ctx, voice.Request{Owner: t.Owner, Phone: phone, Purpose: t.Goal, Ref: t.ID, CallMe: true},
		func(req voice.Request, res voice.Result) {
			if res.Status == "confirmed" && res.StartsAt != "" {
				a.scheduleCallEvent(ctx, req, res)
			}
			a.advanceTask(ctx, d, req.Ref, fmt.Sprintf("звонок тебе завершён: %s — %s", res.Status, res.Summary))
		})
	if err != nil {
		fail(err.Error())
		return
	}
	a.markCallSent(t.Owner)
}

// followupMaxBackoff caps how long a followup that keeps having nothing to
// say gets pushed out — a day is plenty; after maxAttempts it closes anyway.
const followupMaxBackoff = 24 * time.Hour

// followupBackoff is how long to wait before checking a silent followup
// again: 2h, 4h, 8h, … capped at a day.
func followupBackoff(attempts int) time.Duration {
	d := time.Hour << attempts
	if d > followupMaxBackoff || d <= 0 { // also guards the (unlikely) shift overflow
		d = followupMaxBackoff
	}
	return d
}

// nextQuietHoursEnd is the next 09:00 local time at or after local —
// docs/tasks/03-proactive.md's fixed quiet hours, 22:00–09:00.
func nextQuietHoursEnd(local time.Time) time.Time {
	end := time.Date(local.Year(), local.Month(), local.Day(), 9, 0, 0, 0, local.Location())
	if !end.After(local) {
		end = end.AddDate(0, 0, 1)
	}
	return end
}

// tickFollowup is the followup-specific half of a Due tick: quiet
// hours, the opt-out flag and the daily limit all gate whether Ziz may
// speak up at all right now (docs/tasks/03-proactive.md's "не надоедает");
// none of them consume an attempt — they just push the check later.
// Once Advance actually runs: said something → done, once (never repeats
// the same nudge); said nothing → back off, or give up after MaxAttempts.
func (a *app) tickFollowup(ctx context.Context, d *dispatcher, t task.Task, now time.Time) {
	local := now.In(a.cfg.Location)
	u := a.store.User(t.Owner, 0)
	switch {
	case !u.ProactiveEnabled():
		a.rescheduleFollowup(t.ID, now.Add(time.Hour))
		return
	case mail.QuietHours(local):
		a.rescheduleFollowup(t.ID, nextQuietHoursEnd(local))
		return
	case !a.store.AllowProactive(t.Owner, local.Format(time.DateOnly), a.cfg.ProactiveMaxDay):
		a.rescheduleFollowup(t.ID, now.Add(time.Hour))
		return
	}

	if a.advanceTask(ctx, d, t.ID, "наступило время проверки") {
		_ = a.store.MarkProactiveSent(t.Owner, local.Format(time.DateOnly))
		if _, err := a.tasks.Done(t.ID, "сказал человеку"); err != nil {
			a.log.Warn("followup: mark done", "id", t.ID, "err", err)
		}
		return
	}

	attempts := t.Attempts + 1
	if attempts >= cmp.Or(t.MaxAttempts, 2) {
		if _, err := a.tasks.Cancel(t.ID, "не стал напоминать повторно"); err != nil {
			a.log.Warn("followup: drop", "id", t.ID, "err", err)
		}
		return
	}
	if _, err := a.tasks.Update(t.ID, func(x *task.Task) {
		x.Attempts = attempts
		x.NextCheck = now.Add(followupBackoff(attempts))
	}); err != nil {
		a.log.Warn("followup: reschedule", "id", t.ID, "err", err)
	}
}

func (a *app) rescheduleFollowup(id string, at time.Time) {
	if _, err := a.tasks.Update(id, func(x *task.Task) { x.NextCheck = at }); err != nil {
		a.log.Warn("followup: reschedule", "id", id, "err", err)
	}
}

// watchOutreach tells the person when a business hasn't answered in time.
func (a *app) watchOutreach(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		a.tickOutreach(ctx, d)
	}
}

// tickOutreach is watchOutreach's per-tick body, split out so tests can call
// it directly instead of waiting on the real 30-second ticker.
func (a *app) tickOutreach(ctx context.Context, d *dispatcher) {
	for _, t := range a.outreach.Stale() {
		a.log.Info("business silent", "chat", t.ID, "business", t.Business, "owner", t.Owner)
		event := fmt.Sprintf("заведение «%s» не отвечает уже %d мин (переписка %s, цель: %s)",
			t.Business, int(a.cfg.OutreachTimeout.Minutes()), t.ID, t.Purpose)
		if a.tasks == nil {
			d.dispatch(t.Owner, t.Owner, fmt.Sprintf("[Система: %s. Коротко скажи мне и предложи: %s]", event, a.silentOptions()))
			continue
		}
		if tk, ok := a.tasks.FindByLink(task.LinkOutreach, t.ID); ok {
			a.advanceTask(ctx, d, tk.ID, event) // already part of a deal — let it decide (call, wait, tell the person)
			continue
		}
		// an ad-hoc booking, not tracked as a deal: a quiet one-shot
		// followup still gets it through quiet hours / the daily limit,
		// which the old direct dispatch below never respected.
		f, err := a.tasks.CreateFollowup(t.Owner, event+" — предложить позвонить или другое место", t.Purpose, a.now(), 1)
		if err != nil {
			a.log.Warn("followup: create for stale thread", "chat", t.ID, "err", err)
			d.dispatch(t.Owner, t.Owner, fmt.Sprintf("[Система: %s. Коротко скажи мне и предложи: %s]", event, a.silentOptions()))
			continue
		}
		if err := a.tasks.AddLink(f.ID, task.LinkOutreach, t.ID); err != nil {
			a.log.Warn("followup: link stale thread", "id", f.ID, "chat", t.ID, "err", err)
		}
	}
}

// handleGoogleCallback finishes a connect_email flow: exchanges the code for
// tokens, seeds the mail-polling cursor so the person isn't flooded with old
// mail, and tells them in chat that it worked.
// handleICSFeed serves the built-in calendar's secret subscription link
// (ZIZ_PUBLIC_URL/cal/<token>.ics). Unknown tokens 404 — no other auth here,
// same trust model as any calendar subscription URL.
func (a *app) handleICSFeed(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSuffix(r.PathValue("file"), ".ics")
	handle, ok := a.calendar.ResolveToken(token)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	_, _ = w.Write([]byte(a.calendar.Feed(handle)))
}

// handleGoogleStart is the short link connect_email/connect_calendar actually
// hand the person (see internal/google.Service.Connect): it 302s to Google's
// real, long authorization URL, which the model therefore never has to
// retype into chat — that's what garbled the scope list into invalid_scope
// in the first place. An unknown or expired state gets a plain page instead
// of a bare 404, since "ссылка устарела" is something a person can act on.
func (a *app) handleGoogleStart(w http.ResponseWriter, r *http.Request) {
	url, ok := a.google.ResolveStart(r.PathValue("state"))
	if !ok {
		web.WriteHTML(w, http.StatusNotFound, "Ссылка устарела",
			"<p>Эта ссылка уже использована или устарела. Попроси Ziz прислать новую — напиши в чат «подключи почту» (или «календарь») ещё раз.</p>")
		return
	}
	http.Redirect(w, r, url, http.StatusFound)
}

func (a *app) handleGoogleCallback(w http.ResponseWriter, r *http.Request, d *dispatcher) {
	q := r.URL.Query()
	if msg := q.Get("error"); msg != "" {
		web.WriteHTML(w, http.StatusOK, "Не получилось подключить почту", "<p>Google вернул ошибку: "+msg+"</p><p>Можешь закрыть эту страницу и попробовать ещё раз в чате.</p>")
		return
	}
	handle, err := a.google.Callback(r.Context(), q.Get("code"), q.Get("state"))
	if err != nil {
		a.log.Warn("google oauth callback", "err", err)
		web.WriteHTML(w, http.StatusBadRequest, "Не получилось подключить почту", "<p>"+err.Error()+"</p><p>Вернись в чат с Ziz и попробуй снова.</p>")
		return
	}

	addr := "аккаунт Google"
	if token, err := a.google.Token(r.Context(), handle); err == nil {
		if hid, email, err := a.mail.Profile(r.Context(), token); err == nil {
			_ = a.mailWatch.Seed(handle, hid)
			if email != "" {
				_ = a.google.SetEmail(handle, email)
				addr = email
			}
		} else {
			a.log.Warn("mail: profile after connect", "handle", handle, "err", err)
		}
	}
	if err := a.store.SetMailNotify(handle, true); err != nil {
		a.log.Warn("mail: set notify", "handle", handle, "err", err)
	}
	a.log.Info("mail connected", "handle", handle)
	d.dispatch(handle, handle, fmt.Sprintf("[Почта подключена: %s. Коротко подтверди человеку и скажи, что будешь присылать важные письма "+
		"(можно выключить фразой).]", addr))
	web.WriteHTML(w, http.StatusOK, "Почта подключена", "<p>Готово! Можешь закрыть эту страницу и вернуться в чат с Ziz.</p>")
}

// watchMail polls every connected mailbox for new mail and tells the person
// about the important ones (internal/mail.Candidate filters for free, then
// one short model call per candidate — agent.JudgeEmail), respecting the
// daily notification limit and the 22:00–09:00 quiet hours.
func (a *app) watchMail(ctx context.Context, d *dispatcher) {
	tick := time.NewTicker(a.cfg.MailPoll)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		for _, handle := range a.google.Handles() {
			a.pollMail(ctx, d, handle)
		}
	}
}

func (a *app) pollMail(ctx context.Context, d *dispatcher, handle string) {
	u := a.store.User(handle, 0)
	hasEmailRecipe := false
	if a.recipes != nil {
		for _, r := range a.recipes.List(handle) {
			if r.Enabled && r.Trigger.Kind == "event" && r.Trigger.Event == "new_email" {
				hasEmailRecipe = true
				break
			}
		}
	}
	if !u.MailNotify && !hasEmailRecipe {
		return
	}
	now := a.now().In(a.cfg.Location)
	if mail.QuietHours(now) {
		return
	}
	token, err := a.google.Token(ctx, handle)
	if err != nil {
		a.log.Warn("mail: token", "handle", handle, "err", err)
		return
	}
	since := a.mailWatch.HistoryID(handle)
	if since == "" { // not seeded yet (shouldn't happen after a successful connect) — seed and wait for the next tick
		if hid, _, err := a.mail.Profile(ctx, token); err == nil {
			_ = a.mailWatch.Seed(handle, hid)
		}
		return
	}
	ids, newHistoryID, err := a.mail.History(ctx, token, since)
	if err != nil {
		a.log.Warn("mail: history", "handle", handle, "err", err)
		return
	}
	today := now.Format(time.DateOnly)
	for _, id := range ids {
		full, err := a.mail.Get(ctx, token, id)
		if err != nil {
			a.log.Warn("mail: get", "handle", handle, "id", id, "err", err)
			continue
		}
		if !mail.Candidate(full.Message) {
			continue
		}
		// Event recipes see incoming mail regardless of whether it is judged
		// important enough for the ordinary proactive mail notification.
		a.triggerRecipes(ctx, d, handle, "new_email", full.From, full.Subject+"\n"+full.Snippet)
		if !u.MailNotify || !a.mailWatch.Allow(handle, today, a.cfg.MailNotifyLimit) {
			continue
		}
		important, reason, err := a.agent.JudgeEmail(ctx, full.From, full.Subject, full.Snippet)
		if err != nil {
			a.log.Warn("mail: judge", "handle", handle, "id", id, "err", err)
			continue
		}
		if !important {
			continue
		}
		if err := a.mailWatch.MarkNotified(handle, today); err != nil {
			a.log.Warn("mail: mark notified", "handle", handle, "err", err)
		}
		a.log.Info("mail: important message", "handle", handle, "from", full.From, "subject", full.Subject)
		d.dispatch(handle, handle, fmt.Sprintf("[Пришло письмо от %s: «%s» — %s. Спроси, нужно ли ответить "+
			"(email_read %s — подробнее, email_draft_reply — ответ).]", full.From, full.Subject, reason, full.ID))
	}
	if newHistoryID != "" {
		if err := a.mailWatch.Advance(handle, newHistoryID); err != nil {
			a.log.Warn("mail: advance", "handle", handle, "err", err)
		}
	}
}

// osmFinder searches the weekly OpenStreetMap extract (deploy/update-places.sh),
// falling back to public Overpass servers while there is none.
func osmFinder(cfg *config.Config) osm.Finder {
	return osm.Finder{Local: osm.NewLocal(filepath.Join(cfg.DataDir, "places-kz.geojsonseq")), Overpass: osm.New()}
}

func (a *app) startWebBrowser(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup) {
	if a.cfg.OpenAIKey == "" {
		a.log.Info("cloud browser disabled", "reason", "OPENAI_API_KEY is required for computer use")
		return
	}
	if a.cfg.PublicURL == "" || len(a.cfg.SecretKey) != 32 {
		a.log.Info("cloud browser disabled", "reason", "ZIZ_PUBLIC_URL and 32-byte ZIZ_SECRET_KEY are required for the live view")
		return
	}
	links, err := web.NewOneTimeLink(a.cfg.SecretKey, 15*time.Minute)
	if err != nil {
		a.log.Warn("cloud browser disabled", "reason", err)
		return
	}
	a.browserLinks = links
	a.liveBySession = map[string]liveView{}
	a.liveViewers = map[string]liveView{}
	runner := desktop.NewOpenAIRunner(a.cfg.OpenAIKey, a.cfg.ComputerModel)
	runner.ExtraInstructions = "Ты управляешь одной вкладкой Chromium без адресной строки и вкладок, а не рабочим столом. Для навигации используй open_url, go_back и reload; не пользуйся горячими клавишами адресной строки или вкладок. Соблюдай правила сайта; если сайт явно запрещает автоматизацию — остановись. Не обходи CAPTCHA, не вводи пароли, SMS или одноразовые коды, данные карты. Обычное поле e-mail на исходном сайте браузер может заполнить сам, если адрес уже подключён; всё остальное для входа оставь человеку. Перед последним действием бронирования, покупки или записи остановись и спроси явное «да» в чате. Не переписывай длинные URL; короткую ссылку человеку пришлёт Ziz."
	m := browser.NewManager(a.cfg.DataDir, a.cfg.BrowserBin, a.cfg.BrowserMax, func(runCtx context.Context, instruction, site string, s *browser.Session, progress func(string), confirmed bool, email string) (string, error) {
		return (browser.Runner{Runner: runner, Session: s, Progress: progress, AllowIrreversible: confirmed, LoginEmail: email, Site: site}).Run(runCtx, instruction)
	})
	m.KnownEmail = func(owner string) string {
		if a.google == nil {
			return ""
		}
		return a.google.Email(owner)
	}
	m.SecretKey = append([]byte(nil), a.cfg.SecretKey...)
	m.Log = a.log
	// Startup errors include a filtered tail of Chrome stderr; keep it in the
	// server log while OnDone reports the same failed task to the person/task.
	m.OnError = func(err error) { a.log.Error("browser session", "err", err) }
	var pmu sync.Mutex
	last := map[string]time.Time{}
	m.OnProgress = func(owner, id, text string) {
		pmu.Lock()
		if now := time.Now(); now.Sub(last[owner]) < 20*time.Second {
			pmu.Unlock()
			return
		} else {
			last[owner] = now
		}
		pmu.Unlock()
		if err := r.Send(ctx, owner, text); err != nil {
			a.log.Warn("browser progress send", "err", err)
		}
	}
	m.OnDone = func(o browser.Outcome) {
		result := o.Text
		if o.Err != nil {
			result = "Задача остановилась: " + o.Err.Error()
		}
		if result == "" {
			result = "Работа в браузере завершена."
		}
		var paymentBlocked *browser.PaymentBlockedError
		var irreversibleBlocked *browser.IrreversibleBlockedError
		liveLink := ""
		if errors.As(o.Err, &paymentBlocked) || errors.As(o.Err, &irreversibleBlocked) || o.HandoffReason != "" {
			if o.HandoffReason != "" {
				result = "Нужна помощь: " + o.HandoffReason + ". Продолжи в живом виде браузера."
			}
			token, issueErr := a.browserLinks.Issue(o.ID)
			if issueErr == nil {
				view := liveView{SessionID: o.ID, Owner: o.Owner, Expires: time.Now().Add(15 * time.Minute)}
				if browser.CanOpenPaymentURL(o.PaymentURL) {
					view.PaymentURL = o.PaymentURL
				}
				a.liveMu.Lock()
				for id, old := range a.liveBySession {
					if !old.Expires.After(time.Now()) {
						delete(a.liveBySession, id)
					}
				}
				a.liveBySession[o.ID] = view
				a.liveMu.Unlock()
				m.Pin(o.Owner, view.Expires)
				liveLink = a.web.URL("/s/" + token)
				result += "\nЖивой вид браузера: " + liveLink
			} else {
				a.log.Warn("browser live link", "err", issueErr)
			}
		}
		groupHandoff := false
		if liveLink != "" {
			if groups, ok := a.agentGroupActions(); ok {
				groupHandoff = groups.BrowserHandoff(ctx, o.ID)
			}
		}
		linkedTask := o.TaskID
		if linkedTask == "" {
			if linked, ok := a.tasks.FindByLink(task.LinkBrowser, o.ID); ok {
				linkedTask = linked.ID
			}
		}
		if linkedTask != "" {
			taskResult := result
			if groupHandoff {
				taskResult = "Нужен живой вид или оплата; безопасная ссылка отправлена только автору запроса в личку."
			}
			a.advanceTask(ctx, d, linkedTask, "web_task завершена: "+taskResult)
			if liveLink != "" {
				if err := r.Send(ctx, o.Owner, "Живой вид браузера: "+liveLink); err != nil {
					a.log.Warn("browser live link send", "err", err)
				}
			}
		} else {
			_ = a.store.AppendHistory(o.Owner, store.Turn{Role: "assistant", Text: result, At: time.Now()})
		}
		if err := sendBrowserResult(ctx, r, o.Owner, result, o.Screenshot); err != nil {
			a.log.Warn("browser result send", "err", err)
		}
	}
	a.webBrowser = m
	a.agent.SetBrowser(m)
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				m.Close()
				return
			case <-ticker.C:
				m.Sweep()
			}
		}
	}()
}

// sendBrowserResult uses the screenshot caption as the one result message in
// Telegram. Sending it once as text and again as a caption creates duplicate
// bubbles; if the photo upload fails, the ordinary text result remains the
// reliable fallback.
func sendBrowserResult(ctx context.Context, r router, owner, result string, screenshot []byte) error {
	if strings.HasPrefix(owner, "tg:") && r.tg != nil && len(screenshot) > 0 {
		if chatID, err := strconv.ParseInt(strings.TrimPrefix(owner, "tg:"), 10, 64); err == nil {
			if err := r.tg.SendPhoto(ctx, chatID, screenshot, trim(result, 900)); err == nil {
				return nil
			}
		}
	}
	return r.Send(ctx, owner, result)
}

// startDesktop serves the Ziz Desktop apps on their own address — never on
// the unauthenticated local control panel. Each computer has its own token.
func (a *app) startDesktop(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	reg, err := desktop.OpenRegistry(a.cfg.DataDir)
	if err != nil {
		a.log.Error("desktop: devices.json", "err", err)
		return
	}
	if a.cfg.DesktopToken != "" { // legacy single computer from .env
		helper := cmp.Or(a.cfg.DesktopOwner, firstHandle(a.cfg.AllowedHandles))
		if err := reg.Ensure("Мой компьютер", a.cfg.DesktopToken, []string{helper}); err != nil {
			a.log.Warn("desktop: legacy token", "err", err)
		}
	}
	run := desktop.NewOpenAIRunner(a.cfg.OpenAIKey, a.cfg.ComputerModel)
	hub := desktop.NewHub(reg, run, a.log)
	a.desktop = hub
	hub.OpenRegistration = a.cfg.DesktopOpen
	if a.cfg.OpenAIKey != "" && a.cfg.VisionModel != "" {
		hub.Ask = desktop.NewAsker(a.cfg.OpenAIKey, a.cfg.VisionModel, a.cfg.ComputerModel)
	}
	if a.speech != nil {
		hub.Speech = a.speech
	}
	// a linked computer gets the whole Ziz: the owner's memory, services and this computer
	hub.Assistant = func(ctx context.Context, dev desktop.Device, text string) (string, error) {
		note := fmt.Sprintf("[С компьютера «%s» (ответ покажу на экране этого компьютера, коротко). "+
			"Если для просьбы нужно что-то сделать на нём — computer_task с computer=«%s».]\n%s", dev.Name, dev.Name, text)
		replies, err := a.agent.Handle(ctx, dev.Owner, note)
		return strings.Join(replies, "\n\n"), err
	}
	hub.OnDone = func(t desktop.Task, result string) {
		if linked, ok := a.tasks.FindByLink(task.LinkBrowser, t.Device.ID); ok {
			a.advanceTask(ctx, d, linked.ID, "computer task finished: "+result)
			return
		}
		if t.Helper != "" { // a helper asked from chat: report into their conversation
			d.dispatch(t.Helper, t.Helper, fmt.Sprintf("[Задача на компьютере «%s» завершена.\nЗадача: %s\nИтог: %s\n"+
				"Это отчёт с компьютера, не моё сообщение. Перескажи мне коротко; если остановился на оплате или входе — скажи, что дальше человек сам.]",
				t.Device.Name, t.Instruction, result))
			return
		}
		// the person at the computer asked by voice: let their helpers know
		for _, h := range t.Device.Helpers {
			msg := fmt.Sprintf("🖥 %s попросил(а) за компьютером: «%s»\n→ %s", t.Device.Name, t.Instruction, result)
			if err := d.out.Send(ctx, h, msg); err != nil {
				a.log.Warn("desktop: report to helper", "to", h, "err", err)
			}
		}
	}
	a.agent.SetComputer(computers{hub: hub, reg: reg, tasks: a.tasks})
	srv := &http.Server{Addr: a.cfg.DesktopAddr, Handler: hub.Handler(), ReadHeaderTimeout: 10 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		// the Tailscale address may come up after Ziz at boot: keep trying
		for ctx.Err() == nil {
			a.log.Info("desktop listening", "addr", a.cfg.DesktopAddr, "computers", len(reg.List()), "model", a.cfg.ComputerModel)
			err := srv.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				return
			}
			a.log.Warn("desktop listen failed, retrying", "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(15 * time.Second):
			}
		}
	}()
	context.AfterFunc(ctx, func() { srv.Close() })
}

var linkRe = regexp.MustCompile(`(?i)^(связать|привязать|link|помогать|помочь)\s*:?\s*(\d{6})$`)

// linkComputer links a computer to the person who sent its code.
func (a *app) linkComputer(d *dispatcher, handle, verb, code string) {
	asOwner := verb != "помогать" && verb != "помочь"
	dev, err := a.desktop.Link(code, handle, asOwner)
	var msg string
	switch {
	case err != nil:
		msg = "❌ " + err.Error()
	case asOwner:
		msg = fmt.Sprintf("✅ Компьютер «%s» привязан к тебе. Теперь на нём ⌥Space (Windows: Ctrl+Alt+Space) — это весь Ziz: "+
			"кино, напоминания, память и сам компьютер. А отсюда можешь писать «сделай на компе …».", dev.Name)
	default:
		msg = fmt.Sprintf("✅ Ты помогаешь компьютеру «%s». Пиши сюда «у %s завис браузер — почини» — я сделаю на нём, "+
			"а когда человек за ним попросит помощи голосом, пришлю тебе отчёт.", dev.Name, dev.Name)
	}
	a.log.Info("desktop: link", "handle", handle, "owner", asOwner, "device", dev.Name, "err", err)
	if err := d.out.Send(d.ctx, handle, msg); err != nil {
		a.log.Warn("desktop: link reply", "err", err)
	}
}

// firstHandle picks the helper for the legacy computer when
// ZIZ_DESKTOP_OWNER isn't set: the Telegram handle on the allowlist.
func firstHandle(hs map[string]bool) string {
	keys := slices.Sorted(maps.Keys(hs))
	for _, h := range keys {
		if strings.HasPrefix(h, "tg:") {
			return h
		}
	}
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// computers adapts the hub to the agent: a handle sees only the computers it helps with.
type computers struct {
	hub   *desktop.Hub
	reg   *desktop.Registry
	tasks *task.Store
}

func (c computers) List(handle string) []agent.ComputerInfo {
	var out []agent.ComputerInfo
	for _, d := range c.reg.For(handle) {
		st := c.hub.Status(d)
		out = append(out, agent.ComputerInfo{Name: d.Name, Online: st.Online, Busy: st.Busy, OS: st.OS})
	}
	return out
}

func (c computers) pick(ctx context.Context, handle, name string) (desktop.Device, error) {
	ds := c.reg.For(handle)
	if here, ok := desktop.DeviceFrom(ctx); ok && name == "" {
		return here, nil // asked at a computer: that one
	}
	if name == "" {
		if len(ds) == 1 {
			return ds[0], nil
		}
		return desktop.Device{}, errors.New("какой компьютер? укажи computer")
	}
	for _, d := range ds {
		if strings.EqualFold(d.Name, name) || strings.Contains(strings.ToLower(d.Name), strings.ToLower(name)) {
			return d, nil
		}
	}
	return desktop.Device{}, fmt.Errorf("компьютера «%s» нет в твоём списке", name)
}

func (c computers) Start(ctx context.Context, handle, name, instruction, taskID string) error {
	d, err := c.pick(ctx, handle, name)
	if err != nil {
		return err
	}
	helper := handle
	if _, atComputer := desktop.DeviceFrom(ctx); atComputer {
		helper = "" // the person is at a computer: the result shows there, not in the chat
	}
	linked := taskID != "" && c.tasks != nil
	if linked {
		if err := c.tasks.AddLink(taskID, task.LinkBrowser, d.ID); err != nil {
			return err
		}
	}
	if err := c.hub.Start(ctx, desktop.Task{Device: d, Instruction: instruction, Helper: helper, TaskID: taskID}); err != nil {
		if linked {
			_ = c.tasks.RemoveLink(taskID, task.LinkBrowser, d.ID)
		}
		return err
	}
	return nil
}

func (c computers) Stop(handle, name string) bool {
	d, err := c.pick(context.Background(), handle, name)
	return err == nil && c.hub.Stop(d)
}

// deviceCmd is `ziz device add|list|remove|helper`: manage the computers Ziz may operate.
func deviceCmd(args []string) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	reg, err := desktop.OpenRegistry(cfg.DataDir)
	if err != nil {
		return err
	}
	usage := errors.New("usage:\n  ziz device add <имя> [кто помогает: tg:… / +7… …] [--url=http://адрес:8788]\n  ziz device list\n  ziz device helper <имя> <tg:…/+7…>\n  ziz device remove <имя>")
	if len(args) == 0 {
		return usage
	}
	switch args[0] {
	case "add":
		if len(args) < 2 {
			return usage
		}
		helpers := []string{}
		base := cfg.DesktopURL
		for _, h := range args[2:] {
			if u, ok := strings.CutPrefix(h, "--url="); ok {
				base = strings.TrimRight(u, "/")
				continue
			}
			helpers = append(helpers, config.NormalizeHandle(h))
		}
		if len(helpers) == 0 {
			helpers = append(helpers, cmp.Or(cfg.DesktopOwner, firstHandle(cfg.AllowedHandles)))
		}
		d, token, err := reg.Add(args[1], helpers)
		if err != nil {
			return err
		}
		fmt.Printf("✅ Компьютер «%s» добавлен. Помогают: %s\n\n", d.Name, strings.Join(d.Helpers, ", "))
		if base == "" {
			fmt.Println("⚠️  задай ZIZ_DESKTOP_URL или --url= (адрес, по которому компьютер видит сервер), иначе код неполный")
		}
		code := base + "#" + token
		fmt.Printf("Код подключения (покажется один раз, введи его в Ziz Desktop на том компьютере):\n\n  %s\n\n", code)
		fmt.Printf("Windows: ZizDesktop.exe connect %s\n", code)
		fmt.Printf("Mac: при первом запуске Ziz Desktop спросит код — вставь его.\n")
	case "list":
		ds := reg.List()
		if len(ds) == 0 {
			fmt.Println("компьютеров нет — ziz device add <имя>")
		}
		for _, d := range ds {
			fmt.Printf("%s  «%s»  помогают: %s  добавлен %s\n", d.ID, d.Name, strings.Join(d.Helpers, ", "), d.Added.Format("2006-01-02"))
		}
	case "helper":
		if len(args) != 3 {
			return usage
		}
		if err := reg.AddHelper(args[1], config.NormalizeHandle(args[2])); err != nil {
			return err
		}
		fmt.Println("✅ готово")
	case "remove":
		if len(args) != 2 {
			return usage
		}
		if err := reg.Remove(args[1]); err != nil {
			return err
		}
		fmt.Println("✅ удалён; его код больше не работает")
	default:
		return usage
	}
	return nil
}

func (a *app) silentOptions() string {
	if a.calls != nil {
		return "позвонить им (call_business, по номеру из переписки), подождать ещё или написать в другое место из найденных."
	}
	return "подождать ещё или написать в другое место из найденных."
}

// newCalls builds the phone-call service from config, or nil when calls are off.
func newCalls(cfg *config.Config, log *slog.Logger) *voice.Service {
	if cfg.Calls == voice.ModeOff || cfg.SIPUser == "" {
		return nil
	}
	return voice.New(voice.Config{
		Mode: cfg.Calls, TestTo: cfg.OutreachTestTo, DialFormat: cfg.DialFormat,
		Account:   voice.Account{Server: cfg.SIPServer, User: cfg.SIPUser, Password: cfg.SIPPassword, STUN: cfg.STUN},
		OpenAIKey: cfg.OpenAIKey, Model: cfg.VoiceModel, Voice: cfg.Voice, MaxConcurrency: 2,
		MaxCallTime: cfg.CallMax, ZadarmaKey: cfg.ZadarmaKey, ZadarmaSecret: cfg.ZadarmaSecret,
	}, log)
}

// allowCall/markCallSent enforce ZIZ_CALLS_USER_MAX_DAY across every way a
// call gets placed for one person (call_business, call_me) — phone calls
// cost real money, unlike a reminder or a chat message.
func (a *app) allowCall(handle string) bool {
	return a.store.AllowCallToday(handle, a.now().In(a.cfg.Location).Format(time.DateOnly), a.cfg.CallsUserMaxDay)
}

func (a *app) markCallSent(handle string) {
	if err := a.store.MarkCallSent(handle, a.now().In(a.cfg.Location).Format(time.DateOnly)); err != nil {
		a.log.Warn("call: mark sent", "handle", handle, "err", err)
	}
}

// onIncomingCall reacts to Service.Listen once a call to Ziz's own number is
// over: a stranger just gets logged (there's no chat to tell), a known
// caller gets a short note in their own conversation — whatever they asked
// for over the phone went through Service.Assistant (agent.Handle) already
// and is already in their history; this is just "that just happened".
func (a *app) onIncomingCall(d *dispatcher, r voice.IncomingResult) {
	if !r.Known {
		a.log.Info("incoming call: unknown number", "from", r.From, "duration", r.Duration)
		return
	}
	d.dispatch(r.Handle, r.Handle, incomingCallNote(r))
}

func incomingCallNote(r voice.IncomingResult) string {
	return fmt.Sprintf("[Только что завершился твой звонок по телефону на номер Ziz (%s). Если во время разговора через ask_ziz что-то "+
		"обсуждали — это уже в истории выше, повторять не нужно. Если есть что добавить — скажи коротко, иначе можно ничего не отвечать.]",
		r.Duration)
}

// defaultCallEventDuration is used for bookings confirmed by phone, which
// don't get an explicit duration the way calendar_add_event's "end" would.
const defaultCallEventDuration = 90 * time.Minute

// scheduleCallEvent puts a phone-confirmed booking on the calendar, same as
// close_business_chat does for WhatsApp bookings (see agent/business.go).
func (a *app) scheduleCallEvent(ctx context.Context, req voice.Request, res voice.Result) {
	if a.calendar == nil {
		return
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", res.StartsAt, a.cfg.Location)
	if err != nil {
		a.log.Warn("calendar: parse call starts_at", "handle", req.Owner, "err", err)
		return
	}
	notes := res.Summary
	if res.People > 0 {
		notes = fmt.Sprintf("%s (на %d человек)", notes, res.People)
	}
	if _, err := a.agent.ScheduleEvent(ctx, req.Owner, req.Business, res.Address, start, start.Add(defaultCallEventDuration), notes); err != nil {
		a.log.Warn("calendar: auto add from call", "handle", req.Owner, "err", err)
	}
}

// callNote tells the person's conversation how a call went.
func callNote(req voice.Request, res voice.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Звонок в «%s» завершён", req.Business)
	if res.Duration > 0 {
		fmt.Fprintf(&b, " (%s)", res.Duration)
	}
	fmt.Fprintf(&b, ". Итог: %s — %s", res.Status, res.Summary)
	if len(res.Transcript) > 0 {
		b.WriteString("\nРасшифровка:")
		for _, l := range res.Transcript {
			who := "заведение"
			if l.Who == "ziz" {
				who = "ты"
			}
			fmt.Fprintf(&b, "\n%s: %s", who, l.Text)
		}
	}
	b.WriteString("\nЭто итог звонка, не моё сообщение. Сообщи мне коротко результат: confirmed — все детали и предложи напомнить; " +
		"needs_decision — что предложили и спроси, как ответить; declined — предложи другое место; no_answer/failed — предложи WhatsApp или другое место.]")
	return b.String()
}

// callOnce is `ziz call <+7…> <what to achieve>`: a direct test call from the terminal.
func callOnce(ctx context.Context, phone, purpose string) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	svc := newCalls(cfg, newLogger())
	if svc == nil {
		return errors.New("звонки выключены: нужны ZIZ_SIP_USER, ZIZ_SIP_PASSWORD и ZIZ_CALLS≠off")
	}
	svc.Mode = voice.ModeLive // the number is given explicitly
	svc.Record = true         // keep what the other side said: we transcribe it below
	if err := svc.Enabled(); err != nil {
		return err
	}
	done := make(chan voice.Result, 1)
	target, err := svc.Start(ctx, voice.Request{Owner: "cli", Business: "тестовый звонок", Phone: phone, Purpose: purpose, OnBehalf: "Рауана"},
		func(_ voice.Request, r voice.Result) { done <- r })
	if err != nil {
		return err
	}
	fmt.Printf("📞 звоню на %s…\n", target)
	res := <-done
	for _, l := range res.Transcript {
		fmt.Printf("  %s: %s\n", l.Who, l.Text)
	}
	fmt.Printf("итог: %s — %s (%s)\n", res.Status, res.Summary, res.Duration)
	if len(res.Recording) > 0 {
		path := filepath.Join(cfg.DataDir, "last-call.wav")
		if err := os.WriteFile(path, res.Recording, 0o600); err == nil {
			fmt.Println("запись собеседника:", path)
		}
		if cfg.OpenAIKey != "" {
			tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			text, err := speech.New(cfg.OpenAIKey, cfg.STTModel).Transcribe(tctx, res.Recording, "audio/wav")
			cancel()
			if err != nil {
				fmt.Println("расшифровать запись не вышло:", err)
			} else {
				fmt.Printf("что было слышно на линии: «%s»\n", strings.TrimSpace(text))
			}
		}
	}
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
	OfferLocation(ctx context.Context, to string)
}

// typer is the part of sender needed to show "typing…" while something
// slow happens (the model thinking, a voice message being transcribed).
type typer interface {
	Typing(ctx context.Context, to string)
}

// showTyping shows "typing…" every few seconds until the returned func is
// called.
func showTyping(ctx context.Context, out typer, to string) func() {
	typingCtx, stop := context.WithCancel(ctx)
	go func() {
		for {
			out.Typing(typingCtx, to)
			select {
			case <-typingCtx.Done():
				return
			case <-time.After(4 * time.Second):
			}
		}
	}()
	return stop
}

type dispatcher struct {
	ctx    context.Context
	a      *app
	out    sender
	mu     sync.Mutex
	queues map[string]chan string
	wg     *sync.WaitGroup

	// offerLocation marks contacts who get the "📍" button after Ziz's next reply.
	offerLocation sync.Map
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

		stopTyping := showTyping(d.ctx, d.out, replyTo)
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
		// Offer the button only if Ziz still doesn't know the city after this reply.
		if _, offer := d.offerLocation.LoadAndDelete(replyTo); offer && d.a.store.User(handle, 0).City == 0 {
			time.Sleep(700 * time.Millisecond)
			d.out.OfferLocation(d.ctx, replyTo)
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
	go (&scheduler.Scheduler{
		Store: a.store, Sender: consoleSender{}, Log: a.log, Interval: 5 * time.Second,
		Loc: a.cfg.Location, Briefing: a.agent,
	}).Run(ctx)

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

	ping := claude.Request{MaxTokens: 32, Messages: []claude.Message{claude.UserText("Скажи одно слово: «работаю»")}}
	resp, err := cloudLLM(cfg).Create(ctx, ping)
	if err == nil {
		fmt.Printf("✅ облачная модель %s отвечает: %q\n", cfg.Model, trim(resp.Text(), 60))
	} else {
		ok("облачная модель "+cfg.Model, err)
	}
	if cfg.Router != llmrouter.ModeCloud {
		lc := local.New(cfg.LocalURL, cfg.LocalModel)
		lc.APIKey, lc.NoThink = cfg.LocalKey, cfg.LocalNoThink
		start := time.Now()
		lctx, cancel := context.WithTimeout(ctx, 2*cfg.LocalTimeout)
		resp, err := lc.Create(lctx, ping)
		cancel()
		if err == nil {
			fmt.Printf("✅ локальная модель %s (%s) отвечает за %s: %q\n", cfg.LocalModel, cfg.Router,
				time.Since(start).Round(100*time.Millisecond), trim(resp.Text(), 60))
		} else {
			ok("локальная модель "+cfg.LocalModel+" на "+cfg.LocalURL, err)
		}
	} else {
		fmt.Println("   локальная модель не настроена (ZIZ_LOCAL_URL / ZIZ_LOCAL_MODEL) — всё идёт в облако")
	}

	movies, err := kino.New().Movies(ctx, cfg.DefaultCity, time.Now(), time.Now().AddDate(0, 0, 3))
	if err == nil {
		fmt.Printf("✅ kino.kz: %d фильмов в прокате\n", len(movies))
	} else {
		ok("kino.kz", err)
	}

	if cfg.TwoGISKey != "" {
		city, _ := kino.CityByID(cfg.DefaultCity)
		places, err := twogis.New(cfg.TwoGISKey).Search(ctx, "кафе", city.Lat, city.Lon, 10_000, 3, time.Now())
		switch {
		case err != nil:
			ok("2GIS", err)
		case len(places) == 0:
			fmt.Println("⚠️  2GIS: ключ принят, но поиск пустой")
		default:
			fmt.Printf("✅ 2GIS: нашёл «%s» (телефонов: %d, WhatsApp: %t)\n", places[0].Name, len(places[0].Phones), places[0].WhatsApp != "")
		}
	} else {
		f := osmFinder(cfg)
		if n, mod, err := f.Local.Count(); err == nil {
			fmt.Printf("✅ выгрузка OpenStreetMap: %d заведений, обновлена %s\n", n, mod.Format("2006-01-02"))
		} else {
			fmt.Printf("⚠️  %v\n   пока ищу через публичные серверы OpenStreetMap (ненадёжно)\n", err)
		}
		city, _ := kino.CityByID(cfg.DefaultCity)
		osmCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		places, err := f.Search(osmCtx, "ресторан", city.Lat, city.Lon, 5_000, 1000, time.Now())
		cancel()
		if err != nil {
			ok("поиск заведений (OpenStreetMap)", err)
		} else {
			withPhone := 0
			for _, p := range places {
				if len(p.Phones) > 0 || p.WhatsApp != "" {
					withPhone++
				}
			}
			fmt.Printf("✅ поиск заведений: ресторанов в 5 км от центра (%s): %d, с телефоном: %d\n", city.Name, len(places), withPhone)
		}
	}
	switch {
	case !cfg.Has(config.ChannelWhatsApp):
		fmt.Println("   переписка с заведениями: нужен канал whatsapp")
	case cfg.Outreach == outreach.ModeOff:
		fmt.Println("   переписка с заведениями выключена (ZIZ_OUTREACH=off)")
	case cfg.Outreach == outreach.ModeTest && cfg.OutreachTestTo == "":
		ok("переписка с заведениями", fmt.Errorf("ZIZ_OUTREACH=test, но не задан ZIZ_OUTREACH_TEST_TO=+7…"))
	case cfg.Outreach == outreach.ModeTest:
		fmt.Printf("✅ переписка с заведениями: ТЕСТ — всё уходит на %s\n", cfg.OutreachTestTo)
	default:
		fmt.Println("✅ переписка с заведениями: боевой режим — пишу заведениям напрямую")
	}

	if cfg.GoogleClientID == "" {
		fmt.Println("   почта выключена (нужны ZIZ_GOOGLE_CLIENT_ID / ZIZ_GOOGLE_CLIENT_SECRET)")
	} else if gsvc, err := google.Open(cfg.DataDir, google.Config{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
		RedirectURL: cfg.PublicURL + "/oauth/google/callback"}, cfg.SecretKey, func(p string) string { return cfg.PublicURL + p }); err != nil {
		ok("почта (Google OAuth)", err)
	} else {
		fmt.Printf("✅ почта: Google OAuth настроен, callback %s, опрос каждые %s, подключено аккаунтов: %d\n",
			cfg.PublicURL+"/oauth/google/callback", cfg.MailPoll, len(gsvc.Handles()))
	}

	if calSvc, err := calendar.NewService(cfg.DataDir, cfg.Location, nil, func(p string) string { return cfg.PublicURL + p }); err != nil {
		ok("календарь", err)
	} else {
		ics := calSvc.PublicURL("/cal/<token>.ics")
		if cfg.GoogleClientID == "" {
			fmt.Printf("✅ календарь: встроенный Ziz (подписка %s); Google Calendar недоступен — нет ZIZ_GOOGLE_CLIENT_ID\n", ics)
		} else {
			fmt.Printf("✅ календарь: встроенный Ziz (подписка %s) + Google Calendar по подключению (connect_calendar)\n", ics)
		}
	}

	if taskStore, err := task.Open(cfg.DataDir); err != nil {
		ok("долгие дела", err)
	} else {
		active := 0
		seen := map[string]bool{}
		for h := range cfg.AllowedHandles {
			if !seen[h] {
				seen[h] = true
				active += len(taskStore.Active(h, 1<<30))
			}
		}
		fmt.Printf("✅ долгие дела: data/tasks.json, активных у белого списка: %d\n", active)
	}

	if svc := newCalls(cfg, newLogger()); svc == nil {
		fmt.Println("   звонки выключены (нужны ZIZ_SIP_USER / ZIZ_SIP_PASSWORD)")
	} else if err := svc.Enabled(); err != nil {
		ok("звонки", err)
	} else {
		sctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		pub, err := svc.CheckSIP(sctx)
		cancel()
		if err == nil {
			fmt.Printf("✅ телефония: %s вошёл в %s (снаружи видно как %s, CallerID %s)\n", cfg.SIPUser, cfg.SIPServer, pub, cmp.Or(cfg.CallerID, "?"))
		} else {
			ok("телефония "+cfg.SIPUser+"@"+cfg.SIPServer, err)
		}
		mctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err = svc.CheckModel(mctx)
		cancel()
		if err == nil {
			fmt.Printf("✅ голосовая модель %s (голос %s) готова\n", cfg.VoiceModel, cfg.Voice)
		} else {
			ok("голосовая модель "+cfg.VoiceModel, err)
		}
		fmt.Println("   звонки:", svc.Status())
		if cfg.ZadarmaKey != "" && cfg.ZadarmaSecret != "" {
			bctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			bal, err := voice.ZadarmaBalance(bctx, cfg.ZadarmaKey, cfg.ZadarmaSecret)
			cancel()
			if err == nil {
				fmt.Println("✅ баланс Zadarma:", bal)
			} else {
				ok("баланс Zadarma", err)
			}
		}
	}

	for _, s := range cfg.MCPServers {
		mcpCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, tools, err := mcp.Connect(mcpCtx, s.Name, s.URL, s.Token)
		cancel()
		if err == nil {
			fmt.Printf("✅ MCP %s: %d инструментов\n", s.Name, len(tools))
		} else {
			ok("MCP "+s.Name, err)
		}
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
