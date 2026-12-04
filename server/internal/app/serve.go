package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/httpapi"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/recipe"
	"github.com/rauan/ziz/internal/scheduler"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/voice"
)

func serve(ctx context.Context, plugins []Channel) error {
	a, err := setup()
	if err != nil {
		return err
	}
	workDir, err := browser.PrepareWorkDir(a.cfg.DataDir, a.cfg.SecretKey, a.log)
	if err != nil {
		return fmt.Errorf("browser profile recovery: %w", err)
	}
	if a.cfg.Access == "allowlist" && len(a.cfg.AllowedHandles) == 0 {
		a.log.Warn("ZIZ_ALLOWED_HANDLES is empty — anyone can talk to Ziz (and spend your API credits)")
	}

	var r router
	r.publicURL = a.cfg.PublicURL
	if a.mobile != nil {
		r.mobileFiles = a.mobile.files
		if a.mobile.pushMgr != nil {
			r.push = &pushHook{mgr: a.mobile.pushMgr, lang: a.userLang, log: a.log}
		}
	}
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
	if a.cfg.IMessage {
		r.relay = imessage.NewRelayHub(a.cfg.IMessageRelayTokenHash, a.log)
		r.im = r.relay
	}
	a.notifySitesRecovered(ctx, r)

	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()

	if err := a.startHealthDetails(ctx, r, &wg); err != nil {
		return fmt.Errorf("health details: %w", err)
	}
	a.startHTTP(ctx, r, &wg)

	d := &dispatcher{ctx: ctx, a: a, out: r, queues: map[string]chan dispatchMsg{}, wg: &wg}
	a.setGoogleInvalidGrantHandler(r)
	var groups *groupManager
	if a.cfg.Groups != "off" {
		groups = newGroupManager(a, d)
		groups.history = a.groupHistory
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
	groups.startCollectionReminders(ctx, &wg)
	var rm *richManager
	if a.actions != nil {
		rm = newRichManager(a, r, groups)
		a.agent.SetRichActions(rm)
		a.agent.SetBriefingSender(rm)
		if a.pending != nil {
			a.confirm = newConfirmManager(a, rm)
			a.agent.SetConfirmGate(a.confirm)
		}
	}
	if (a.cfg.Photos || a.cfg.PhotoShop || a.cfg.PhotoActions) && rm != nil {
		a.photos = a.newPhotoReceiver(r, groups, rm)
	}
	if err := a.wirePhotoEdit(r); err != nil {
		return err
	}
	if a.cfg.RFQ {
		a.rfqManager = newRFQManager(a, d, r, rm, groups)
		a.agent.SetRFQActions(a.rfqManager)
	}
	if err := a.startMeetups(ctx, groups, &wg); err != nil {
		return fmt.Errorf("meetup: %w", err)
	}
	if a.boardgamesStore != nil {
		a.agent.SetBoardgameActions(newBoardgameManager(a, a.boardgamesStore, groups))
	}
	if a.communitiesStore != nil {
		a.agent.SetCommunityActions(newCommunityManager(a, a.communitiesStore, r), a.cfg.CommunityTopics)
	}
	if a.cfg.Watchers && a.watches != nil {
		a.watchManager = newWatchManager(a, r, a.watches)
		a.agent.SetWatchActions(a.watchManager)
	}
	if err := a.wireFlights(r, rm); err != nil {
		return err
	}
	a.startIMessageRelay(ctx, d, r, groups, &wg)
	a.startGroupHistory(ctx, &wg)
	a.startMemoryBackfill(ctx, &wg)
	a.startPreEncryptCleanup(ctx, &wg)
	a.startSensitiveRetention(ctx, &wg)
	a.startHeroesProactive(ctx, &wg)

	sched := &scheduler.Scheduler{
		Store: a.store, Sender: r, BriefingSender: briefingSender{a: a, r: r}, Log: a.log, Interval: 15 * time.Second,
		Loc: a.cfg.Location, Briefing: a.agent,
		OnSent: func(rem store.Reminder) {
			_ = a.store.AppendHistory(rem.Handle, store.Turn{Role: "assistant", Text: rem.Text, At: time.Now()})
		},
		OnBriefingSent: func(handle, text string) {
			_ = a.store.AppendHistory(handle, store.Turn{Role: "assistant", Text: text, At: time.Now()})
		},
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = sched.Run(ctx) }()
	a.startBrowserbase(r, rm)
	a.startWebBrowser(ctx, d, r, &wg, workDir)
	if a.cfg.KinoBooking {
		// Independent of web_task/Browserbase: kino booking always drives its
		// own local Chrome profile (see kinobooking.go) and only needs the
		// live-view link plumbing for itself, not web_task's vision loop.
		if err := a.ensureBrowserLinks(); err != nil {
			a.log.Warn("kino booking: live view unavailable", "reason", err)
		}
		if a.kinoBookingMgr != nil {
			a.kinoBookingMgr.router = r
		}
	}
	if a.ticketonBookingMgr != nil {
		// No live-view plumbing needed here at all — see ticketonbooking.go.
		a.ticketonBookingMgr.router = r
	}

	if err := a.registerRoutes(ctx, d, r, &wg); err != nil {
		return err
	}
	a.startMyData(r)

	if err := a.startWatchers(ctx, d, r, &wg); err != nil {
		return err
	}

	for _, p := range r.plugins {
		if err := p.Start(ctx, &host{a: a, d: d, r: r}); err != nil {
			return fmt.Errorf("%s: %w", p.Name(), err)
		}
	}

	if err := a.startBusiness(ctx, r, &wg); err != nil {
		return err
	}
	a.startTelegram(ctx, d, r, groups, &wg)

	a.log.Info("Ziz is online 🟢", "version", Version, "channels", strings.Join(a.cfg.Channels, ","),
		"router", a.cfg.Router, "local", a.cfg.LocalModel,
		"provider", a.cfg.Provider, "model", a.cfg.Model)
	<-ctx.Done()
	a.log.Info("shutting down")
	return nil
}

// startHTTP serves the local, unauthenticated-by-network control panel
// (ZIZ_HTTP_ADDR) used by internal/httpapi.
func (a *app) startHTTP(ctx context.Context, r router, wg *sync.WaitGroup) {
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
}

// registerRoutes wires every public route onto a.web (OAuth callbacks, the
// ICS feed, connector/GitHub forms, recipe sharing, the browser live view)
// and then starts the public web server (ZIZ_PUBLIC_ADDR) that serves them.
func (a *app) registerRoutes(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup) error {
	a.web.Handle("GET /og/{name}", a.handleOGImage) // link-preview images for OAuth start pages below
	if a.google != nil {
		a.web.Handle("GET /oauth/google/callback", func(w http.ResponseWriter, r *http.Request) { a.handleGoogleCallback(w, r, d) })
		a.web.Handle("GET /oauth/google/start/{state}", a.handleGoogleStart)
		a.web.Handle("POST /oauth/google/go/{state}", a.handleGoogleGo)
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
		a.web.Handle("POST /oauth/mcp/go/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthGo(w, r, a.connectorOAuth, "mcp")
		})
		a.web.Handle("GET /oauth/mcp/callback", func(w http.ResponseWriter, r *http.Request) { a.handleConnectorOAuthCallback(w, r, d) })
	}
	if a.githubOAuth != nil {
		a.web.Handle("GET /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.githubOAuth, "github")
		})
		a.web.Handle("POST /oauth/github/go/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthGo(w, r, a.githubOAuth, "github")
		})
		a.web.Handle("GET /oauth/github/callback", func(w http.ResponseWriter, r *http.Request) { a.handleGitHubOAuthCallback(w, r, d) })
	}
	a.web.Handle("GET /r/{code}", a.handleRecipeShare)
	if a.cfg.RecipeGallery {
		a.agent.SetRecipePublishedNotifier(func(ctx context.Context, item recipe.Recipe) { a.sendRecipeForModeration(ctx, r, item) })
		a.web.Handle("GET /recipes", a.handleRecipeCatalog)
		a.web.Handle("POST /recipes/{code}/report", func(w http.ResponseWriter, req *http.Request) { a.handleRecipeReport(w, req, r) })
	}
	a.web.Handle("GET /l/{id}", a.handleShortlink)
	a.registerSitesRoutes(r)
	a.registerHelperRoutes()
	if err := a.registerDocsRoutes(r); err != nil {
		return err
	}
	if err := a.registerResearchRoutes(r); err != nil {
		return err
	}
	if err := a.wireStickers(r); err != nil {
		return err
	}
	if a.browserLinks != nil {
		a.registerBrowserRoutes()
	}
	a.registerMyDataRoutes()
	if a.cfg.Mobile {
		a.registerMobileRoutes(r)
		a.startMobileAuthDelivery(ctx, wg)
	}
	if err := a.startTunnel(ctx, wg); err != nil {
		return err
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
	return nil
}

// startWatchers launches every background poller that isn't already covered
// by startHTTP/registerRoutes/startWebBrowser: mail, tasks, recipes, live
// operator tickets, business outreach, Ziz Desktop and phone calls.
func (a *app) startWatchers(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup) error {
	a.startUsageReports(ctx, r, wg)
	if a.google != nil {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchMail(ctx, d) }()
	}
	if a.classroomWatch != nil {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchClassroom(ctx) }()
	}

	wg.Add(1)
	go func() { defer wg.Done(); a.watchTasks(ctx, d) }()
	a.startBirthdays(ctx, d, wg)
	a.startGovDocuments(ctx, d, wg)
	a.startPlatonus(ctx, d, wg)
	a.startKinoBookingIdleCloser(ctx, wg)
	a.startTicketonBookingIdleCloser(ctx, wg)
	if a.elders != nil {
		a.agent.SetElderNotifier(a.elderNotifier(d))
		a.startElders(ctx, d, wg)
	}
	a.startHelpers(ctx, d, wg)
	if a.rfqManager != nil {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchRFQ(ctx) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); a.watchRecipes(ctx, d) }()
	if a.watchManager != nil {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchListings(ctx, a.watchManager) }()
	}
	if a.cfg.OperatorChat != "" && len(a.cfg.Operators) > 0 {
		wg.Add(1)
		go func() { defer wg.Done(); a.watchTickets(ctx, d, r) }()
	}

	if a.cfg.Has(config.ChannelWhatsApp) && a.cfg.Outreach != outreach.ModeOff {
		var err error
		if a.outreach, err = outreach.Open(a.cfg.DataDir, r, a.cfg.Outreach, a.cfg.OutreachTestTo, a.cfg.OutreachTimeout, a.cfg.SecretKey); err != nil {
			return fmt.Errorf("outreach: %w", err)
		}
		a.agent.SetOutreach(a.outreach)
		a.log.Info("outreach", "status", a.outreach.Status())
		wg.Add(1)
		go func() { defer wg.Done(); a.watchOutreach(ctx, d) }()
		a.startOrderFlow(ctx, r, wg)
	}

	if a.cfg.DesktopAddr != "" {
		a.startDesktop(ctx, d, wg)
	}
	if a.cfg.CodeAgents {
		a.startCodeAgents(ctx, d, wg)
	}

	a.startFilteredCalls(ctx, r)

	if svc := newCalls(a.cfg, a.log); svc != nil {
		if err := svc.Enabled(); err != nil {
			a.log.Warn("calls disabled", "reason", err)
		} else {
			a.calls = svc
			svc.OnFinished = a.recordCallUsage
			a.agent.SetCaller(func(_ context.Context, owner string, r agent.CallRequest) (string, error) {
				if !a.reserveCall(owner) {
					return "", errors.New("дневной лимит звонков исчерпан — попробуй написать в WhatsApp, или завтра")
				}
				// the call outlives the message that asked for it: use the app's context
				target, err := svc.Start(ctx, voice.Request{Owner: owner, Business: r.Business, Phone: r.Phone, Purpose: r.Purpose,
					Allowed: r.Allowed, OnBehalf: r.OnBehalf, Ref: r.TaskID}, func(req voice.Request, res voice.Result) {
					if a.rfqManager != nil && a.rfqManager.HandleCall(ctx, req, res) {
						return
					}
					if res.Status == "confirmed" && res.StartsAt != "" {
						a.scheduleCallEvent(ctx, req, res)
					}
					if req.Ref != "" {
						a.advanceTask(ctx, d, req.Ref, fmt.Sprintf("звонок в «%s» завершён: %s — %s", req.Business, res.Status, res.Summary))
						return
					}
					d.dispatchSystem(req.Owner, req.Owner, callNote(req, res))
				})
				if err != nil {
					return "", err
				}
				return target, nil
			})
			a.wireHold(ctx, d, svc) // hold_for_me: «повиси на линии за меня» (задача 15)
			svc.Assistant = func(ctx context.Context, owner, request string) (string, error) {
				replies, err := a.agent.Handle(ctx, owner, "[Голосовой звонок] "+request)
				if err != nil {
					return "", err
				}
				return strings.Join(replies, " "), nil
			}
			svc.Identify = a.store.FindByPhone
			if a.elders != nil {
				svc.IdentifyElder = a.elders.FindByPhone
				a.agent.SetElderConsentCaller(a.elderConsentCaller(d))
			}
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
	return nil
}

func isStatementPDF(mime, filename string) bool {
	return strings.EqualFold(strings.TrimSpace(mime), "application/pdf") || strings.HasSuffix(strings.ToLower(strings.TrimSpace(filename)), ".pdf")
}

func nameHint(first string) string {
	if first == "" {
		return ""
	}
	return ", меня зовут " + first
}
