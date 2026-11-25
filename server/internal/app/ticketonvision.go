package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/desktop"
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
	"ровно так, как указано в задании. ЗАПРЕЩЕНО: вводить любые платёжные данные (номер карты, CVV, срок " +
	"действия), переходить или оставаться на странице стороннего платёжного сервиса (например freedompay.kz) — " +
	"увидев такую страницу, сразу останавливайся и сообщи об этом в ответе, ничего там не нажимай. Не выдумывай " +
	"номер телефона или код — только то, что в задании. Если не можешь найти нужный элемент (место, кнопку, " +
	"поле) — опиши словами, что видишь на экране, вместо угадывания."

// visionRunner lazily builds the ticketon-scoped computer-use runner — needs
// m.a.cfg, not available at struct construction time.
func (m *ticketonBookingManager) visionRunner() *desktop.OpenAIRunner {
	if m.runner == nil {
		r := desktop.NewOpenAIRunner(m.a.cfg.OpenAIKey, m.a.cfg.ComputerModel)
		r.ExtraInstructions = ticketonVisionInstructions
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
type ticketonHands struct{ sess *browser.Session }

func (h ticketonHands) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
	if j.Kind == "step" {
		j.AllowIrreversible = true
	}
	return h.sess.Do(ctx, j)
}

// runVisionStep drives sess with the computer-use model until it answers
// with text (or MaxSteps runs out). No progress callback: this is one
// bounded sub-step of a single tool call, not a long-running background task
// like web_task.
func (m *ticketonBookingManager) runVisionStep(ctx context.Context, sess *browser.Session, instruction string) (string, error) {
	return m.visionRunner().Run(ctx, instruction, ticketonHands{sess: sess}, desktop.Info{Name: "ticketon.kz", OS: "linux"})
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
			"любую форму входа — дальше ничего не делай, просто коротко опиши, что видишь на экране.",
		row, row, place)
	_, err := m.runVisionStep(ctx, sess, instruction)
	return err
}

// sendPhoneByVision types phone into the real login form (only called after
// internal/ticketon's cheap DOM-selector attempt already failed to find the
// field — see SendCode) and clicks whatever "send code" control it finds.
func (m *ticketonBookingManager) sendPhoneByVision(ctx context.Context, sess *browser.Session, phone string) ([]string, error) {
	instruction := fmt.Sprintf(
		"На экране форма входа ticketon.kz. Введи номер телефона %s в поле для телефона и нажми кнопку отправки "+
			"кода (может называться «Отправить», «Получить код», «Продолжить» или похоже). Останови выполнение "+
			"сразу после отправки — код подтверждения ещё не пришёл, его вводить рано.", phone)
	if _, err := m.runVisionStep(ctx, sess, instruction); err != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz: couldn't send phone number: %w", err)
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

// sendCodeByVision types the one-time code (only called after
// internal/ticketon's DOM-selector attempt already failed — see VerifyCode)
// and checks the session_id cookie for success afterward, same as the
// DOM-based path: the model's own "done" isn't trusted on its own, a wrong
// code still "submits" fine from the page's perspective.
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
