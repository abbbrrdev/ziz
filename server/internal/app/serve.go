package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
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
	if len(a.cfg.AllowedHandles) == 0 {
		a.log.Warn("ZIZ_ALLOWED_HANDLES is empty — anyone can talk to Ziz (and spend your API credits)")
	}

	var r router
	r.publicURL = a.cfg.PublicURL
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

	var wg sync.WaitGroup
	defer wg.Wait()

	a.startHTTP(ctx, r, &wg)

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
	var rm *richManager
	if a.actions != nil {
		rm = newRichManager(a, r, groups)
		a.agent.SetRichActions(rm)
		a.agent.SetBriefingSender(rm)
	}
	if (a.cfg.Photos || a.cfg.PhotoShop) && rm != nil {
		a.photos = newPhotoManager(a, r, groups, rm, agent.NewPhotoClassifier(cloudPhotoLLM(a.cfg)), a.photoShop)
	}
	if a.cfg.RFQ {
		a.rfqManager = newRFQManager(a, d, r, rm, groups)
		a.agent.SetRFQActions(a.rfqManager)
	}
	if a.cfg.Watchers && a.watches != nil {
		a.watchManager = newWatchManager(a, r, a.watches)
		a.agent.SetWatchActions(a.watchManager)
	}
	a.startIMessageRelay(ctx, d, r, groups, &wg)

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
	a.startWebBrowser(ctx, d, r, &wg)

	a.registerRoutes(ctx, d, r, &wg)

	if err := a.startWatchers(ctx, d, r, &wg); err != nil {
		return err
	}

	for _, p := range r.plugins {
		if err := p.Start(ctx, &host{a: a, d: d, r: r}); err != nil {
			return fmt.Errorf("%s: %w", p.Name(), err)
		}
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
func (a *app) registerRoutes(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup) {
	a.web.Handle("GET /og/{name}", a.handleOGImage) // link-preview images for OAuth start pages below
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
		a.web.Handle("GET /oauth/mcp/go/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthGo(w, r, a.connectorOAuth, "mcp")
		})
		a.web.Handle("GET /oauth/mcp/callback", func(w http.ResponseWriter, r *http.Request) { a.handleConnectorOAuthCallback(w, r, d) })
	}
	if a.githubOAuth != nil {
		a.web.Handle("GET /oauth/github/start/{state}", func(w http.ResponseWriter, r *http.Request) {
			a.handleConnectorOAuthStart(w, r, a.githubOAuth, "github")
		})
		a.web.Handle("GET /oauth/github/go/{state}", func(w http.ResponseWriter, r *http.Request) {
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
}

// startWatchers launches every background poller that isn't already covered
// by startHTTP/registerRoutes/startWebBrowser: mail, tasks, recipes, live
// operator tickets, business outreach, Ziz Desktop and phone calls.
func (a *app) startWatchers(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup) error {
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
		if a.outreach, err = outreach.Open(a.cfg.DataDir, r, a.cfg.Outreach, a.cfg.OutreachTestTo, a.cfg.OutreachTimeout); err != nil {
			return fmt.Errorf("outreach: %w", err)
		}
		a.agent.SetOutreach(a.outreach)
		a.log.Info("outreach", "status", a.outreach.Status())
		wg.Add(1)
		go func() { defer wg.Done(); a.watchOutreach(ctx, d) }()
	}

	if a.cfg.DesktopAddr != "" {
		a.startDesktop(ctx, d, wg)
	}
	if a.cfg.CodeAgents {
		a.startCodeAgents(ctx, d, wg)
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
					d.dispatch(req.Owner, req.Owner, callNote(req, res))
				})
				if err != nil {
					return "", err
				}
				a.markCallSent(owner)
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

// startTelegram polls getUpdates and dispatches every kind of Telegram
// update Ziz understands: callback/widget taps, operator replies, group
// messages, and private text/voice/location.
func (a *app) startTelegram(ctx context.Context, d *dispatcher, r router, groups *groupManager, wg *sync.WaitGroup) {
	if r.tg == nil {
		return
	}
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
					if strings.HasPrefix(m.CallbackData, "recipe_approve:") || strings.HasPrefix(m.CallbackData, "recipe_reject:") {
						a.handleRecipeModeration(ctx, r, fmt.Sprintf("tg:%d", m.UserID), m.CallbackID, m.CallbackData)
						continue
					}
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
				if groups != nil && (m.ChatType == "group" || m.ChatType == "supergroup") && (m.Text != "" || m.Photo != nil) {
					groupID := fmt.Sprintf("tgg:%d", m.ChatID)
					text := strings.TrimSpace(m.Text)
					lower := strings.ToLower(text)
					mentioned := a.telegramBot != "" && strings.Contains(lower, "@"+strings.ToLower(a.telegramBot))
					command := strings.HasPrefix(lower, "/ziz")
					if a.cfg.Groups == "test" && (lower == "/ziz id" || strings.HasPrefix(lower, "/ziz id@")) {
						_ = groups.reply(ctx, groups.channel("telegram"), group.Message{Channel: "telegram", GroupID: groupID}, "ID этой группы: "+groupID, strconv.FormatInt(m.MessageID, 10))
						continue
					}
					msg := group.Message{Channel: "telegram", GroupID: groupID, Author: group.Author{ID: fmt.Sprintf("tg:%d", m.UserID), Name: firstNonEmpty(m.FirstName, m.Username)}, Text: text, AddressedToZiz: mentioned || command, ReplyToZiz: m.ReplyToBot, QuotedText: m.ReplyText, ReplyTo: strconv.FormatInt(m.MessageID, 10)}
					if m.Photo != nil && (msg.AddressedToZiz || msg.ReplyToZiz) {
						if image, err := r.tg.DownloadFile(ctx, m.Photo.FileID); err == nil {
							msg.Image, msg.ImageMIME = image, m.Photo.MIME
						} else {
							a.log.Warn("telegram: download photo", "err", err)
						}
					}
					groups.Incoming(msg)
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
			if m.Photo != nil {
				if !a.cfg.Allowed(append([]string{handle}, ids...)...) {
					continue
				}
				image, err := r.tg.DownloadFile(ctx, m.Photo.FileID)
				if err != nil {
					a.log.Error("telegram: download photo", "err", err)
					a.incoming(d, r, handle, "[Я отправил фото, но скачать его не получилось. Вежливо попроси прислать ещё раз.]", ids...)
					continue
				}
				a.incomingPhoto(d, r, handle, image, m.Photo.MIME, m.Photo.Caption, ids...)
				continue
			}
			// A statement is the one non-image document Ziz currently accepts.
			// It is downloaded only after the sender is allow-listed and never
			// written to disk (internal/statements parses the bytes in memory).
			if m.Document != nil {
				if !a.cfg.Statements {
					continue
				}
				if !a.cfg.Allowed(append([]string{handle}, ids...)...) {
					continue
				}
				if !isStatementPDF(m.Document.MIME, m.Document.FileName) {
					_ = r.Send(ctx, handle, "Для разбора пришли PDF-выписку из банка.")
					continue
				}
				pdf, err := r.tg.DownloadFile(ctx, m.Document.FileID)
				if err != nil {
					a.log.Error("telegram: download statement", "err", err)
					_ = r.Send(ctx, handle, "Не смог скачать PDF-выписку. Пришли её ещё раз, пожалуйста.")
					continue
				}
				a.incomingStatement(ctx, d, r, handle, pdf, ids...)
				continue
			}
			text := m.Text
			if a.statements != nil && a.statements.HandleText(ctx, r, handle, text) {
				continue
			}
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

func isStatementPDF(mime, filename string) bool {
	return strings.EqualFold(strings.TrimSpace(mime), "application/pdf") || strings.HasSuffix(strings.ToLower(strings.TrimSpace(filename)), ".pdf")
}

func nameHint(first string) string {
	if first == "" {
		return ""
	}
	return ", меня зовут " + first
}
