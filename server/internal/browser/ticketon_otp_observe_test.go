package browser

import (
	"encoding/json"
	"testing"
)

func TestTicketonOTPResponseObservation(t *testing.T) {
	s := &Session{}
	for _, raw := range []string{
		`{"response":{"url":"https://other.example/idp/v2/send-otp","status":200}}`,
		`{"response":{"url":"https://api-gw.ticketon.kz/idp/v2/auth/login-otp","status":200}}`,
	} {
		s.noteTicketonOTPResponse(json.RawMessage(raw))
	}
	if got := s.TicketonOTPObservation(); got.Sequence != 0 {
		t.Fatalf("unexpected observation: %+v", got)
	}
	s.noteTicketonOTPResponse(json.RawMessage(`{"response":{"url":"https://api-gw.ticketon.kz/idp/v2/send-otp?private=value","status":401}}`))
	if got := s.TicketonOTPObservation(); got.Sequence != 1 || got.Status != 401 {
		t.Fatalf("observation: %+v", got)
	}
}
