// Package app wires Ziz together: config, the agent, channels, the scheduler
// and the local HTTP panel. cmd/ziz and channel plugins call Main.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/boardgames"
	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/calllog"
	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/codeagent"
	"github.com/rauan/ziz/internal/communities"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/docstore"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/grouphistory"
	"github.com/rauan/ziz/internal/gtasks"
	"github.com/rauan/ziz/internal/helpers"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/memory"
	"github.com/rauan/ziz/internal/mydata"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/people"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/rfq"
	"github.com/rauan/ziz/internal/shortlink"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/statements"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/ticket"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/voice"
	"github.com/rauan/ziz/internal/watch"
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

	err := prepareCommandSnapshot(cmd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ziz:", err)
		os.Exit(1)
	}
	switch cmd {
	case "serve":
		err = serve(ctx, plugins)
	case "chat":
		err = chat(ctx)
	case "doctor":
		err = doctor(ctx, plugins)
	case "memory-bench":
		err = memoryBench(ctx)
	case "usage":
		err = usageCmd(os.Args[2:])
	case "send":
		if len(os.Args) < 4 {
			err = errors.New("usage: ziz send <+7…|email|tg:id|wa:jid> <text>")
			break
		}
		err = sendOnce(ctx, plugins, os.Args[2], strings.Join(os.Args[3:], " "))
	case "device":
		err = deviceCmd(os.Args[2:])
	case "imessage-relay":
		err = imessageRelayCmd(ctx, os.Args[2:])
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
		err = fmt.Errorf("unknown command %q (serve | chat | doctor | usage | send | call | device | imessage-relay | version)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ziz:", err)
		os.Exit(1)
	}
}

type app struct {
	oauthIdentityClient *http.Client // optional test client for fixed identity endpoints
	cfg                 *config.Config
	log                 *slog.Logger
	store               *store.Store
	memory              *memory.Store
	agent               *agent.Agent
	speech              *speech.Client // nil when there's no OPENAI_API_KEY — voice is then unsupported
	tts                 speech.Synthesizer
	usage               *usage.Recorder
	exports             *mydata.Store
	myData              *myDataManager

	onboarding *onboarding.Store

	outreach      *outreach.Service // nil until serve() opens it (needs a WhatsApp channel)
	callLog       *calllog.Store    // nil until explicitly initialized for live calls
	calls         *voice.Service    // nil when phone calls are off or not configured
	liveCallHold  *liveCallHold
	callcenters   []callcenter      // data/callcenters.json: numbers hold_for_me may dial by name
	desktop       *desktop.Hub      // nil when Ziz Desktop is off
	devices       *desktop.Registry // nil alongside desktop
	webBrowser    *browser.Manager
	browserMCP    *mcp.Client // Browserbase MCP, kept outside generic agent MCP tools
	browserForget func(string) error
	orders        *orderHandoffs    // nil unless Browserbase is on; see order_handoff.go
	orderFlow     *orderFlowManager // nil without outreach; see order_flow.go

	web                *web.Server // public HTTPS endpoints: OAuth callbacks, one-time links
	browserLinks       *web.OneTimeLink
	liveMu             sync.Mutex
	liveBySession      map[string]liveView
	liveViewers        map[string]liveView
	google             *google.Service   // nil when mail isn't configured (ZIZ_GOOGLE_CLIENT_ID etc.)
	mail               *mail.Client      // nil alongside google
	mailWatch          *mail.Watch       // nil alongside google
	calendar           *calendar.Service // always set: the built-in calendar works without Google
	classroom          *classroom.Client // nil unless ZIZ_CLASSROOM=on
	classroomWatch     *classroom.Watch  // nil alongside classroom
	tasks              *task.Store       // always set: long-running tasks need no external configuration
	recipes            *recipe.Store
	connectors         *connector.Store
	connectorLinks     *web.OneTimeLink
	connectorOAuth     *connector.OAuth
	githubOAuth        *connector.OAuth
	codeTasks          *codeagent.Store         // nil unless ZIZ_CODE_AGENTS=on
	codeGitHub         *codeagent.GitHubRunner  // nil unless ZIZ_CODE_AGENTS=on
	codeDesktop        *codeagent.DesktopRunner // nil unless ZIZ_CODE_AGENTS=on and Ziz Desktop is on
	tickets            *ticket.Store
	rfqs               *rfq.Store
	rfqManager         *rfqManager
	watches            *watch.Store            // nil unless ZIZ_WATCHERS=on
	watchManager       *watchManager           // nil unless ZIZ_WATCHERS=on
	people             *people.Store           // nil unless ZIZ_BIRTHDAYS=on
	govDocs            *gov.Store              // nil unless ZIZ_GOV=on
	platonus           *platonusManager        // nil unless ZIZ_PLATONUS=on
	kinoBookingMgr     *kinoBookingManager     // nil unless ZIZ_KINO_BOOKING=on
	kinoSeatmaps       *kinoSeatmapRegistry    // nil unless ZIZ_KINO_BOOKING=on
	ticketonBookingMgr *ticketonBookingManager // nil unless ZIZ_TICKETON_BOOKING=on
	elders             *elder.Store            // nil unless ZIZ_ELDER=on
	helpers            *helpers.Store          // nil unless ZIZ_HELPERS=on
	helperMeal         *helpers.MealClassifier
	sites              *sites.Service     // nil unless ZIZ_SITES=on
	sitesRecovered     bool               // corrupt sites.json was isolated at startup
	meetup             *meetupManager     // group meetup coordinator, nil when disabled
	boardgamesStore    *boardgames.Store  // nil unless ZIZ_BOARDGAMES=on (задача 50)
	communitiesStore   *communities.Store // nil unless ZIZ_COMMUNITIES=on (задача 53)
	photos             photoReceiver      // nil unless ZIZ_PHOTOS=on or ZIZ_PHOTO_SHOP=on
	photoShop          photoShopper       // nil unless the configured search MCP exposes web_search
	photoPairs         *photoPairer       // joins a bare photo with its adjacent reference text
	photoEdit          *photoEditManager  // nil unless ZIZ_PHOTO_EDIT=on (задача 38)
	flightsManager     *flightManager     // nil unless ZIZ_FLIGHTS=on and a token is configured (задача 47)
	statements         *statementManager  // nil unless ZIZ_STATEMENTS=on; source PDFs remain memory-only
	business           *businessManager   // nil unless ZIZ_TG_BUSINESS=on; private messages stay outside state.json
	docStore           *docstore.Store    // nil unless ZIZ_DOCS=on (задача 30)
	mcpServers         []agent.MCPServer  // kept for registerDocsRoutes' fact-check (задача 30b), built before the router exists
	shortlinks         *shortlink.Store   // 📍 "на карте" links, instead of printing raw coordinates
	actions            *action.Store
	pending            *pending.Store  // docs/security-audit-2026-11.md #9 — see confirm.go
	confirm            *confirmManager // same, nil unless richManager is (needs actions+pending)
	placesIndex        placesCounter
	groups             *group.Store
	groupHistory       *grouphistory.Store // nil unless ZIZ_GROUP_CATCHUP=on
	groupMu            sync.Mutex
	groupManager       *groupManager
	clock              func() time.Time // overridden in tests; nil means time.Now
	telegramBot        string           // populated after Telegram token validation
	mobile             *mobileState     // nil unless ZIZ_MOBILE=on (задача 48)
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
	usageStore, err := usage.Open(cfg.DataDir, usage.Options{SecretKey: cfg.SecretKey, Enabled: cfg.Usage, Location: cfg.Location, DailyLimitUSD: cfg.UsageDailyLimitUSD, Logger: log})
	if err != nil {
		return nil, err
	}
	exportTTL, _ := config.ExportRetention() // validated by config.Load
	exportStore, err := mydata.Open(cfg.DataDir, cfg.SecretKey, exportTTL)
	if err != nil {
		return nil, fmt.Errorf("my-data exports: %w", err)
	}
	st, err := store.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	mcpServers := connectMCPServers(cfg.MCPServers, log)
	for _, server := range mcpServers {
		if server.Client != nil {
			server.Client.Usage = usageStore
		}
	}
	browserMCP := connectBrowserMCP(cfg, log)
	ag := agent.New(newLLM(cfg, usageStore), kino.New(), weather.New(), rates.New(), st, cfg.Location, cfg.DefaultCity, log, mcpServers)
	if cfg.LiveCalls {
		ag.EnableLiveCalls()
	}
	var memoryStore *memory.Store
	if cfg.Memory {
		memoryStore, err = openMemory(cfg, usageStore)
		if err != nil {
			return nil, fmt.Errorf("memory: %w", err)
		}
		ag.SetMemory(memoryStore)
	}
	placesIndex := configurePlaces(cfg, ag, log)

	webSrv := web.New(cfg.PublicURL, log)
	if err := webSrv.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, fmt.Errorf("ZIZ_TRUSTED_PROXIES: %w", err)
	}
	speechClient := newSpeechClient(cfg)
	a := &app{cfg: cfg, log: log, store: st, memory: memoryStore, agent: ag, speech: speechClient, tts: speechClient, usage: usageStore, exports: exportStore, web: webSrv, mcpServers: mcpServers, browserMCP: browserMCP}
	a.placesIndex = placesIndex
	a.warnEmptyPlacesIndex()
	a.photoPairs = newPhotoPairer(a.now)
	if cfg.PhotoShop {
		a.photoShop = newMCPPhotoShopper(mcpServers)
	}
	groupStore, err := group.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("groups: %w", err)
	}
	a.groups = groupStore
	if cfg.GroupCatchup {
		history, err := grouphistory.Open(cfg.DataDir, cfg.SecretKey, cfg.GroupHistoryHours)
		if err != nil {
			return nil, fmt.Errorf("group history: %w", err)
		}
		a.groupHistory = history
		ag.SetGroupHistory(history)
	}
	actionStore, err := action.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("actions: %w", err)
	}
	a.actions = actionStore
	pendingStore, err := pending.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("pending actions: %w", err)
	}
	a.pending = pendingStore
	onboardingStore, err := onboarding.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("onboarding: %w", err)
	}
	a.onboarding = onboardingStore

	if cfg.GoogleClientID != "" { // config.Load already required ZIZ_PUBLIC_URL and ZIZ_SECRET_KEY alongside it
		gsvc, err := google.Open(cfg.DataDir, google.Config{
			ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret,
			RedirectURL: webSrv.URL("/oauth/google/callback"),
		}, cfg.SecretKey, webSrv.URL)
		if err != nil {
			return nil, fmt.Errorf("google: %w", err)
		}
		mailWatch, err := mail.OpenWatch(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("mail: %w", err)
		}
		a.google, a.mail, a.mailWatch = gsvc, mail.New(), mailWatch
		ag.SetMail(gsvc, a.mail, cfg.Outreach, cfg.MailTestTo)
		if cfg.GTasks {
			ag.SetGTasks(gtasks.New())
		}
		if cfg.Classroom {
			classWatch, err := classroom.OpenWatch(cfg.DataDir, cfg.SecretKey)
			if err != nil {
				return nil, fmt.Errorf("classroom: %w", err)
			}
			a.classroom, a.classroomWatch = classroom.New(), classWatch
			ag.SetClassroom(a.classroom)
		}
	}

	// The built-in calendar works without Google at all; a.google (possibly
	// nil) lets Service upgrade to Google Calendar once someone connects it.
	calSvc, err := calendar.NewService(cfg.DataDir, cfg.SecretKey, cfg.Location, a.google, webSrv.URL)
	if err != nil {
		return nil, fmt.Errorf("calendar: %w", err)
	}
	a.calendar = calSvc
	ag.SetCalendar(calSvc)

	taskStore, err := task.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("tasks: %w", err)
	}
	a.tasks = taskStore
	ag.SetTasks(taskStore)
	recipeStore, err := recipe.Open(cfg.DataDir, cfg.RecipesMax, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("recipes: %w", err)
	}
	a.recipes = recipeStore
	ag.SetRecipes(recipeStore)
	if cfg.RecipeGallery {
		if err := recipeStore.EnsureStarters(); err != nil {
			return nil, fmt.Errorf("recipe gallery starters: %w", err)
		}
		ag.SetRecipeGallery(true)
	}
	ticketStore, err := ticket.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("tickets: %w", err)
	}
	a.tickets = ticketStore
	ag.SetTickets(ticketStore)
	rfqStore, err := rfq.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("rfq: %w", err)
	}
	a.rfqs = rfqStore
	shortlinks, err := shortlink.Open(cfg.DataDir, cfg.SecretKey)
	if err != nil {
		return nil, fmt.Errorf("shortlinks: %w", err)
	}
	a.shortlinks = shortlinks
	ag.SetShortLinker(a)
	if cfg.Birthdays {
		peopleStore, err := people.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("people: %w", err)
		}
		a.people = peopleStore
		ag.SetPeople(peopleStore)
	}
	if cfg.Gov {
		govStore, err := gov.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("gov: %w", err)
		}
		a.govDocs = govStore
		ag.SetGov(govStore)
	}
	if cfg.Platonus {
		platonusMgr, err := newPlatonusManager(cfg.DataDir, cfg.SecretKey, cfg.BrowserBin)
		if err != nil {
			return nil, fmt.Errorf("platonus: %w", err)
		}
		a.platonus = platonusMgr
		ag.SetPlatonus(platonusMgr)
	}
	if cfg.KinoBooking {
		kinoMgr := newKinoBookingManager(a)
		a.kinoBookingMgr = kinoMgr
		a.kinoSeatmaps = newKinoSeatmapRegistry()
		ag.SetKinoBooking(kinoMgr)
	}
	setupTicketonBooking(a, ag, cfg)
	if cfg.Statements {
		statementStore, err := statements.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("statements: %w", err)
		}
		a.statements = newStatementManager(statementStore, cfg.Location)
	}
	if err := setupSites(a, ag, cfg, usageStore); err != nil {
		return nil, err
	}
	if cfg.Boardgames {
		bgStore, err := boardgames.Open(cfg.DataDir, cfg.SecretKey)
		if err != nil {
			return nil, fmt.Errorf("boardgames: %w", err)
		}
		a.boardgamesStore = bgStore
	}
	if cfg.Communities {
		commStore, err := communities.Open(cfg.DataDir, cfg.SecretKey, cfg.CommunityTopics, cfg.CommunityReportThreshold)
		if err != nil {
			return nil, fmt.Errorf("communities: %w", err)
		}
		a.communitiesStore = commStore
	}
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
		ag.SetConnectorDisconnect(a.disconnectConnector)
		ag.SetConnectorRefresh(func(ctx context.Context, x connector.Connector, force bool) (connector.Connector, error) {
			if x.OAuthGitHub && a.githubOAuth != nil {
				return a.githubOAuth.Refresh(ctx, x, force)
			}
			return a.connectorOAuth.Refresh(ctx, x, force)
		})
		if cfg.CodeAgents {
			codeTasks, err := codeagent.OpenStore(cfg.DataDir, cfg.SecretKey)
			if err != nil {
				return nil, fmt.Errorf("code agents: %w", err)
			}
			a.codeTasks = codeTasks
			a.codeGitHub = &codeagent.GitHubRunner{
				Store: codeTasks,
				Token: func(ctx context.Context, owner string) (string, error) {
					x, err := cs.Get(owner, "github")
					if err != nil {
						return "", errors.New("GitHub не подключён: скажи «подключи github»")
					}
					if a.githubOAuth != nil {
						if x, err = a.githubOAuth.Refresh(ctx, x, false); err != nil {
							return "", err
						}
					}
					return x.Token, nil
				},
			}
			ag.SetCodeAgents(codeAgentsAdapter{a})
		}
	}
	if err := setupWatchersElderHelpers(a, ag, cfg, usageStore); err != nil {
		return nil, err
	}
	if err := a.openMobileStores(cfg); err != nil {
		return nil, err
	}
	return a, nil
}
