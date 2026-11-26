package app

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/widget"
)

// kinoSeatmapContextTTL caps how long a sent seat-map widget stays tappable
// — generous enough for someone to actually look at the hall and decide,
// short enough that a stale context doesn't linger if they never answer.
const kinoSeatmapContextTTL = 15 * time.Minute

// kinoSeatmapContext is everything handleKinoSeatmapTap needs to turn a
// "<row>:<place>" tap into a chat confirmation — kept server-side, keyed by
// the widget message (widgetRef, from widgetstatus.go), never sent to the
// client. Losing this (e.g. a server restart between showing the map and the
// tap) just means the tap is treated as stale — asking again is cheap.
type kinoSeatmapContext struct {
	Owner          string
	MovieID        int
	MovieName      string
	AgeRestriction string
	CinemaID       int
	SeanceID       int
	CityID         int
	Plan           kino.HallPlan
	Expires        time.Time
}

type kinoSeatmapRegistry struct {
	mu   sync.Mutex
	byID map[string]kinoSeatmapContext
}

func newKinoSeatmapRegistry() *kinoSeatmapRegistry {
	return &kinoSeatmapRegistry{byID: map[string]kinoSeatmapContext{}}
}

func (reg *kinoSeatmapRegistry) put(chatID, messageID int64, c kinoSeatmapContext) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	now := time.Now()
	for k, v := range reg.byID {
		if now.After(v.Expires) {
			delete(reg.byID, k)
		}
	}
	reg.byID[widgetRef(chatID, messageID)] = c
}

func (reg *kinoSeatmapRegistry) get(chatID, messageID int64) (kinoSeatmapContext, bool) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	c, ok := reg.byID[widgetRef(chatID, messageID)]
	if !ok || time.Now().After(c.Expires) {
		return kinoSeatmapContext{}, false
	}
	return c, true
}

// sendKinoSeatmap renders plan as a kino.kz-style seat grid (internal/widget's
// Seatmap kind) in a Telegram Widget and remembers enough to resolve a later
// tap (see handleKinoSeatmapTap). ok=false (no error) means it just isn't
// applicable here — not Telegram, widgets off, no router yet — the caller
// falls back to the plain text seat list; an error means it tried and the
// hall didn't fit the widget's byte budget, same fallback either way.
func (a *app) sendKinoSeatmap(ctx context.Context, title, owner string, plan kino.HallPlan, info kinoSeatmapContext) (ok bool, err error) {
	if !a.cfg.TGWidgets || !strings.HasPrefix(owner, "tg:") {
		return false, nil
	}
	if a.kinoSeatmaps == nil || a.kinoBookingMgr == nil || a.kinoBookingMgr.router.tg == nil {
		return false, nil
	}
	chatID, err := telegramChatIDFromHandle(owner)
	if err != nil {
		return false, nil
	}

	data := widget.SeatmapData{Title: title}
	for _, row := range buildSeatmapRows(plan) {
		places := make([]string, len(row.Seats))
		states := make([]string, len(row.Seats))
		for i, s := range row.Seats {
			places[i], states[i] = s.Place, s.Status
		}
		data.Rows = append(data.Rows, widget.PackSeatmapRow(row.Label, places, states))
	}
	chatData, err := data.Marshal()
	if err != nil {
		return false, err
	}
	html, err := widget.HTML(widget.Seatmap)
	if err != nil {
		return false, err
	}
	width, height := widget.Size(widget.Seatmap, len(data.Rows))
	messageID, err := a.kinoBookingMgr.router.tg.SendWidget(ctx, chatID, html, width, height, chatData, "", true)
	if err != nil {
		return false, err
	}
	info.Expires = a.now().Add(kinoSeatmapContextTTL)
	a.kinoSeatmaps.put(chatID, messageID, info)
	return true, nil
}

// seatmapSeat/seatmapRow are the channel-neutral shape buildSeatmapRows
// produces from a kino.HallPlan — one row, left-to-right, classified against
// the hall's majority price zone. Telegram's widget packs these into
// SeatmapData's compact string format (see sendKinoSeatmap); the mobile app
// lays them out in a real fixed-width grid keyed by Col, one cell per column
// (see sendKinoSeatmapMobile) — which is why Col is Place parsed as a number,
// not kino.Seat.X: X is the hall's raw on-screen pixel coordinate (see its
// doc comment and bestFreeSeats' geometric-center use of it), on a scale
// that has nothing to do with column count and left most of a real hall's
// rows rendered empty off-screen. Place numbering is what actually carries
// the aisle gap (row "5" can jump straight from place 7 to 11), matching how
// kino.kz's own site lays the hall out.
type seatmapSeat struct {
	Place  string
	Col    int
	Status string // widget.SeatFree / SeatOther / SeatTaken
}

type seatmapRow struct {
	Label string
	Seats []seatmapSeat
}

func buildSeatmapRows(plan kino.HallPlan) []seatmapRow {
	standard := majorityPlaceType(plan.Seats)
	byRow := map[string][]kino.Seat{}
	var rowOrder []string
	for _, s := range plan.Seats {
		if _, seen := byRow[s.Row]; !seen {
			rowOrder = append(rowOrder, s.Row)
		}
		byRow[s.Row] = append(byRow[s.Row], s)
	}
	// kino.kz's hall-plan response groups seats by row in lexicographic
	// string order ("1","10","11",…,"2","3"…), not screen order — sort row
	// labels as numbers (falling back to string compare for a non-numeric
	// label, e.g. a lettered VIP row) so row "2" doesn't print after row "13".
	sort.SliceStable(rowOrder, func(i, j int) bool {
		ni, erri := strconv.Atoi(rowOrder[i])
		nj, errj := strconv.Atoi(rowOrder[j])
		if erri == nil && errj == nil {
			return ni < nj
		}
		return rowOrder[i] < rowOrder[j]
	})
	rows := make([]seatmapRow, 0, len(rowOrder))
	for _, label := range rowOrder {
		seats := byRow[label]
		sort.Slice(seats, func(i, j int) bool { return seats[i].X < seats[j].X })
		row := seatmapRow{Label: label, Seats: make([]seatmapSeat, len(seats))}
		for i, s := range seats {
			status := widget.SeatOther
			switch {
			case !s.Free():
				status = widget.SeatTaken
			case s.PlaceTypeID == standard:
				status = widget.SeatFree
			}
			// Place is the hall's own seat number and already carries the aisle
			// gap (see seatmapSeat's doc comment) — fall back to i so one
			// non-numeric Place can't collapse the whole row onto column 0.
			col := i
			if n, err := strconv.Atoi(s.Place); err == nil {
				col = n
			}
			row.Seats[i] = seatmapSeat{Place: s.Place, Col: col, Status: status}
		}
		rows = append(rows, row)
	}
	return rows
}

// majorityPlaceType picks the hall's main price zone — the one most seats
// belong to — so the widget can mark everything else as a visually distinct
// "other zone" (typically VIP or a front/back strip) without needing to know
// kino.kz's own zone-naming conventions.
func majorityPlaceType(seats []kino.Seat) string {
	counts := map[string]int{}
	for _, s := range seats {
		counts[s.PlaceTypeID]++
	}
	best, bestN := "", -1
	for id, n := range counts {
		if n > bestN {
			best, bestN = id, n
		}
	}
	return best
}

// handleKinoSeatmapTap resolves a tap inside the seat-map widget (see
// sendKinoSeatmap). The payload is "<row>:<place>", not an internal/action
// id — see widget.SeatmapData's doc comment on why a 130-seat hall can't
// afford one id per seat — so this never touches a.actions; context comes
// from a.kinoSeatmaps instead. It does not reserve anything itself: it asks
// for confirmation in the ordinary chat (ask_choice), and the actual
// reservation happens when the person answers "да" and the agent calls
// movie_reserve_seat — the same path as if they'd typed the request
// themselves, matching the project's rule that a booking action is
// confirmed in chat, not fired straight from a tap.
func (a *app) handleKinoSeatmapTap(ctx context.Context, r router, m telegram.Message, info kinoSeatmapContext) {
	_ = r.tg.AnswerWidgetQuery(ctx, m.WidgetQueryID, "ok")
	row, place, ok := strings.Cut(m.WidgetData, ":")
	if !ok {
		return
	}
	lang := a.userLang(info.Owner)
	seat, ok := info.Plan.Seat(row, place)
	if !ok || !seat.Free() {
		_ = r.Send(ctx, info.Owner, i18n.T(lang, "kino.seat_taken"))
		return
	}
	discounts := info.Plan.DiscountsFor(seat)
	if len(discounts) == 0 {
		_ = r.Send(ctx, info.Owner, i18n.T(lang, "kino.seat_price_not_found"))
		return
	}
	buttons := make([]rich.Choice, len(discounts))
	for i, d := range discounts {
		buttons[i] = rich.Choice{
			Label: fmt.Sprintf("%s %d ₸", d.Name, d.Price),
			Value: fmt.Sprintf("да, забронируй: movie_id=%d movie_name=%q age_restriction=%q cinema_id=%d session_id=%d row=%s place=%s discount_id=%s (%s, %d ₸)",
				info.MovieID, info.MovieName, info.AgeRestriction, info.CinemaID, info.SeanceID, row, place, d.DiscountID, d.Name, d.Price),
		}
	}
	title := fmt.Sprintf("Ряд %s, место %s — какой билет?", row, place)
	if len(discounts) == 1 {
		title = fmt.Sprintf("Ряд %s, место %s — %s %d ₸. Забронировать?", row, place, discounts[0].Name, discounts[0].Price)
	}
	choices := rich.Choices{Title: title, Buttons: buttons, Confirmation: true}
	if err := newRichManager(a, r, nil).AskChoice(ctx, info.Owner, nil, choices); err != nil {
		a.log.Warn("kino seatmap: ask choice after tap", "err", err)
	}
}
