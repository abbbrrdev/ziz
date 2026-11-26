package browser

import (
	"encoding/json"
	"net/url"
)

// TicketonOTPObservation contains no request body, phone, URL or response body.
type TicketonOTPObservation struct {
	Sequence uint64
	Status   int
}

func (s *Session) noteTicketonOTPResponse(params json.RawMessage) {
	var event struct {
		Response struct {
			URL    string `json:"url"`
			Status int    `json:"status"`
		} `json:"response"`
	}
	if json.Unmarshal(params, &event) != nil {
		return
	}
	u, err := url.Parse(event.Response.URL)
	if err != nil || u.Scheme != "https" || u.Hostname() != "api-gw.ticketon.kz" || u.Path != "/idp/v2/send-otp" {
		return
	}
	s.pageMu.Lock()
	s.ticketonOTP.Sequence++
	s.ticketonOTP.Status = event.Response.Status
	s.pageMu.Unlock()
}

func (s *Session) TicketonOTPObservation() TicketonOTPObservation {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return s.ticketonOTP
}
