package livecalls

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/places"
)

type CallRequest struct {
	Business      string  `json:"business"`
	BusinessPhone string  `json:"business_phone"`
	Booking       Booking `json:"booking"`
}

// Prepare verifies phone provenance and produces the exact JSON and complete
// text for a pending card. It never infers a recipient or booking detail.
func Prepare(e *Evidence, owner, humanText string, r CallRequest, now time.Time) (json.RawMessage, string, error) {
	r.Business = strings.TrimSpace(r.Business)
	phone := places.Phone(r.BusinessPhone)
	if strings.TrimSpace(owner) == "" || r.Business == "" || len([]rune(r.Business)) > 60 || phone == "" || r.Booking.Kind != "" || !validBooking(r.Booking) {
		return nil, "", errors.New("invalid call request")
	}
	if !(e != nil && e.FromPlaces(owner, r.Business, phone)) && !FromUser(humanText, r.Business, phone) {
		return nil, "", errors.New("business phone is not verified")
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return nil, "", errors.New("call timezone unavailable")
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", r.Booking.Date+" "+r.Booking.Time, loc)
	if err != nil || now.IsZero() || !start.After(now) {
		return nil, "", errors.New("booking time is invalid")
	}
	r.BusinessPhone = phone
	contact := "не передавать"
	if r.Booking.PhoneConsent {
		r.Booking.Phone = places.Phone(r.Booking.Phone)
		if r.Booking.Phone == "" {
			return nil, "", errors.New("approved phone is invalid")
		}
		contact = r.Booking.Phone + " — разрешаю передать"
	} else {
		r.Booking.Phone = ""
	}
	summary := fmt.Sprintf("Позвонить «%s», %s. Стол: %d, %s %s, имя %s. Телефон клиента: %s", r.Business, phone, r.Booking.People, r.Booking.Date, r.Booking.Time, r.Booking.Name, contact)
	if len([]rune(summary)) > 150 {
		return nil, "", errors.New("call confirmation is too long")
	}
	raw, err := json.Marshal(r)
	return raw, summary, err
}
