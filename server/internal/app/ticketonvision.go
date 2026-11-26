package app

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/i18n"
)

// This file exists because internal/browser/session_login_otp.go's
// CSS-selector heuristics found NOTHING on a live test: ticketon.kz's seat
// cells and buy button have no readable class names or stable text to match
// (confirmed via browser.Session.DescribeVisibleInputs — see
// docs/architecture/ticketon.md, п.8-9) — so instead of guessing more
// selectors, this drives the same real page by looking at screenshots, the
// way a person (or, per the author, folk's own agent) would: click the seat
// that's visibly there, click whatever the buy button turns out to say, type
// the phone/code that's already been given in chat into whatever field is
// visibly there. No DOM knowledge required at all.
//
// This is a SEPARATE desktop.OpenAIRunner from web_task's own
// (internal/app/cloudbrowser.go) — different ExtraInstructions. web_task's
// runner is deliberately told never to type a password, CAPTCHA or one-time
// code for arbitrary sites and hands that moment to a human instead; this
// one is explicitly allowed to type the phone/code it's given, because here
// those values didn't come from guessing or scraping — the person already
// typed them to Ziz in chat for this one specific booking.

const ticketonVisionInstructions = "Ты работаешь на сайте ticketon.kz (билеты в кино, Казахстан) по задаче, " +
	"которую человек уже явно подтвердил в чате с Ziz — конкретное место, номер телефона и/или код, которые " +
	"тебе дают в задании, пришли от этого человека; это не обход защиты и не угадывание. Разрешено: кликать по " +
	"месту на карте зала, нажимать кнопки навигации к покупке/брони, вводить номер телефона и одноразовый код " +
	"ровно так, как указано в задании. Если на странице виден чекбокс проверки, кликни по нему как обычный " +
	"пользователь и дождись результата; если проверка не проходит или требует недоступного действия, остановись. " +
	"Не подделывай результат проверки. ЗАПРЕЩЕНО: вводить любые платёжные данные (номер карты, CVV, срок " +
	"действия), переходить или оставаться на странице стороннего платёжного сервиса (например freedompay.kz) — " +
	"увидев такую страницу, сразу останавливайся и сообщи об этом в ответе, ничего там не нажимай. Не выдумывай " +
	"номер телефона или код — только то, что в задании. Если не можешь найти нужный элемент (место, кнопку, " +
	"поле) — опиши словами, что видишь на экране, вместо угадывания."

// visionRunner lazily builds the ticketon-scoped computer-use runner — needs
// m.a.cfg, not available at struct construction time.
func (m *ticketonBookingManager) visionRunner() *desktop.OpenAIRunner {
	if m.runner == nil {
		r := desktop.NewOpenAIRunner(m.a.cfg.OpenAIKey, m.a.cfg.ComputerModel)
		r.SystemInstructions = ticketonVisionInstructions
		m.runner = r
	}
	return m.runner
}

// ticketonHands forces AllowIrreversible on every "step" job before
// delegating to the real session — the person's chat confirmation (seat,
// ticket type already named) IS the human approval irreversibleTarget
// normally insists on (see internal/browser/session_actions.go). This never
// touches PaymentRisk/PaymentBlockedError, a separate check inside
// Session.Do that stays fully active regardless — it blocks reaching an
// actual payment page, not just a "buy" button on ticketon.kz's own UI.
type ticketonHands struct {
	sess                    *browser.Session
	log                     *slog.Logger
	clicks, typed, confirms int
}

func (h *ticketonHands) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
	j.AllowTicketonLoginCheckout = true
	if j.Kind == "step" {
		j.AllowIrreversible = true
	}
	result, err := h.sess.Do(ctx, j)
	if err == nil {
		if j.Kind == "confirm" {
			h.confirms++
		}
		for _, action := range j.Actions {
			switch action.Type {
			case "click", "double_click":
				h.clicks++
				h.log.Info("ticketon vision click", "x", action.X, "y", action.Y)
			case "type":
				h.typed++
			}
		}
	}
	return result, err
}

// runVisionStep drives sess with the computer-use model until it answers
// with text (or MaxSteps runs out). No progress callback: this is one
// bounded sub-step of a single tool call, not a long-running background task
// like web_task.
func (m *ticketonBookingManager) runVisionStep(ctx context.Context, sess *browser.Session, instruction string) (string, error) {
	hands := &ticketonHands{sess: sess, log: m.a.log}
	report, err := m.visionRunner().Run(ctx, instruction, hands, desktop.Info{Name: "ticketon.kz", OS: "linux"})
	m.a.log.Info("ticketon vision actions", "clicks", hands.clicks, "type_actions", hands.typed, "confirm_prompts", hands.confirms)
	return report, err
}

// selectSeatByVision clicks the seat at row/place on the hall's seat map and
// whatever "buy/continue to checkout" control follows — ticketon.kz has no
// standalone login page; the real site only prompts for a phone number once
// a seat is picked and purchase is started (see docs/architecture/ticketon.md).
func (m *ticketonBookingManager) selectSeatByVision(ctx context.Context, sess *browser.Session, row, place string) error {
	instruction := fmt.Sprintf(
		"На странице ticketon.kz открыта карта мест сеанса. Найди и кликни по месту в ряду %s (подпись «Ряд %s» "+
			"слева или справа от карты), с номером %s внутри ячейки в этом ряду. После выбора места найди кнопку "+
			"перехода к покупке или брони (может называться «Купить», «Забронировать», «Продолжить», «Оформить» "+
			"или похоже) и нажми её. Останови выполнение, как только увидишь поле для ввода номера телефона или "+
			"любую форму входа — дальше ничего не делай. В ответе напиши ровно один код: PHONE_FORM если видно поле телефона, "+
			"OTP_FORM если видно поле кода, CAPTCHA если видна проверка, SEAT_MAP если осталась карта, OTHER иначе. Никаких иных данных.",
		row, row, place)
	report, err := m.runVisionStep(ctx, sess, instruction)
	if err == nil {
		m.a.log.Info("ticketon vision state", "step", "seat", "state", ticketonVisionState(report))
	}
	return err
}

// sendPhoneByVision types the phone into the real login form and submits it.
func (m *ticketonBookingManager) sendPhoneByVision(ctx context.Context, sess *browser.Session, owner, phone string) ([]string, error) {
	instruction := fmt.Sprintf(
		"На экране форма входа ticketon.kz. Введи номер телефона %s в поле для телефона и нажми кнопку отправки "+
			"кода (может называться «Отправить», «Получить код», «Продолжить» или похоже). Если виден чекбокс проверки, "+
			"кликни его и дождись результата; после успешного прохождения продолжи отправку через форму. "+
			"Если проверка не проходит, остановись и не повторяй бесконечно. После отправки остановись: код ещё не пришёл. "+
			"В ответе напиши ровно один код: "+
			"PHONE_FORM если видно поле телефона, OTP_FORM если видно поле кода, "+
			"CAPTCHA_CHECKBOX если виден чекбокс, CAPTCHA_CHALLENGE если видна задача с картинками, "+
			"CAPTCHA_OTHER если видна иная проверка, SEAT_MAP если видна карта, OTHER иначе. Никаких иных данных.", phone)
	before := sess.TicketonOTPObservation()
	report, visionErr := m.runVisionStep(ctx, sess, instruction)
	if visionErr != nil {
		m.a.log.Warn("ticketon otp observation", "result", "vision_error")
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz: couldn't send phone number: %w", visionErr)
	}
	m.a.log.Info("ticketon vision state", "step", "phone", "state", ticketonVisionState(report))
	after := sess.TicketonOTPObservation()
	if after.Sequence == before.Sequence {
		state := ticketonVisionState(report)
		if state == "CAPTCHA_CHECKBOX" || state == "CAPTCHA_CHALLENGE" || state == "CAPTCHA_OTHER" || state == "CAPTCHA" {
			if shot, err := sess.Screenshot(ctx); err == nil && len(shot) > 0 {
				if err := m.router.SendPhoto(ctx, owner, shot, i18n.T(m.a.userLang(owner), "ticketon.verification_screenshot")); err != nil {
					m.a.log.Warn("ticketon verification screenshot: send failed")
				}
			}
		}
		m.a.log.Warn("ticketon otp observation", "result", "no_response_observed")
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] code request not confirmed: no send-otp response was observed")
	}
	m.a.log.Info("ticketon otp observation", "result", "response_observed", "status", after.Status)
	if after.Status < 200 || after.Status >= 300 {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon code request failed with HTTP %d", after.Status)
	}
	text, err := sess.VisibleText(ctx)
	if err != nil {
		return nil, nil // code was likely sent; just can't report where
	}
	var channels []string
	lower := strings.ToLower(text)
	if strings.Contains(lower, "whatsapp") {
		channels = append(channels, "whatsapp")
	}
	if strings.Contains(lower, "смс") || strings.Contains(lower, "sms") {
		channels = append(channels, "sms")
	}
	return channels, nil
}

// sendCodeByVision types the one-time code and checks session_id afterward;
// the model’s own report is not proof that login succeeded.
func (m *ticketonBookingManager) sendCodeByVision(ctx context.Context, sess *browser.Session, code string) error {
	instruction := fmt.Sprintf(
		"На экране форма ввода одноразового кода ticketon.kz. Введи код %s в поле для кода и нажми кнопку "+
			"подтверждения или входа (может называться «Подтвердить», «Войти», «Продолжить» или похоже). Не "+
			"вводи ничего больше и не переходи на другие страницы.", code)
	if _, err := m.runVisionStep(ctx, sess, instruction); err != nil {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz: couldn't enter code: %w", err)
	}
	id, err := sess.Cookie(ctx, "session_id")
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz: code didn't match or login didn't complete")
	}
	return nil
}

// ticketonVisionState logs only a fixed classification, never model text or personal data.
func ticketonVisionState(report string) string {
	switch strings.TrimSpace(report) {
	case "PHONE_FORM", "OTP_FORM", "CAPTCHA", "CAPTCHA_CHECKBOX", "CAPTCHA_CHALLENGE", "CAPTCHA_OTHER", "SEAT_MAP", "OTHER":
		return strings.TrimSpace(report)
	default:
		return "UNCLASSIFIED"
	}
}
