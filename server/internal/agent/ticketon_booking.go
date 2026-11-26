package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
)

var errNoTicketonBooking = errors.New("[internal note — do not quote, reply in the user's language] ticket booking on ticketon.kz is off (requires ZIZ_TICKETON_BOOKING=on)")

// TicketonBooking is app-owned because showing seats and reserving one needs
// a real browser session (internal/browser + internal/ticketon's
// authenticated calls) — internal/agent never touches those packages
// directly, same reasoning as KinoBooking above.
//
// EXPERIMENTAL (24.11.2026): a live test found ticketon.kz's send-otp rejects
// a hand-built POST (even with correct CSRF) with HTTP 401 — almost
// certainly Cloudflare Turnstile on the phone form, which a crafted request
// never gives a chance to run. internal/ticketon/booking.go's SendOTP/
// VerifyOTP were rewritten to drive the real page instead (real keyboard
// input + real button click, see internal/browser/session_login_otp.go),
// which at least lets Turnstile execute — but this is UNVERIFIED against
// both the real DOM (never inspected directly, only network traffic via
// HAR) and Cloudflare's separate headless+CDP fingerprinting. If the next
// live test still fails, fall back to ticketon_seats-hands-a-link-only (see
// docs/architecture/ticketon.md for that shape) by removing the two tool
// entries below again.
type TicketonBooking interface {
	// Seats shows the hall as a real screenshot of ticketon.kz's own seat
	// picker (needs no login) and returns the ticket types sellable for this
	// session, independent of any one seat.
	Seats(ctx context.Context, owner string, in TicketonSeatsInput) (TicketonSeatsResult, error)
	// LoggedIn reports whether owner's session is already authenticated.
	LoggedIn(ctx context.Context, owner string) (bool, error)
	// SendCode asks ticketon.kz to send a one-time code to phone. Channels
	// reports where it actually went (WhatsApp in the one real case seen).
	SendCode(ctx context.Context, owner, phone string) (channels []string, err error)
	// VerifyCode submits the code the person read back to Ziz; on success
	// owner's session is authenticated from then on.
	VerifyCode(ctx context.Context, owner, phone, code string) error
	// Reserve holds the seat, creates the order and returns the FreedomPay
	// link the person finishes payment at themselves — no live view needed.
	Reserve(ctx context.Context, owner string, in TicketonReserveInput) (TicketonReservation, error)
}

// TicketonDiscount is one sellable ticket type ("Взрослый", "Студенческий",
// …) for a session — Category is what Reserve's PriceCategory expects back.
type TicketonDiscount struct {
	Category string `json:"category"`
	Name     string `json:"name"`
	Price    int    `json:"price_kzt"`
}

type TicketonSeatsInput struct {
	EventID, SessionID, HallID, VenueID int
	EventName                           string
}

type TicketonSeatsResult struct {
	Discounts []TicketonDiscount `json:"discounts,omitempty"`
	// Link is the same anonymous seat-picker page as the screenshot, but live
	// and clickable — see the TEMPORARY fallback note on TicketonBooking
	// above: until Turnstile is sorted out, this is how the person actually
	// finishes picking a seat, logging in and paying, not ticketon_reserve_seat.
	Link string `json:"link"`
	// Shown is true once the screenshot was actually sent — Seats always
	// attempts it (unlike kino.kz there's no separate "mobile vs Telegram"
	// path to fall back to), this only flips to false if the send itself
	// failed, in which case there is nothing visual to point the person at.
	Shown bool `json:"-"`
}

type TicketonReserveInput struct {
	EventID, SessionID, HallID, VenueID int
	Row, Place, PriceCategory           string
	EventName                           string
}

type TicketonReservation struct {
	// NeedLogin means owner isn't authenticated yet — the model should ask
	// for a phone number and drive SendCode/VerifyCode via ticketon_login,
	// then retry this same call.
	NeedLogin        bool   `json:"-"`
	PayLink          string `json:"pay_link,omitempty"`
	OrderID          string `json:"order_id,omitempty"`
	Amount           int    `json:"amount_kzt,omitempty"`
	ExpiresInMinutes int    `json:"expires_in_minutes,omitempty"`
}

func (a *Agent) SetTicketonBooking(t TicketonBooking) {
	a.ticketonBooking = t
	if a.ticketonBookingToolsRegistered {
		return
	}
	for _, tl := range ticketonBookingTools() {
		a.toolIndex[tl.def.Name] = tl
		a.toolDefs = append(a.toolDefs, tl.def)
	}
	a.ticketonBookingToolsRegistered = true
}

func ticketonBookingTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "ticketon_seats",
				Description: "Показать карту мест и типы билетов на ticketon.kz для сеанса (event_id — из ticketon_movies или ticketon_sessions, " +
					"session_id/hall_id/venue_id — из ticketon_sessions). Входа не требует. Карта придёт отдельной картинкой — " +
					"твой ответ в этом ходе должен остаться пустым, не пересказывай карту и не переводи note своими словами. discounts — цены по " +
					"всему залу, не по конкретному месту (в разных секторах могут продаваться разные типы); не называй их человеку заранее. " +
					"Если ID выбранного сеанса отсутствуют в контексте, сначала заново вызови ticketon_movies и ticketon_sessions, " +
					"найди выбранный сеанс по фильму, дате, времени и кинотеатру. Не выдумывай ID и не передавай нули. " +
					"Когда он назовёт ряд и место — спроси тип билета, сопоставь с discounts по названию и вызови ticketon_reserve_seat; если тот " +
					"ответит ошибкой о недоступном типе — в ней перечислены настоящие варианты для этого места.",
				InputSchema: schema(`{"type":"object","required":["event_id","session_id","hall_id","venue_id"],"properties":{
					"event_id":{"type":"integer","minimum":1},"event_name":{"type":"string"},
					"session_id":{"type":"integer","minimum":1},"hall_id":{"type":"integer","minimum":1},"venue_id":{"type":"integer","minimum":1}
				}}`),
			},
			run: runTicketonSeats,
		},
		{
			def: claude.Tool{
				Name: "ticketon_login",
				Description: "Войти на ticketon.kz по номеру телефона и одноразовому коду — только когда ticketon_reserve_seat " +
					"вернул need_login. Сначала спроси у человека номер телефона и вызови с одним только phone — код придёт ему в " +
					"WhatsApp или смс; попытка отправки не подтверждена, не утверждай, что код отправлен. Спроси, пришёл ли код. " +
					"и вызови снова с теми же phone и уже с code. После успеха повтори прерванный ticketon_reserve_seat.",
				InputSchema: schema(`{"type":"object","required":["phone"],"properties":{
					"phone":{"type":"string","description":"в формате +7XXXXXXXXXX"},
					"code":{"type":"string","description":"одноразовый код из WhatsApp/смс; не указывай при первом вызове"}
				}}`),
			},
			run: runTicketonLogin,
		},
		{
			def: claude.Tool{
				Name: "ticketon_reserve_seat",
				Description: "Забронировать место (ряд+место из ticketon_seats) и сразу создать заказ. Возвращает pay_link — " +
					"ссылку на отдельную, не требующую входа страницу оплаты (FreedomPay); пришли её человеку как есть и скажи, " +
					"что платить нужно самому на сайте, сам её не открывай и оплату не подтверждай. Если вернулся need_login=true — " +
					"сначала проведи вход через ticketon_login, потом вызови это снова с теми же параметрами.",
				InputSchema: schema(`{"type":"object","required":["event_id","event_name","session_id","hall_id","venue_id","row","place","price_category"],"properties":{
					"event_id":{"type":"integer"},"event_name":{"type":"string"},
					"session_id":{"type":"integer"},"hall_id":{"type":"integer"},"venue_id":{"type":"integer"},
					"row":{"type":"string"},"place":{"type":"string"},
					"price_category":{"type":"string","description":"category из discounts в ticketon_seats, например «student»"}
				}}`),
			},
			run: runTicketonReserveSeat,
		},
	}
}

func personalTicketonBooking(a *Agent, tc toolCtx) error {
	if a.ticketonBooking == nil {
		return errNoTicketonBooking
	}
	if tc.group != nil {
		return errors.New("[internal note — do not quote, reply in the user's language] ticket booking is only available in direct chats")
	}
	return nil
}

func runTicketonSeats(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalTicketonBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		EventID   int    `json:"event_id"`
		EventName string `json:"event_name"`
		SessionID int    `json:"session_id"`
		HallID    int    `json:"hall_id"`
		VenueID   int    `json:"venue_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.EventID <= 0 || p.SessionID <= 0 || p.HallID <= 0 || p.VenueID <= 0 {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] missing or invalid Ticketon IDs; call ticketon_movies and ticketon_sessions again, match the selected movie, date, time and cinema, then retry ticketon_seats with the actual IDs; never invent IDs")
	}
	if err := a.ticketonSessions.validate(tc.handle, p.EventName, p.EventID, p.SessionID, p.HallID, p.VenueID); err != nil {
		return nil, err
	}
	result, err := a.ticketonBooking.Seats(ctx, tc.handle, TicketonSeatsInput{
		EventID: p.EventID, SessionID: p.SessionID, HallID: p.HallID, VenueID: p.VenueID,
		EventName: p.EventName,
	})
	if err != nil {
		return nil, err
	}
	if result.Shown {
		claude.TurnFrom(ctx).MarkCardShown("[showed seat map for session]")
		return map[string]any{
			"shown": true, "discounts": result.Discounts, "link": result.Link,
			"note": "[internal note — do not quote, reply in the user's language] seat map already sent as a separate message; wait for their response",
		}, nil
	}
	return result, nil
}

func runTicketonLogin(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalTicketonBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		Phone string `json:"phone"`
		Code  string `json:"code"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	// The model sometimes passes back the phone exactly as the person typed
	// it (e.g. "77713061616", no "+") — ticketon.kz's send-otp rejects that
	// silently from its side, which otherwise surfaces as a confusing
	// generic "service error" instead of the real cause.
	phone := outreach.NormalizePhone(p.Phone)
	if phone == "" {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] doesn't look like a phone number: %q", p.Phone)
	}
	p.Phone = phone
	if p.Code == "" {
		channels, err := a.ticketonBooking.SendCode(ctx, tc.handle, p.Phone)
		if err != nil {
			return nil, err
		}
		return map[string]any{"sent_unconfirmed": true, "channels": channels, "note": "[internal note — do not quote, reply in the user's language] the browser attempted to request a code, but delivery and even submission are not verified. Do not claim it was sent. Ask the person whether a code arrived; if not, say the attempt was not confirmed."}, nil
	}
	if err := a.ticketonBooking.VerifyCode(ctx, tc.handle, p.Phone, p.Code); err != nil {
		return nil, err
	}
	return map[string]any{"logged_in": true}, nil
}

func runTicketonReserveSeat(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalTicketonBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		EventID       int    `json:"event_id"`
		EventName     string `json:"event_name"`
		SessionID     int    `json:"session_id"`
		HallID        int    `json:"hall_id"`
		VenueID       int    `json:"venue_id"`
		Row           string `json:"row"`
		Place         string `json:"place"`
		PriceCategory string `json:"price_category"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if err := a.ticketonSessions.validate(tc.handle, p.EventName, p.EventID, p.SessionID, p.HallID, p.VenueID); err != nil {
		return nil, err
	}
	result, err := a.ticketonBooking.Reserve(ctx, tc.handle, TicketonReserveInput{
		EventID: p.EventID, SessionID: p.SessionID, HallID: p.HallID, VenueID: p.VenueID,
		Row: p.Row, Place: p.Place, PriceCategory: p.PriceCategory, EventName: p.EventName,
	})
	if err != nil {
		return nil, err
	}
	if result.NeedLogin {
		return map[string]any{"need_login": true}, nil
	}
	return result, nil
}
