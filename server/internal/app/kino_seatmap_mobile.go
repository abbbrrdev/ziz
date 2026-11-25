package app

import (
	"context"

	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mobileapi"
)

// seatmapStatusNames translates buildSeatmapRows' widget.Seat* codes (single
// letters, sized for Telegram's widget byte budget) into the mobile
// contract's readable strings (mobile/src/api/types.ts's SeatmapSeat.status)
// — mobile JSON has no such budget to economize for.
var seatmapStatusNames = map[string]string{
	"f": "free",
	"o": "other",
	"x": "taken",
}

// sendKinoSeatmapMobile is sendKinoSeatmap's mobile-app counterpart: the same
// full, every-seat hall grid (see buildSeatmapRows), captured as a "seatmap"
// message (internal/mobileapi.Capture.AddSeatmap) instead of a Telegram
// Widget. Unlike the Telegram tap (which calls back through WidgetData and
// internal/app's own kinoSeatmapRegistry, see handleKinoSeatmapTap), a seat
// tap on mobile just sends "Ряд <row>, место <place>" as the person's next
// chat message — the same mechanism an ordinary "choices" tap already uses
// (see ChoiceOption's doc comment) — so no extra tap-resolution plumbing is
// needed here: the agent picks the conversation back up from there with its
// usual tool calls, the same as if the person had typed it themselves.
func (a *app) sendKinoSeatmapMobile(ctx context.Context, title, owner string, plan kino.HallPlan) bool {
	cap, ok := mobileapi.CaptureFrom(ctx)
	if !ok || owner != cap.Owner {
		return false
	}
	built := buildSeatmapRows(plan)
	if len(built) == 0 {
		return false
	}
	rows := make([]mobileapi.SeatmapRow, len(built))
	for i, row := range built {
		seats := make([]mobileapi.SeatmapSeat, len(row.Seats))
		for j, s := range row.Seats {
			seats[j] = mobileapi.SeatmapSeat{Place: s.Place, X: s.Col, Status: seatmapStatusNames[s.Status]}
		}
		rows[i] = mobileapi.SeatmapRow{Label: row.Label, Seats: seats}
	}
	cap.AddSeatmap(title, rows)
	return true
}
