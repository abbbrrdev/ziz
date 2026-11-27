package app

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/outreach"
	llmrouter "github.com/rauan/ziz/internal/router"
	"github.com/rauan/ziz/internal/scheduler"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/twogis"
	"github.com/rauan/ziz/internal/voice"
)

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
	if cfg.IMessage {
		fmt.Printf("✅ iMessage relay: слушаю %s; Mac проверяй отдельно: ziz imessage-relay --server … --token …\n", cfg.IMessageAddr)
	} else if cfg.Has(config.ChannelIMessage) {
		fmt.Println("   iMessage выключен (добавь ZIZ_IMESSAGE=on для ретранслятора)")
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

	if calSvc, err := calendar.NewService(cfg.DataDir, cfg.SecretKey, cfg.Location, nil, func(p string) string { return cfg.PublicURL + p }); err != nil {
		ok("календарь", err)
	} else {
		ics := calSvc.PublicURL("/cal/<token>.ics")
		if cfg.GoogleClientID == "" {
			fmt.Printf("✅ календарь: встроенный Ziz (подписка %s); Google Calendar недоступен — нет ZIZ_GOOGLE_CLIENT_ID\n", ics)
		} else {
			fmt.Printf("✅ календарь: встроенный Ziz (подписка %s) + Google Calendar по подключению (connect_calendar)\n", ics)
		}
	}

	if taskStore, err := task.Open(cfg.DataDir, cfg.SecretKey); err != nil {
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
