package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

type fakeKinoBooking struct {
	seatsResult  KinoSeatsResult
	reserveInput KinoReserveInput
	reserveCalls int
	reservation  KinoReservation
	cancelCalls  int
}

func (f *fakeKinoBooking) Seats(_ context.Context, _ string, _ KinoSeatsInput) (KinoSeatsResult, error) {
	return f.seatsResult, nil
}

func (f *fakeKinoBooking) Reserve(_ context.Context, _ string, in KinoReserveInput) (KinoReservation, error) {
	f.reserveCalls++
	f.reserveInput = in
	return f.reservation, nil
}

func (f *fakeKinoBooking) Cancel(context.Context, string, int, string, int) error {
	f.cancelCalls++
	return nil
}

func TestMovieSeatsReturnsLoginLink(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeKinoBooking{seatsResult: KinoSeatsResult{LoginLink: "https://ziz/s/abc"}}
	a.SetKinoBooking(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_seats", Input: json.RawMessage(`{"movie_id":1,"cinema_id":2,"session_id":3}`)})
	if result.IsError {
		t.Fatalf("movie_seats = %+v", result)
	}
	if !strings.Contains(result.Content, "https://ziz/s/abc") {
		t.Fatalf("expected login link in result, got %s", result.Content)
	}
}

// TestMovieSeatsShownIncludesDiscounts is the regression test for a bug
// where a screenshot/widget response (Shown=true) dropped the hall's ticket
// types entirely — the model had a card the person could read but no
// discount_id to call movie_reserve_seat with once they typed a seat and
// ticket type back in plain text.
func TestMovieSeatsShownIncludesDiscounts(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeKinoBooking{seatsResult: KinoSeatsResult{
		Shown:     true,
		Discounts: []KinoDiscount{{ID: "student", Name: "Студенческий", Price: 1200}},
	}}
	a.SetKinoBooking(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_seats", Input: json.RawMessage(`{"movie_id":1,"cinema_id":2,"session_id":3}`)})
	if result.IsError {
		t.Fatalf("movie_seats = %+v", result)
	}
	if !strings.Contains(result.Content, "student") || !strings.Contains(result.Content, "Студенческий") {
		t.Fatalf("expected discounts in shown result, got %s", result.Content)
	}
}

func TestMovieReserveSeatDelegatesInput(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeKinoBooking{reservation: KinoReservation{CheckoutURL: "https://kino.kz/checkout/1", ExpiresInMinutes: 5}}
	a.SetKinoBooking(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_reserve_seat", Input: json.RawMessage(`{
		"movie_id":12405,"movie_name":"Соңыра","age_restriction":"16",
		"cinema_id":72,"session_id":7114836,"row":"5","place":"8","discount_id":"adult"
	}`)})
	if result.IsError {
		t.Fatalf("movie_reserve_seat = %+v", result)
	}
	if fake.reserveCalls != 1 || fake.reserveInput.MovieName != "Соңыра" || fake.reserveInput.Row != "5" || fake.reserveInput.Place != "8" || fake.reserveInput.DiscountID != "adult" {
		t.Fatalf("Reserve got %+v", fake.reserveInput)
	}
}

func TestMovieToolsRejectedInGroup(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetKinoBooking(&fakeKinoBooking{})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1", group: &group.Message{}}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_seats", Input: json.RawMessage(`{"movie_id":1,"cinema_id":2,"session_id":3}`)})
	if !result.IsError {
		t.Fatal("movie_seats must be rejected in a group chat")
	}
}

func TestMovieCancelReservation(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeKinoBooking{}
	a.SetKinoBooking(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_cancel_reservation", Input: json.RawMessage(`{"invoice_id":1,"reservation_id":"r1","session_id":3}`)})
	if result.IsError {
		t.Fatalf("movie_cancel_reservation = %+v", result)
	}
	if fake.cancelCalls != 1 {
		t.Fatalf("expected 1 cancel call, got %d", fake.cancelCalls)
	}
}

func TestMovieToolsErrorWithoutSetKinoBooking(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "movie_seats", Input: json.RawMessage(`{"movie_id":1,"cinema_id":2,"session_id":3}`)})
	if !result.IsError {
		t.Fatal("movie_seats must error when kino booking was never configured")
	}
}
