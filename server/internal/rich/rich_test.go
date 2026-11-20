package rich

import "testing"

func TestOptionsTextAndValidation(t *testing.T) {
	o := Options{Title: "Кино на вечер", Items: []Option{
		{Title: "Дюна", Subtitle: "19:30 · Chaplin", Price: "от 2 500 ₸", Choice: "Дюна в 19:30"},
		{Title: "Аватар", URL: "https://kino.kz/tickets", ImageURL: "https://kino.kz/poster.jpg"},
	}}
	if err := o.Validate(); err != nil {
		t.Fatal(err)
	}
	if got, want := o.Text(), "# Кино на вечер\n1. **Дюна**\n19:30 · Chaplin · от 2 500 ₸\n2. **Аватар**"; got != want {
		t.Fatalf("Text() = %q, want %q", got, want)
	}
	bad := o
	bad.Items[1].URL = "javascript:alert(1)"
	if err := bad.Validate(); err == nil {
		t.Fatal("unsafe url was accepted")
	}
}

// TestPlainListMatchesTextOnlyChannelFormat is the regression test for the
// iMessage bug where the fallback text repeated a markdown title/bold items
// and gave no hint how to reply, so the model added a separate "показал
// карточку" message to compensate. PlainList is the whole message on a
// channel with no rich UI: no title heading, no bold, items only — plus the
// one line that tells the person a number or the option's name both work.
func TestPlainListMatchesTextOnlyChannelFormat(t *testing.T) {
	o := Options{Title: "Что подключить?", Items: []Option{
		{Title: "Google Календарь"},
		{Title: "Gmail"},
	}}
	got := o.PlainList()
	want := "1. Google Календарь\n2. Gmail\nНапиши номер или название"
	if got != want {
		t.Fatalf("PlainList() = %q, want %q", got, want)
	}
}

func TestPlainListIncludesSubtitlePriceURLAndNote(t *testing.T) {
	o := Options{Title: "Кино на вечер", Note: "(карта © OpenStreetMap)", Items: []Option{
		{Title: "Дюна", Subtitle: "19:30 · Chaplin", Price: "от 2 500 ₸", URL: "https://kino.kz/tickets"},
		{Title: "Аватар", MapURL: "https://2gis.kz/geo/71.44,51.18"},
	}}
	got := o.PlainList()
	want := "1. Дюна — 19:30 · Chaplin · от 2 500 ₸\n🎟 https://kino.kz/tickets\n2. Аватар\n📍 https://2gis.kz/geo/71.44,51.18\n(карта © OpenStreetMap)\nНапиши номер или название"
	if got != want {
		t.Fatalf("PlainList() = %q, want %q", got, want)
	}
}

func TestOptionsValidateRejectsUnsafeMapURL(t *testing.T) {
	o := Options{Title: "Кафе", Items: []Option{
		{Title: "Кафе без улицы", MapURL: "https://2gis.kz/geo/71.44,51.18"},
		{Title: "Другое"},
	}}
	if err := o.Validate(); err != nil {
		t.Fatalf("a well-formed https map_url must be accepted: %v", err)
	}
	o.Items[0].MapURL = "javascript:alert(1)"
	if err := o.Validate(); err == nil {
		t.Fatal("unsafe map_url was accepted")
	}
}

func TestHistorySummaryCarriesURLsForward(t *testing.T) {
	o := Options{Title: "Сеансы", Items: []Option{
		{Title: "10:00 · Dostar Cinema", URL: "https://kino.kz/buy/1"},
		{Title: "11:00 · Arman", URL: "https://kino.kz/buy/2"},
		{Title: "12:00 · No Link"},
	}}
	got := o.HistorySummary()
	want := "[Показал варианты «Сеансы»: 10:00 · Dostar Cinema → https://kino.kz/buy/1; 11:00 · Arman → https://kino.kz/buy/2; 12:00 · No Link]"
	if got != want {
		t.Fatalf("HistorySummary() = %q, want %q", got, want)
	}
}
