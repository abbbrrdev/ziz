package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/task"
)

// startDesktop serves the Ziz Desktop apps on their own address — never on
// the unauthenticated local control panel. Each computer has its own token.
func (a *app) startDesktop(ctx context.Context, d *dispatcher, wg *sync.WaitGroup) {
	reg, err := desktop.OpenRegistry(a.cfg.DataDir, a.cfg.SecretKey)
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
	run := newDesktopRunner(a.cfg, a.usage, a.log, a.agent, a.google)
	hub := desktop.NewHub(reg, run, a.log)
	a.desktop, a.devices = hub, reg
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
			d.dispatchSystem(t.Helper, t.Helper, fmt.Sprintf("[Задача на компьютере «%s» завершена.\nЗадача: %s\nИтог: %s\n"+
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
		return desktop.Device{}, errors.New("[internal note — do not quote, reply in the user's language] which computer? specify computer")
	}
	for _, d := range ds {
		if strings.EqualFold(d.Name, name) || strings.Contains(strings.ToLower(d.Name), strings.ToLower(name)) {
			return d, nil
		}
	}
	return desktop.Device{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] computer %q is not in your list", name)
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
	return err == nil && c.hub.Stop(d, "chat")
}

// deviceCmd is `ziz device add|list|remove|helper`: manage the computers Ziz may operate.
func deviceCmd(args []string) error {
	cfg, err := config.Load(".env")
	if err != nil {
		return err
	}
	reg, err := desktop.OpenRegistry(cfg.DataDir, cfg.SecretKey)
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
