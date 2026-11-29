package booking

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestMockEndToEndAndOwnership(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	one := Slot{ServiceID: "cut", StaffID: "a", Start: start}
	two := Slot{ServiceID: "cut", StaffID: "a", Start: start.Add(time.Hour)}
	m := NewMock([]Service{{ID: "cut", Name: "Cut", Duration: time.Hour}}, []Staff{{ID: "a"}}, []Slot{one, two})
	client := Client{TelegramID: 1}
	other := Client{TelegramID: 2}
	slots, err := m.Slots(ctx, "cut", "a", start, start.Add(3*time.Hour))
	if err != nil || len(slots) != 2 {
		t.Fatalf("slots: %v %v", slots, err)
	}
	a, err := m.Book(ctx, one, client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Reschedule(ctx, a.ID, other, two); !errors.Is(err, ErrForbidden) {
		t.Fatalf("foreign reschedule: %v", err)
	}
	if err = m.Cancel(ctx, a.ID, other); !errors.Is(err, ErrForbidden) {
		t.Fatalf("foreign cancel: %v", err)
	}
	if _, err = m.Reschedule(ctx, a.ID, client, two); err != nil {
		t.Fatal(err)
	}
	got, err := m.FindClientBookings(ctx, client)
	if err != nil || len(got) != 1 || !sameSlot(got[0].Slot, two) {
		t.Fatalf("find: %v %v", got, err)
	}
	if err = m.Cancel(ctx, a.ID, client); err != nil {
		t.Fatal(err)
	}
	got, err = m.FindClientBookings(ctx, client)
	if err != nil || len(got) != 0 {
		t.Fatalf("after cancel: %v %v", got, err)
	}
}

func TestMockConcurrentBookingAndIsolation(t *testing.T) {
	slot := Slot{ServiceID: "s", StaffID: "a", Start: time.Now()}
	services := []Service{{ID: "s", Duration: time.Hour}}
	a := NewMock(services, nil, []Slot{slot})
	b := NewMock(services, nil, []Slot{slot})
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	for i := int64(1); i <= 20; i++ {
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			if _, err := a.Book(context.Background(), slot, Client{TelegramID: id}); err == nil {
				mu.Lock()
				wins++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if wins != 1 {
		t.Fatalf("wins=%d", wins)
	}
	if _, err := b.Book(context.Background(), slot, Client{TelegramID: 1}); err != nil {
		t.Fatalf("other company: %v", err)
	}
}
