package widget

import (
	"fmt"
	"strings"
	"testing"
)

func TestEveryTemplateFitsTelegramSizeLimits(t *testing.T) {
	for _, kind := range []Kind{Options, Confirm, Status, Briefing, Seatmap} {
		html, err := HTML(kind)
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckHTML(html); err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		// Belt-and-braces: anything that could leak network access or the
		// disallowed input primitives is a hard failure, not just a size one.
		for _, bad := range []string{"fetch(", "XMLHttpRequest", "WebSocket", "<input", "alert(", "http://", "https://"} {
			if strings.Contains(html, bad) {
				t.Fatalf("%s: template contains forbidden %q", kind, bad)
			}
		}
	}
}

// TestOptionsTemplateDoesNotDoubleMarkAlreadySelectedEmoji is the
// regression test for a selected row ending up as "✅ ✅ Да": the template
// has no JS engine to run in a Go test, so this asserts on the source
// itself — the old unconditional "✅ "+o.t concatenation must be gone, and a
// guard against an already-checkmarked title must be present.
func TestOptionsTemplateDoesNotDoubleMarkAlreadySelectedEmoji(t *testing.T) {
	html, err := HTML(Options)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html, `(sel==o.i?"✅ ":"")+o.t`) {
		t.Fatal("options template still unconditionally prefixes ✅, regardless of the title's own emoji")
	}
	if !strings.Contains(html, "✅") || !strings.Contains(html, "test(o.t)") {
		t.Fatalf("options template must guard the ✅ mark against a title that already starts with one: %s", html)
	}
}

// TestOptionsDataItemCarriesMapURL checks the bug-6 wiring: an options item
// with no coordinates-derived URL (o.u, opened only after a choice) still
// has a dedicated map_url field (o.m) the template can render as a
// "📍 На карте" link regardless of selection — see internal/app/rich.go.
func TestOptionsDataItemCarriesMapURL(t *testing.T) {
	d := OptionsData{Title: "Кафе", Items: []OptionsDataItem{
		{Title: "Кафе без улицы", MapURL: "https://2gis.kz/geo/71.44,51.18", ID: "a1"},
	}}
	js, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, `"m":"https://2gis.kz/geo/71.44,51.18"`) {
		t.Fatalf("js = %s, want the map_url under key \"m\"", js)
	}
	html, err := HTML(Options)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "o.m") || !strings.Contains(html, "На карте") {
		t.Fatalf("options template does not render the map_url field: %s", html)
	}
}

func TestHTMLRejectsUnknownKind(t *testing.T) {
	if _, err := HTML(Kind("nope")); err == nil {
		t.Fatal("unknown kind must error")
	}
}

func TestOptionsDataMarshalsUnderDataLimit(t *testing.T) {
	d := OptionsData{Title: "Кино на вечер", Items: []OptionsDataItem{
		{Title: "Дюна", Subtitle: "19:30 · Chaplin", Price: "2 500 ₸", URL: "https://kino.kz/x", ID: "a1"},
		{Title: "Аватар", Subtitle: "21:00 · Kinopark", Price: "3 000 ₸", ID: "a2"},
	}, Note: "выбери один"}
	js, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if len(js) > MaxDataBytes {
		t.Fatalf("chat_data is %d bytes, over the limit", len(js))
	}
	if !strings.Contains(js, `"i":"a1"`) {
		t.Fatalf("js = %s", js)
	}
}

func TestOptionsDataMarshalRejectsOversizedPayload(t *testing.T) {
	d := OptionsData{Title: strings.Repeat("т", 2000)}
	if _, err := d.Marshal(); err == nil {
		t.Fatal("oversized chat_data must error so the caller falls back to the button card")
	}
}

func TestConfirmDataRoundTrip(t *testing.T) {
	d := ConfirmData{Question: "Забронировать столик на 4, пт 20:00?", YesID: "y1", NoID: "n1"}
	js, err := d.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(js, `"y":"y1"`) || !strings.Contains(js, `"n":"n1"`) {
		t.Fatalf("js = %s", js)
	}
}

func TestStatusAndBriefingDataMarshal(t *testing.T) {
	s := StatusData{Title: "Хинкальная", Steps: []StatusDataStep{{Label: "Написал ресторану", State: "done"}, {Label: "Ждём ответа", State: "now"}}}
	if _, err := s.Marshal(); err != nil {
		t.Fatal(err)
	}
	b := BriefingData{Date: "2026-11-11", Sections: []BriefingDataSection{{Header: "🌤 Погода", Lines: []string{"В Астане от -5 до 2°C"}}}}
	if _, err := b.Marshal(); err != nil {
		t.Fatal(err)
	}
}

func TestPackSeatmapRowRoundTripsLabelPlaceAndState(t *testing.T) {
	got := PackSeatmapRow("5", []string{"14", "13", "9"}, []string{SeatFree, SeatOther, SeatTaken})
	if want := "5:14f13o9x"; got != want {
		t.Fatalf("PackSeatmapRow = %q, want %q", got, want)
	}
}

func seatmapHall(rows, seatsPerRow int, title string) SeatmapData {
	d := SeatmapData{Title: title}
	for r := 1; r <= rows; r++ {
		places := make([]string, seatsPerRow)
		states := make([]string, seatsPerRow)
		for i := range places {
			places[i] = fmt.Sprintf("%d", i+1)
			states[i] = SeatFree
		}
		d.Rows = append(d.Rows, PackSeatmapRow(fmt.Sprintf("%d", r), places, states))
	}
	return d
}

// TestSeatmapDataFitsBudgetForARealisticHall is the whole point of packing
// each row into one compact string instead of one JSON object per seat (like
// Options does, which is exactly why Options is capped at 6 items) — a
// real multiplex-size hall (the biggest seen so far: 134 seats) must fit
// comfortably under the 1024-byte chat_data limit, with headroom for a
// larger IMAX/VIP hall too.
func TestSeatmapDataFitsBudgetForARealisticHall(t *testing.T) {
	d := seatmapHall(9, 20, "Kinopark 8 IMAX Saryarka, сегодня 21:30") // 180 seats
	js, err := d.Marshal()
	if err != nil {
		t.Fatalf("180-seat hall must fit under the budget, got: %v", err)
	}
	if len(js) > MaxDataBytes {
		t.Fatalf("chat_data is %d bytes, over the %d limit", len(js), MaxDataBytes)
	}
}

// TestSeatmapDataMarshalRejectsOversizedHall mirrors
// TestOptionsDataMarshalRejectsOversizedPayload: a hall too big for the
// budget must error, not silently truncate, so the caller
// (kinoBookingManager.Seats) can fall back to the plain seat list.
func TestSeatmapDataMarshalRejectsOversizedHall(t *testing.T) {
	d := seatmapHall(30, 20, "Самый большой зал где-нибудь") // 600 seats
	if _, err := d.Marshal(); err == nil {
		t.Fatal("oversized hall must error so the caller falls back to the plain list")
	}
}

func TestSizeStaysWithinTelegramWidgetRange(t *testing.T) {
	for _, kind := range []Kind{Options, Confirm, Status, Briefing, Seatmap} {
		for _, rows := range []int{0, 1, 6, 13} {
			w, h := Size(kind, rows)
			if w < 200 || w > 600 {
				t.Fatalf("%s rows=%d width=%d out of 200-600", kind, rows, w)
			}
			if h < 50 || h > 600 {
				t.Fatalf("%s rows=%d height=%d out of 50-600", kind, rows, h)
			}
		}
	}
}
