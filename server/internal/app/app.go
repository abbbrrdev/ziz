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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/local"
	"github.com/rauan/ziz/internal/mcp"
	"github.com/rauan/ziz/internal/outreach"
	llmrouter "github.com/rauan/ziz/internal/router"
	"github.com/rauan/ziz/internal/scheduler"
	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/twogis"
	"github.com/rauan/ziz/internal/voice"
)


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
