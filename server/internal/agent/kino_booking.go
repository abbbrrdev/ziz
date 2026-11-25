package agent

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/rauan/ziz/internal/claude"
)

var errNoKinoBooking = errors.New("[internal note — do not quote, reply in the user's language] kino.kz seat booking is off (needs ZIZ_KINO_BOOKING=on)")

// KinoBooking is app-owned because reserving a seat needs a real, logged-in
// browser session (internal/browser + internal/kino's authenticated calls) —
// internal/agent never touches those packages directly, same reasoning as
// BrowserTasks/PlatonusAccount above. kino.kz has no password at all (only a
// one-time code behind a CAPTCHA), so there is nothing to store — every
// method here may come back asking the person to follow a live-view link and
// log in themselves; the caller should relay that link as-is and retry the
// same tool once the person says they're done.
type KinoBooking interface {
	// Seats reads free seats for one session (good candidates only — not the
	// whole hall) with their ticket-type prices. LoginLink non-empty means
	// "not logged in yet"; Seats/Discounts are empty in that case. MovieName/
	// AgeRestriction travel along only so a tap on a visual seat-map card
	// (Shown=true, see KinoSeatsResult) can ask the person to confirm with
	// enough detail for a later movie_reserve_seat call — Seats itself
	// doesn't need them for anything else.
	Seats(ctx context.Context, owner string, in KinoSeatsInput) (KinoSeatsResult, error)
	// Reserve holds one seat (~5 minutes) and immediately creates the order,
	// returning the checkout link the person pays at themselves.
	Reserve(ctx context.Context, owner string, in KinoReserveInput) (KinoReservation, error)
	// Cancel releases a reservation the person changed their mind about.
	Cancel(ctx context.Context, owner string, invoiceID int, reservationID string, seanceID int) error
}

type KinoDiscount struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Price int    `json:"price_kzt"`
}

type KinoSeat struct {
	Row       string         `json:"row"`
	Place     string         `json:"place"`
	Discounts []KinoDiscount `json:"discounts"`
}

type KinoSeatsInput struct {
	CityID, MovieID, CinemaID, SeanceID int
	MovieName, AgeRestriction           string
}

type KinoSeatsResult struct {
	LoginLink   string     `json:"login_link,omitempty"`
	HallName    string     `json:"hall_name,omitempty"`
	TheatreName string     `json:"theatre_name,omitempty"`
	Seats       []KinoSeat `json:"seats,omitempty"`
	// Discounts is the hall's available ticket types, independent of any
	// specific seat — populated whenever Seats itself isn't (Shown==true),
	// since a free-typed answer to a seat-map screenshot ("ряд 6, место 3,
	// студенческий") still needs a discount_id to call movie_reserve_seat
	// with; Telegram's own widget tap flow ignores this (it resolves the
	// discount itself, see internal/app/kino_seatmap.go's handleKinoSeatmapTap).
	Discounts []KinoDiscount `json:"discounts,omitempty"`
	// Shown is true when a visual seat-map card or screenshot was already
	// sent directly (Telegram Widgets or a live kino.kz screenshot, see
	// internal/app/kino_seatmap.go / kinobooking.go's sendSeatScreenshot) —
	// Seats is empty in that case, and the model should not also
	// describe/re-list seats.
	Shown bool `json:"-"`
}

type KinoReserveInput struct {
	MovieID        int
	MovieName      string
	AgeRestriction string
	CinemaID       int
	SeanceID       int
	CityID         int
	Row, Place     string
	DiscountID     string
}

type KinoReservation struct {
	LoginLink        string `json:"login_link,omitempty"`
	CheckoutURL      string `json:"checkout_url,omitempty"`
	Amount           int    `json:"amount_kzt,omitempty"`
	ExpiresInMinutes int    `json:"expires_in_minutes,omitempty"`
	InvoiceID        int    `json:"invoice_id,omitempty"`
	ReservationID    string `json:"reservation_id,omitempty"`
}

func (a *Agent) SetKinoBooking(k KinoBooking) {
	a.kinoBooking = k
	if a.kinoBookingToolsRegistered {
		return
	}
	for _, t := range kinoBookingTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.kinoBookingToolsRegistered = true
}

func kinoBookingTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "movie_seats",
				Description: "Показать свободные места и цены по типам билета для конкретного сеанса (session_id/cinema_id — из kino_sessions, movie_name/age_restriction — из kino_movies). " +
					"Если человек ещё не входил в kino.kz в этом разговоре, вернётся login_link — пришли его как есть одной строкой и попроси войти самому (это не ты вводишь, вход по одноразовому коду). " +
					"После того как человек напишет, что вошёл, вызови снова. " +
					"Если вернулось shown=true — карта мест уже отправлена отдельной карточкой/картинкой, твой ответ в этом ходе должен остаться пустым; " +
					"когда человек потом назовёт ряд, место и тип билета текстом, бери discount_id для movie_reserve_seat из поля discounts (сопоставь по названию тарифа), а не выдумывай и не пересказывай это поле человеку. " +
					"Если человек назвал только ряд и место, без типа билета — НЕ вызывай movie_seats снова (карта уже показана и не изменилась): " +
					"просто спроси обычным текстом, какой тип билета, перечисли варианты из уже полученного discounts. " +
					"Как только тип билета известен — сразу вызывай movie_reserve_seat, не переспрашивая лишний раз.",
				InputSchema: schema(`{"type":"object","required":["movie_id","movie_name","age_restriction","cinema_id","session_id"],"properties":{
					"movie_id":{"type":"integer"},"movie_name":{"type":"string"},"age_restriction":{"type":"string","description":"например «16», как в kino_movies"},
					"cinema_id":{"type":"integer"},"session_id":{"type":"integer"},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"}
				}}`),
			},
			run: runKinoSeats,
		},
		{
			def: claude.Tool{
				Name: "movie_reserve_seat",
				Description: "Забронировать одно место (ряд+место из movie_seats) и сразу создать заказ. Возвращает ссылку на оплату — " +
					"пришли её человеку как есть, скажи что бронь держится 5 минут, и что оплатить нужно ему самому на сайте. " +
					"Никогда не открывай эту ссылку сам и не подтверждай оплату. Если login_link вернулся вместо ссылки — то же самое, что в movie_seats.",
				InputSchema: schema(`{"type":"object","required":["movie_id","movie_name","age_restriction","cinema_id","session_id","row","place","discount_id"],"properties":{
					"movie_id":{"type":"integer"},"movie_name":{"type":"string"},"age_restriction":{"type":"string","description":"например «16», как в kino_movies"},
					"cinema_id":{"type":"integer"},"session_id":{"type":"integer"},
					"row":{"type":"string"},"place":{"type":"string"},
					"discount_id":{"type":"string","description":"id типа билета из movie_seats (Взрослый/Студенческий/...)"},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"}
				}}`),
			},
			run: runKinoReserveSeat,
		},
		{
			def: claude.Tool{
				Name:        "movie_cancel_reservation",
				Description: "Отменить бронь места по просьбе человека («передумал», «не надо») — сразу освобождает место, не дожидаясь, пока бронь истечёт сама через 5 минут.",
				InputSchema: schema(`{"type":"object","required":["invoice_id","reservation_id","session_id"],"properties":{
					"invoice_id":{"type":"integer"},"reservation_id":{"type":"string"},"session_id":{"type":"integer"}
				}}`),
			},
			run: runKinoCancelReservation,
		},
	}
}

func personalKinoBooking(a *Agent, tc toolCtx) error {
	if a.kinoBooking == nil {
		return errNoKinoBooking
	}
	if tc.group != nil {
		return errors.New("[internal note — do not quote, reply in the user's language] ticket booking is available only in personal chat")
	}
	return nil
}

func runKinoSeats(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalKinoBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		MovieID        int    `json:"movie_id"`
		MovieName      string `json:"movie_name"`
		AgeRestriction string `json:"age_restriction"`
		CinemaID       int    `json:"cinema_id"`
		SessionID      int    `json:"session_id"`
		City           string `json:"city"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	result, err := a.kinoBooking.Seats(ctx, tc.handle, KinoSeatsInput{
		CityID: city.ID, MovieID: p.MovieID, CinemaID: p.CinemaID, SeanceID: p.SessionID,
		MovieName: p.MovieName, AgeRestriction: p.AgeRestriction,
	})
	if err != nil {
		return nil, err
	}
	if result.Shown {
		claude.TurnFrom(ctx).MarkCardShown("[showed seat map for the session]")
		// Keep this note as terse and purely procedural as ask_choice's own
		// ("options already sent as a separate message; don't repeat them and
		// wait for the person's reply", buttons.go) — a longer, explanation-style note
		// here once read as something to paraphrase back to the person
		// instead of a silent-wait signal, and the model answered with that
		// paraphrase in English even though the person had just written in
		// Russian (see movie_reserve_seat's description for the discount_id
		// mechanics instead of repeating them here).
		return map[string]any{
			"shown": true, "discounts": result.Discounts,
			"note": "[internal note — do not quote, reply in the user's language] seat map already shown as a separate message; wait for the person's reply",
		}, nil
	}
	return result, nil
}

func runKinoReserveSeat(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalKinoBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		MovieID        int    `json:"movie_id"`
		MovieName      string `json:"movie_name"`
		AgeRestriction string `json:"age_restriction"`
		CinemaID       int    `json:"cinema_id"`
		SessionID      int    `json:"session_id"`
		Row            string `json:"row"`
		Place          string `json:"place"`
		DiscountID     string `json:"discount_id"`
		City           string `json:"city"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	return a.kinoBooking.Reserve(ctx, tc.handle, KinoReserveInput{
		MovieID: p.MovieID, MovieName: p.MovieName, AgeRestriction: p.AgeRestriction,
		CinemaID: p.CinemaID, SeanceID: p.SessionID, CityID: city.ID,
		Row: p.Row, Place: p.Place, DiscountID: p.DiscountID,
	})
}

func runKinoCancelReservation(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalKinoBooking(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		InvoiceID     int    `json:"invoice_id"`
		ReservationID string `json:"reservation_id"`
		SessionID     int    `json:"session_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if err := a.kinoBooking.Cancel(ctx, tc.handle, p.InvoiceID, p.ReservationID, p.SessionID); err != nil {
		return nil, err
	}
	return map[string]bool{"cancelled": true}, nil
}
