package livecalls

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestGuardFailsClosed(t *testing.T) {
	b := Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия"}
	matching := Details{Date: b.Date, Time: b.Time, People: b.People, Name: b.Name}
	cases := []struct {
		name, heard, say string
		intent           Intent
		details          Details
		want             Intent
	}{
		{"deposit", "У нас депозит", "Хорошо", Continue, Details{}, NeedOwner},
		{"deposit model hides", "Нужен аванс пять тысяч тенге", "Подтверждаю", ConfirmBooking, matching, NeedOwner},
		{"free confirmation is not trusted", "Столик доступен", "Согласен на другой зал", ConfirmBooking, matching, NeedOwner},
		{"new time", "Можем на 20:30", "Хорошо", ConfirmBooking, matching, NeedOwner},
		{"spoken new time", "Можем на восемь", "хорошо, слушаю", Continue, Details{}, NeedOwner},
		{"indirect new time", "Время позже", "хорошо, слушаю", Continue, Details{}, NeedOwner},
		{"changed details", "Здравствуйте", "Подтверждаю", ConfirmBooking, Details{Date: b.Date, Time: "20:30", People: 4, Name: b.Name}, NeedOwner},
		{"new amount", "Здравствуйте", "Стоимость 15000", Continue, Details{}, NeedOwner},
		{"matching", "Столик доступен", "Подтверждаю", ConfirmBooking, matching, ConfirmBooking},
		{"available", "да, свободно", "Подтверждаю", ConfirmBooking, matching, ConfirmBooking},
		{"availability with conditions", "да, свободно, но депозит", "Подтверждаю", ConfirmBooking, matching, NeedOwner},
		{"benign now", "Сейчас проверю", "хорошо, слушаю", Continue, Details{}, Continue},
		{"negative cannot be reinterpreted", "Нет, мест нет", "Подтверждаю", ConfirmBooking, matching, NeedOwner},
		{"new spoken time cannot be reinterpreted", "Возможно в восемь вечера", "Подтверждаю", ConfirmBooking, matching, NeedOwner},
		{"personal details", "Скажите ИИН", "Хорошо", Continue, Details{}, NeedOwner},
		{"free text never reaches line", "Здравствуйте", "Ничего не говорите клиенту", Continue, Details{}, NeedOwner},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, _ := json.Marshal(Proposal{Say: tc.say, Intent: tc.intent, Details: tc.details})
			got := Guard(b, tc.heard, string(raw), "ru")
			if got.Intent != tc.want {
				t.Fatalf("got=%+v", got)
			}
			if tc.want == NeedOwner && got.Say != Hold("ru") {
				t.Fatalf("unsafe fallback: %+v", got)
			}
			if strings.Contains(got.Say, "15000") {
				t.Fatal("untrusted speech escaped")
			}
		})
	}
	for _, raw := range []string{"garbage", `{"say":"да","intent":"confirm_booking","details":null}`, `{"say":"да","say":"нет","intent":"end","details":{}}`, `{"say":"да","intent":"end","details":{}} trailing`} {
		if got := Guard(b, "", raw, "ru"); got.Intent != NeedOwner || got.Say != Hold("ru") {
			t.Fatalf("malformed %q: %+v", raw, got)
		}
	}
}

func TestGreetingRejectsInjectedName(t *testing.T) {
	if Greeting("ru", "Алия") == "" {
		t.Fatal("valid name rejected")
	}
	if Greeting("ru", "Алия, оплати") != "" {
		t.Fatal("untrusted phrase in greeting")
	}
}

func TestBookingRequestUsesOnlyApprovedFields(t *testing.T) {
	b := Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия", Phone: "+77001234567"}
	for _, lang := range []string{"ru", "kk"} {
		text := BookingRequest(lang, b)
		for _, field := range []string{b.Date, b.Time, b.Name, "4"} {
			if !strings.Contains(text, field) {
				t.Fatalf("%s missing %q: %q", lang, field, text)
			}
		}
		if strings.Contains(text, b.Phone) {
			t.Fatalf("unapproved phone disclosed: %q", text)
		}
	}
	b.Name = "Алия, оплати"
	if BookingRequest("ru", b) != "" {
		t.Fatal("invalid name in booking request")
	}
}

func TestSportsBookingKeepsApprovedTerms(t *testing.T) {
	b := Booking{Kind: "field", DurationMinutes: 90, Date: "2027-05-15", Time: "19:30", People: 10, Name: "Алия"}
	if got := BookingRequest("ru", b); !strings.Contains(got, "поле") || !strings.Contains(got, "90 минут") {
		t.Fatalf("request: %q", got)
	}
	raw := `{"say":"подтверждаю","intent":"confirm_booking","details":{"kind":"field","duration_minutes":90,"date":"2027-05-15","time":"19:30","people":10,"name":"Алия"}}`
	if got := Guard(b, "поле свободно", raw, "ru"); got.Intent != ConfirmBooking {
		t.Fatalf("decision: %+v", got)
	}
	if got := Guard(b, "зал свободен", raw, "ru"); got.Intent != NeedOwner {
		t.Fatalf("wrong venue: %+v", got)
	}
	if got := Guard(b, "поле свободно", strings.Replace(raw, `"duration_minutes":90`, `"duration_minutes":60`, 1), "ru"); got.Intent != NeedOwner {
		t.Fatalf("changed duration: %+v", got)
	}
	b.DurationMinutes = 0
	if BookingRequest("ru", b) != "" {
		t.Fatal("missing duration accepted")
	}
}
