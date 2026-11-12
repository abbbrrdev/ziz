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
