package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/voice"
)

type filteredCallStarter interface {
	StartFiltered(context.Context, voice.FilteredRequest, func(voice.Result)) (string, error)
}

// startFilteredCalls is independent of the legacy direct-audio switch.
func (a *app) startFilteredCalls(ctx context.Context, r router) {
	if !a.cfg.LiveCalls {
		return
	}
	svc := newCalls(a.cfg, a.log)
	if svc == nil || a.speech == nil || r.tg == nil {
		return
	}
	a.liveCallHold = newLiveCallHold(r.tg)
	a.wireFilteredCalls(ctx, svc, newLiveCallProgress(r.tg))
}

func (a *app) wireFilteredCalls(appCtx context.Context, svc filteredCallStarter, progress *liveCallProgress) {
	a.wireFilteredCallsWithRetryDelay(appCtx, svc, progress, 5*time.Minute)
}

func (a *app) wireFilteredCallsWithRetryDelay(appCtx context.Context, svc filteredCallStarter, progress *liveCallProgress, retryDelay time.Duration) {
	model := newLLM(a.cfg, a.usage)
	start := func(callCtx context.Context, owner string, req livecalls.CallRequest, check func() error, done func()) (string, error) {
		if !a.cfg.LiveCalls || !a.skillGate(owner, "live_calls") {
			return "", errors.New("звонки выключены")
		}
		id, ok := strings.CutPrefix(owner, "tg:")
		chatID, err := strconv.ParseInt(id, 10, 64)
		if !ok || err != nil || chatID <= 0 {
			return "", errors.New("живой звонок доступен только в личном чате Telegram")
		}
		policy, err := livecalls.DefaultCallPolicy()
		if err != nil || !policy.Allows(a.now(), 1) {
			return "", errors.New("тихие часы: позвоню после 09:00 по времени Алматы")
		}
		if a.cfg.Outreach == voice.ModeTest && outreach.NormalizePhone(a.cfg.OutreachTestTo) == "" {
			return "", errors.New("не задан тестовый номер для звонков")
		}
		if a.cfg.Calls == voice.ModeTest && outreach.NormalizePhone(a.cfg.OutreachTestTo) == "" {
			return "", errors.New("не задан тестовый номер для звонков")
		}
		var nonce [16]byte
		if _, err := rand.Read(nonce[:]); err != nil {
			return "", errors.New("не удалось начать звонок")
		}
		callID := hex.EncodeToString(nonce[:])
		lang := a.userLang(owner)
		if err := progress.Start(appCtx, callID, owner, chatID, i18n.T(lang, "live_call.dialing")); err != nil {
			return "", errors.New("не удалось показать ход звонка")
		}
		loc, err := time.LoadLocation("Asia/Almaty")
		if err != nil {
			_ = progress.Finish(appCtx, callID, owner, 3, i18n.T(lang, "live_call.not_started"))
			return "", err
		}
		bookingTime, err := time.ParseInLocation("2006-01-02 15:04", req.Booking.Date+" "+req.Booking.Time, loc)
		if err != nil || !bookingTime.After(a.now()) {
			_ = progress.Finish(appCtx, callID, owner, 3, i18n.T(lang, "live_call.not_started"))
			return "", errors.New("время бронирования прошло или указано неверно")
		}
		var dialAttempts atomic.Int32
		beforeDial := func() error {
			attempt := dialAttempts.Add(1)
			if attempt > 2 {
				return errors.New("повторный набор запрещён")
			}
			if appCtx.Err() != nil || callCtx.Err() != nil || !a.cfg.LiveCalls || !a.skillGate(owner, "live_calls") || !policy.Allows(a.now(), int(attempt)) || !bookingTime.After(a.now()) {
				return errors.New("звонок сейчас недоступен")
			}
			reserved, err := a.store.ReserveCallToday(owner, a.now().In(loc).Format(time.DateOnly), a.cfg.CallsUserMaxDay)
			if err != nil || !reserved {
				return errors.New("дневная квота исчерпана")
			}
			if appCtx.Err() != nil || !policy.Allows(a.now(), 1) || !bookingTime.After(a.now()) {
				return errors.New("наступили тихие часы")
			}
			if check != nil {
				return check()
			}
			return nil
		}
		request := voice.FilteredRequest{Owner: owner, Phone: req.BusinessPhone, Booking: req.Booking, Language: lang, STT: a.speech, TTS: a.speech, Model: model, BeforeDial: beforeDial}
		if a.liveCallHold != nil {
			request.OwnerDecision = func(ctx context.Context, condition string) <-chan voice.OwnerDecision {
				return a.liveCallHold.request(ctx, chatID, condition, lang)
			}
		}
		finish := func(result voice.Result) {
			if done != nil {
				defer done()
			}
			text := i18n.T(lang, "live_call.unconfirmed")
			if result.Status == "confirmed" {
				text = i18n.T(lang, "live_call.booked", req.Business, req.Booking.Date, req.Booking.Time, req.Booking.People, req.Booking.Name)
				if req.Booking.Kind != "" {
					text = i18n.T(lang, "live_call.venue_booked", req.Business, req.Booking.Date, req.Booking.Time, req.Booking.DurationMinutes, req.Booking.People, req.Booking.Name)
				}
			} else if result.Status == "confirmed_with_condition" {
				text = "Заведение подтвердило бронь на согласованном условии: «" + result.Summary + "»."
			} else if result.Status == "no_answer" {
				text = i18n.T(lang, "live_call.no_answer")
			}
			_ = progress.Finish(appCtx, callID, owner, 5, text)
		}
		err = startFilteredWithRetry(callCtx, svc, request, func(attempt int, status string) {
			if status == "connected" {
				_ = progress.Update(appCtx, callID, owner, uint64(attempt*2-1), i18n.T(lang, "live_call.talking"))
			} else if status == "retry" {
				_ = progress.Update(appCtx, callID, owner, 2, "Повторю через 5 минут")
			}
		}, finish, retryDelay)
		if err != nil {
			_ = progress.Finish(appCtx, callID, owner, 5, i18n.T(lang, "live_call.not_started"))
			return "", err
		}
		return "[internal note — wait for the progress message]", nil
	}
	a.agent.SetLiveCallStarter(func(_ context.Context, owner string, req livecalls.CallRequest) (string, error) {
		return start(appCtx, owner, req, nil, nil)
	})
	if a.meetup != nil {
		a.meetup.startCall = start
		a.meetup.callCtx = appCtx
	}
}
