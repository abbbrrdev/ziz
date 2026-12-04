package app

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/task"
)

func (a *app) startWebBrowser(ctx context.Context, d *dispatcher, r router, wg *sync.WaitGroup, workDir string) {
	if a.cfg.Browserbase {
		// Browserbase owns the public web_task boundary when explicitly enabled;
		// never silently fall back to a different automation provider.
		return
	}
	if a.cfg.OpenAIKey == "" {
		a.log.Info("cloud browser disabled", "reason", "OPENAI_API_KEY is required for computer use")
		return
	}
	if err := a.ensureBrowserLinks(); err != nil {
		a.log.Info("cloud browser disabled", "reason", err)
		return
	}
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
	m.WorkDir = workDir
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
		lang := a.userLang(o.Owner)
		var paymentBlocked *browser.PaymentBlockedError
		var irreversibleBlocked *browser.IrreversibleBlockedError
		// PaymentBlockedError/IrreversibleBlockedError carry a reason code
		// (or the page's own button text) instead of prose exactly so this
		// can compose the sentence in the person's language — see
		// internal/browser/session.go. A merely generic o.Err (anything
		// else) can't be translated; its own Error() text goes out as-is.
		result := o.Text
		switch {
		case errors.As(o.Err, &paymentBlocked):
			result = i18n.T(lang, "browser.reason_"+string(paymentBlocked.Risk.Reason))
		case errors.As(o.Err, &irreversibleBlocked):
			result = i18n.T(lang, "browser.irreversible_blocked", irreversibleBlocked.Label)
		case o.Err != nil:
			a.log.Warn("browser task failed", "err", o.Err)
			result = "Не получилось открыть сайт. Попробуйте ещё раз или предложите другой вариант."
		}
		if result == "" {
			result = i18n.T(lang, "browser.task_done_generic")
		}
		liveLink := ""
		if errors.As(o.Err, &paymentBlocked) || errors.As(o.Err, &irreversibleBlocked) || o.HandoffReason != "" {
			if o.HandoffReason != "" {
				result = i18n.T(lang, "browser.handoff_message", i18n.T(lang, "browser.reason_"+o.HandoffReason))
			}
			token, issueErr := a.browserLinks.Issue(o.ID)
			if issueErr == nil {
				owner := o.Owner
				resolve := func() (*browser.Session, bool) {
					s := m.Session(owner)
					if s != nil {
						m.Touch(owner)
					}
					return s, s != nil
				}
				view := liveView{SessionID: o.ID, Resolve: resolve, Expires: time.Now().Add(15 * time.Minute)}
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
				result += i18n.T(lang, "browser.live_view_appended", liveLink)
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
				if err := r.Send(ctx, o.Owner, i18n.T(lang, "browser.live_view_label", liveLink)); err != nil {
					a.log.Warn("browser live link send", "err", err)
				}
			}
		} else {
			_ = a.store.AppendHistory(o.Owner, store.Turn{Role: "assistant", Text: result, At: time.Now()})
		}
		recipient := o.Owner
		if o.GroupID != "" {
			recipient = o.GroupID
			if liveLink != "" {
				result = "Для продолжения отправил автору запроса ссылку в личку."
			}
		}
		shot := o.Screenshot
		if o.GroupID != "" {
			shot = nil
		}
		if err := sendBrowserResult(ctx, r, recipient, result, shot); err != nil {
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

// sendBrowserResult uses the screenshot caption as the one result message on
// every photo-capable channel. Sending it once as text and again as a caption
// creates duplicate bubbles; if the photo upload fails, ordinary text remains
// the reliable fallback.
func sendBrowserResult(ctx context.Context, r router, owner, result string, screenshot []byte) error {
	if len(screenshot) > 0 {
		if err := r.SendPhoto(ctx, owner, screenshot, trim(result, 900)); err == nil {
			return nil
		}
	}
	return r.Send(ctx, owner, result)
}
