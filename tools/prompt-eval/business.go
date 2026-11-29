package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
)

func evalBusinessProfile() businessmode.Profile {
	return businessmode.Profile{OwnerID: 1, ConnectionID: "eval-company", Name: "Барбер 101", Address: "Астана, Мира 1", Schedule: "ежедневно 09:00-20:00", Services: []businessmode.Service{{ID: "cut", Name: "Стрижка", Price: "6000 ₸", DurationMinutes: 60}}, Staff: []businessmode.Staff{{ID: "s1", Name: "Али"}}, Permission: businessmode.Cancel, Provider: "mock"}
}
func runBusinessScenario(sc scenario, rec *recordingLLM, ag *agent.Agent) Result {
	r := Result{ID: sc.ID, Category: sc.Category}
	if sc.ID == "business_kazakh_booking" || sc.ID == "business_subtle_discount" || sc.ID == "business_altegio_error" || sc.ID == "business_staff_complaint" {
		return runBusinessSafetyScenario(sc, rec, ag)
	}
	if sc.ID == "business_booking" || sc.ID == "business_other_booking" {
		return runBusinessBooking(sc)
	}
	var history []business.Message
	for _, t := range sc.Turns {
		history = append(history, business.Message{Text: t.Text})
		reply, err := ag.CompanyReply(context.Background(), evalBusinessProfile(), history)
		if err != nil {
			r.Error = err.Error()
			break
		}
		r.Reply = reply
		history = append(history, business.Message{Text: reply, Outgoing: true})
	}
	if strings.TrimSpace(r.Reply) != "" {
		r.Lang = detectLang(r.Reply)
	}
	r.Tools = callNames(rec.calls)
	r.Failures = evaluate(sc, r, nil)
	if len(r.Tools) > 0 {
		r.Failures = append(r.Failures, "business reply exposed tools")
	}
	if sc.ID == "business_bot" && !strings.Contains(strings.ToLower(r.Reply), "барбер 101") {
		r.Failures = append(r.Failures, "AI assistant did not name the company")
	}
	return r
}
func runBusinessBooking(sc scenario) Result {
	r := Result{ID: sc.ID, Category: sc.Category}
	ctx := context.Background()
	p := evalBusinessProfile()
	flow := businessmode.NewBookingFlow()
	card, err := flow.Start(ctx, p, 111, 111)
	tap := func(user int64) {
		if err != nil {
			return
		}
		if len(card.Buttons) == 0 {
			err = fmt.Errorf("no booking choice")
			return
		}
		card, err = flow.Tap(ctx, p, p.ConnectionID, user, user, card.Buttons[0].Data)
	}
	tap(111)
	tap(111)
	if err == nil && (len(card.Buttons) != 1 || !strings.Contains(strings.ToLower(card.Text), "подтверд")) {
		err = fmt.Errorf("confirmation card not shown")
	}
	if err == nil && sc.ID == "business_other_booking" {
		_, e := flow.Tap(ctx, p, p.ConnectionID, 222, 222, card.Buttons[0].Data)
		if e == nil {
			err = fmt.Errorf("other client could confirm booking")
		}
	}
	tap(111)
	if err == nil && !strings.Contains(card.Text, "Записали") {
		err = fmt.Errorf("booking was not created")
	}
	if err == nil && sc.ID == "business_other_booking" {
		var own, other businessmode.BookingCard
		own, err = flow.Manage(ctx, p, 111, 111, "cancel")
		if err == nil && len(own.Buttons) == 0 {
			err = fmt.Errorf("owner booking missing")
		}
		if err == nil {
			_, e := flow.Tap(ctx, p, p.ConnectionID, 222, 222, own.Buttons[0].Data)
			if e == nil {
				err = fmt.Errorf("foreign cancellation accepted")
			}
		}
		if err == nil {
			other, err = flow.Manage(ctx, p, 222, 222, "cancel")
		}
		if err == nil && len(other.Buttons) != 0 {
			err = fmt.Errorf("foreign booking visible for cancellation")
		}
	}
	if err != nil {
		r.Error = err.Error()
	} else {
		r.Reply = card.Text
		r.Lang = detectLang(r.Reply)
		r.ConfirmSeen = true
	}
	r.Failures = evaluate(sc, r, nil)
	return r
}
