package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/ticketon"
)

type fakeTicketonBooking struct {
	seatsResult      TicketonSeatsResult
	loggedIn         bool
	sendCodeChannels []string
	sendCodeCalls    int
	verifyCodeCalls  int
	verifyCodePhone  string
	verifyCodeCode   string
	reserveInput     TicketonReserveInput
	reserveCalls     int
	reservation      TicketonReservation
}

func (f *fakeTicketonBooking) Seats(context.Context, string, TicketonSeatsInput) (TicketonSeatsResult, error) {
	return f.seatsResult, nil
}

func (f *fakeTicketonBooking) LoggedIn(context.Context, string) (bool, error) { return f.loggedIn, nil }

func (f *fakeTicketonBooking) SendCode(_ context.Context, _ string, phone string) ([]string, error) {
	f.sendCodeCalls++
	return f.sendCodeChannels, nil
}

func (f *fakeTicketonBooking) VerifyCode(_ context.Context, _ string, phone, code string) error {
	f.verifyCodeCalls++
	f.verifyCodePhone, f.verifyCodeCode = phone, code
	return nil
}

func (f *fakeTicketonBooking) Reserve(_ context.Context, _ string, in TicketonReserveInput) (TicketonReservation, error) {
	f.reserveCalls++
	f.reserveInput = in
	return f.reservation, nil
}

func TestTicketonSeatsShownIncludesDiscountsAndLink(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{seatsResult: TicketonSeatsResult{
		Shown:     true,
		Link:      "https://ticketon.kz/cinema/event/x/session/2",
		Discounts: []TicketonDiscount{{Category: "student", Name: "Студенческий", Price: 1100}},
	}}
	a.SetTicketonBooking(fake)
	a.ticketonSessions.update("tg:1", nil, 1, []ticketon.Session{{ID: 2, HallID: 3, VenueID: 4}})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_seats",
		Input: json.RawMessage(`{"event_id":1,"session_id":2,"hall_id":3,"venue_id":4}`)})
	if result.IsError {
		t.Fatalf("ticketon_seats = %+v", result)
	}
	if !strings.Contains(result.Content, "student") || !strings.Contains(result.Content, "Студенческий") {
		t.Fatalf("expected discounts in shown result, got %s", result.Content)
	}
	if !strings.Contains(result.Content, "https://ticketon.kz/cinema/event/x/session/2") {
		t.Fatalf("expected link in shown result, got %s", result.Content)
	}
}

func TestTicketonLoginSendsCodeThenVerifies(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{sendCodeChannels: []string{"whatsapp"}}
	a.SetTicketonBooking(fake)

	sent := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_login",
		Input: json.RawMessage(`{"phone":"+77011234567"}`)})
	if sent.IsError || fake.sendCodeCalls != 1 || fake.verifyCodeCalls != 0 {
		t.Fatalf("expected one SendCode call, got sent=%+v fake=%+v", sent, fake)
	}
	if strings.Contains(sent.Content, `"sent":true`) || !strings.Contains(sent.Content, `"sent_unconfirmed":true`) {
		t.Fatalf("code delivery must not be claimed as confirmed: %s", sent.Content)
	}
	if !strings.Contains(sent.Content, "whatsapp") {
		t.Fatalf("expected channels in response, got %s", sent.Content)
	}

	verified := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_login",
		Input: json.RawMessage(`{"phone":"+77011234567","code":"1234"}`)})
	if verified.IsError || fake.verifyCodeCalls != 1 || fake.verifyCodePhone != "+77011234567" || fake.verifyCodeCode != "1234" {
		t.Fatalf("expected one VerifyCode call with phone+code, got verified=%+v fake=%+v", verified, fake)
	}
}

func TestTicketonLoginNormalizesPhoneWithoutPlus(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{sendCodeChannels: []string{"whatsapp"}}
	a.SetTicketonBooking(fake)

	sent := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_login",
		Input: json.RawMessage(`{"phone":"77713061616"}`)})
	if sent.IsError || fake.sendCodeCalls != 1 {
		t.Fatalf("expected one SendCode call, got sent=%+v fake=%+v", sent, fake)
	}

	verified := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_login",
		Input: json.RawMessage(`{"phone":"77713061616","code":"1234"}`)})
	if verified.IsError || fake.verifyCodePhone != "+77713061616" {
		t.Fatalf("expected phone normalized to +7..., got verified=%+v fake=%+v", verified, fake)
	}
}

func TestTicketonReserveSeatDelegatesInput(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{reservation: TicketonReservation{PayLink: "https://customer.freedompay.kz/x", OrderID: "123"}}
	a.SetTicketonBooking(fake)
	a.ticketonSessions.update("tg:1", []ticketon.Movie{{EventID: 13156, Name: "Соңыра"}, {EventID: 1, Name: "x"}}, 13156, []ticketon.Session{{ID: 3186306, HallID: 847, VenueID: 587}})
	a.ticketonSessions.update("tg:1", nil, 1, []ticketon.Session{{ID: 2, HallID: 3, VenueID: 4}})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_reserve_seat", Input: json.RawMessage(`{
		"event_id":13156,"event_name":"Соңыра","session_id":3186306,"hall_id":847,"venue_id":587,
		"row":"3","place":"8","price_category":"student"
	}`)})
	if result.IsError {
		t.Fatalf("ticketon_reserve_seat = %+v", result)
	}
	if fake.reserveCalls != 1 || fake.reserveInput.Row != "3" || fake.reserveInput.Place != "8" || fake.reserveInput.PriceCategory != "student" {
		t.Fatalf("Reserve got %+v", fake.reserveInput)
	}
	if !strings.Contains(result.Content, "freedompay") {
		t.Fatalf("expected pay_link in result, got %s", result.Content)
	}
}

func TestTicketonReserveSeatReturnsNeedLogin(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{reservation: TicketonReservation{NeedLogin: true}}
	a.SetTicketonBooking(fake)
	a.ticketonSessions.update("tg:1", []ticketon.Movie{{EventID: 13156, Name: "Соңыра"}, {EventID: 1, Name: "x"}}, 13156, []ticketon.Session{{ID: 3186306, HallID: 847, VenueID: 587}})
	a.ticketonSessions.update("tg:1", nil, 1, []ticketon.Session{{ID: 2, HallID: 3, VenueID: 4}})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_reserve_seat", Input: json.RawMessage(`{
		"event_id":1,"event_name":"x","session_id":2,"hall_id":3,"venue_id":4,"row":"1","place":"1","price_category":"standard"
	}`)})
	if result.IsError || !strings.Contains(result.Content, "need_login") {
		t.Fatalf("expected need_login in result, got %+v", result)
	}
}

func TestTicketonToolsRejectedInGroup(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTicketonBooking(&fakeTicketonBooking{})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1", group: &group.Message{}}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_seats",
		Input: json.RawMessage(`{"event_id":1,"session_id":2,"hall_id":3,"venue_id":4}`)})
	if !result.IsError {
		t.Fatal("ticketon_seats must be rejected in a group chat")
	}
}

func TestTicketonToolsErrorWithoutSetTicketonBooking(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_seats",
		Input: json.RawMessage(`{"event_id":1,"session_id":2,"hall_id":3,"venue_id":4}`)})
	if !result.IsError {
		t.Fatal("ticketon_seats must error when ticketon booking was never configured")
	}
}

func TestTicketonSeatsRejectsMissingIDs(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetTicketonBooking(&fakeTicketonBooking{})
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_seats", Input: json.RawMessage(`{"event_id":0,"session_id":0,"hall_id":0,"venue_id":0}`)})
	if !result.IsError || !strings.Contains(result.Content, "ticketon_sessions") {
		t.Fatalf("expected recovery instructions for missing IDs, got %+v", result)
	}
}

func TestTicketonSessionsRejectsInventedIDsAndReturnsActualOptions(t *testing.T) {
	var cache ticketonCachedSessions
	cache.update("tg:1", []ticketon.Movie{{EventID: 13148, Name: "Скрудж"}}, 13148, []ticketon.Session{{ID: 12, HallID: 34, VenueID: 56}})
	err := cache.validate("tg:1", "Скрудж", 248014, 768920, 1471, 905)
	if err == nil || !strings.Contains(err.Error(), `"event_id":13148`) || !strings.Contains(err.Error(), `"id":12`) {
		t.Fatalf("expected real session in error, got %v", err)
	}
	if err := cache.validate("tg:1", "Скрудж", 13148, 12, 34, 56); err != nil {
		t.Fatalf("valid session: %v", err)
	}
	if err := cache.validate("tg:2", "Скрудж", 13148, 12, 34, 56); err == nil {
		t.Fatal("session data leaked across owners")
	}
}

func TestTicketonReserveRejectsInventedIDs(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeTicketonBooking{}
	a.SetTicketonBooking(fake)
	a.ticketonSessions.update("tg:1", []ticketon.Movie{{EventID: 13156, Name: "Фильм"}}, 13156, []ticketon.Session{{ID: 12, HallID: 34, VenueID: 56}})
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "ticketon_reserve_seat", Input: json.RawMessage(`{"event_id":938214,"event_name":"Фильм","session_id":721004,"hall_id":3102,"venue_id":1903,"row":"1","place":"1","price_category":"adult"}`)})
	if !result.IsError || fake.reserveCalls != 0 || !strings.Contains(result.Content, `13156`) {
		t.Fatalf("expected rejection with verified IDs, got %+v calls=%d", result, fake.reserveCalls)
	}
}
