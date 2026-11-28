package livecalls

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type testTextModel struct {
	reqs []claude.Request
	text string
	err  error
}

func (m *testTextModel) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	m.reqs = append(m.reqs, r)
	if m.err != nil {
		return nil, m.err
	}
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: m.text}}}, nil
}
func TestProcessUsesTextAndNeverDisclosesUnapprovedPhone(t *testing.T) {
	b := Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия", Phone: "+77001234567"}
	m := &testTextModel{text: `{"say":"подтверждаю","intent":"confirm_booking","details":{"date":"2027-05-15","time":"19:30","people":4,"name":"Алия"}}`}
	got := Process(context.Background(), m, b, "Столик доступен", "ru")
	if got.Intent != ConfirmBooking || len(m.reqs) != 1 {
		t.Fatalf("decision=%+v requests=%d", got, len(m.reqs))
	}
	req, _ := json.Marshal(m.reqs[0])
	if strings.Contains(string(req), b.Phone) {
		t.Fatal("unapproved phone was sent to model")
	}
	before := len(m.reqs)
	if got = Process(context.Background(), m, b, "Назовите номер карты", "ru"); got.Intent != NeedOwner || len(m.reqs) != before {
		t.Fatal("sensitive input reached the model")
	}
	m.err = errors.New("offline")
	if got = Process(context.Background(), m, b, "Столик доступен", "ru"); got.Intent != NeedOwner || got.Say != Hold("ru") {
		t.Fatalf("error fallback=%+v", got)
	}
}
