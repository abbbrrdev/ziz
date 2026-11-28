package voice

import (
	"context"
	"testing"
)

func TestDirectCallsFailClosedBeforeNetwork(t *testing.T) {
	s := New(Config{Mode: ModeTest, TestTo: "+77001234567", OpenAIKey: "test", Account: Account{User: "test", Password: "test"}}, nil)
	if _, err := s.Start(context.Background(), Request{CallMe: true, Phone: "+77001234567"}, func(Request, Result) {}); err == nil {
		t.Fatal("direct call allowed without flag")
	}
	if _, err := s.StartHold(context.Background(), HoldRequest{Phone: "+77001234567", MyPhone: "+77001234567"}, func(HoldRequest, HoldEvent) {}); err == nil {
		t.Fatal("direct hold allowed without flag")
	}
	if err := s.Listen(context.Background(), func(IncomingResult) {}); err == nil {
		t.Fatal("direct listener allowed without flag")
	}
	s.Direct = true
	if _, err := s.StartHold(context.Background(), HoldRequest{Phone: "+77001234567", MyPhone: "+77001234567"}, func(HoldRequest, HoldEvent) {}); err == nil {
		t.Fatal("unverified hold allowed in direct mode")
	}
	if _, err := s.Start(context.Background(), Request{Business: "кафе", Phone: "+77001234567", Purpose: "бронь"}, func(Request, Result) {}); err == nil {
		t.Fatal("business commitment allowed in direct mode")
	}
}
