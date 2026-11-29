package booking

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAltegioLifecycleAndIsolation(t *testing.T) {
	var mutations int
	var changed bool
	var deleted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/book_record/12":
			if r.Method != "POST" || r.Header.Get("Authorization") != "Bearer partner" {
				t.Error("create authorization or method")
			}
			mutations++
			var b map[string]any
			if json.NewDecoder(r.Body).Decode(&b) != nil || b["phone"] != "+77001234567" || b["fullname"] != "Client" {
				t.Error("invalid create payload")
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"success":true,"data":[{"id":1,"record_id":42}]}`))
		case "/locations/12/appointments/42":
			if r.Header.Get("Authorization") != "Bearer partner, User company" {
				t.Error("company authorization")
			}
			if r.Method == "DELETE" {
				mutations++
				deleted = true
				w.WriteHeader(204)
				return
			}
			if deleted {
				w.WriteHeader(404)
				return
			}
			w.Write([]byte(`{"success":true,"data":{"id":42,"staff_id":2,"datetime":"2026-12-01T10:00:00Z","services":[{"id":1}],"client":{"phone":"+7 700 123 45 67"}}}`))
		case "/book_record/12/42":
			if r.Method != "PUT" || r.Header.Get("Authorization") != "Bearer partner, User company" {
				t.Error("reschedule authorization or method")
			}
			mutations++
			changed = true
			w.Write([]byte(`{"success":true,"data":{"id":42}}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{8}, 32)
	registry, err := OpenAltegioRegistry(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	a, err := NewAltegio(server.URL, "12", "partner", "company", server.Client(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	a.SetRegistry(registry)
	c := Client{TelegramID: 77, Phone: "+77001234567", Name: "Client"}
	slot := Slot{ServiceID: "1", StaffID: "2", Start: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	booked, err := a.Book(context.Background(), slot, c)
	if err != nil || booked.ID != "42" {
		t.Fatalf("book: %v %v", booked, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "altegio_bookings.json"))
	if err != nil || bytes.Contains(raw, []byte("77001234567")) {
		t.Fatal("phone exposed")
	}
	registry, err = OpenAltegioRegistry(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	a.SetRegistry(registry)
	if err = a.Cancel(context.Background(), "42", Client{TelegramID: 88, Phone: c.Phone}); !errors.Is(err, ErrForbidden) {
		t.Fatal("foreign client", err)
	}
	if mutations != 1 {
		t.Fatal("foreign mutation")
	}
	found, err := a.FindClientBookings(context.Background(), Client{TelegramID: 77})
	if err != nil || len(found) != 1 || found[0].ID != "42" {
		t.Fatalf("find: %v %v", found, err)
	}
	slot.Start = slot.Start.Add(time.Hour)
	if _, err = a.Reschedule(context.Background(), "42", Client{TelegramID: 77}, slot); err != nil || !changed {
		t.Fatal("reschedule", err)
	}
	if err = a.Cancel(context.Background(), "42", Client{TelegramID: 77}); err != nil || !deleted {
		t.Fatal("cancel", err)
	}
	found, err = a.FindClientBookings(context.Background(), Client{TelegramID: 77})
	if err != nil || len(found) != 0 {
		t.Fatal("find deleted", err)
	}
}
func TestAltegioAmbiguousMutation(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer s.Close()
	a, _ := NewAltegio(s.URL, "1", "partner", "user", s.Client(), time.UTC)
	reg, _ := OpenAltegioRegistry(t.TempDir(), bytes.Repeat([]byte{9}, 32))
	a.SetRegistry(reg)
	_, err := a.Book(context.Background(), Slot{ServiceID: "1", StaffID: "2", Start: time.Now()}, Client{TelegramID: 1, Name: "X", Phone: "+77001234567"})
	if !errors.Is(err, ErrUncertain) {
		t.Fatal(err)
	}
}
