package widget

import (
	"strings"
	"testing"
)

func TestEveryTemplateFitsTelegramSizeLimits(t *testing.T) {
	for _, kind := range []Kind{Options, Confirm, Status, Briefing} {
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

func TestSizeStaysWithinTelegramWidgetRange(t *testing.T) {
	for _, kind := range []Kind{Options, Confirm, Status, Briefing} {
		for _, rows := range []int{0, 1, 6} {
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
