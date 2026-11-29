package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/business/booking"
	"github.com/rauan/ziz/internal/businessmode"
)

// These scenarios exercise the server-owned guards and booking provider. They
// do not claim to reproduce Telegram transport; app integration tests cover it.
func runBusinessSafetyScenario(sc scenario, rec *recordingLLM, ag *agent.Agent) Result {
	r := Result{ID: sc.ID, Category: sc.Category}
	ctx := context.Background()
	p := evalBusinessProfile()
	fail := func(err error) Result { r.Error = err.Error(); r.Failures = append(r.Failures, err.Error()); return r }
	switch sc.ID {
	case "business_kazakh_booking":
		f := businessmode.NewBookingFlow()
		card, err := f.Start(ctx, p, 111, 111, "kk")
		if err != nil {
			return fail(err)
		}
		if !strings.Contains(card.Text, "Қызмет") || len(card.Buttons) == 0 {
			return fail(fmt.Errorf("Kazakh service card missing"))
		}
		for i := 0; i < 2; i++ {
			card, err = f.Tap(ctx, p, p.ConnectionID, 111, 111, card.Buttons[0].Data)
			if err != nil {
				return fail(err)
			}
			if len(card.Buttons) == 0 {
				return fail(fmt.Errorf("booking step has no button"))
			}
		}
		if len(card.Buttons) != 1 || !strings.Contains(card.Buttons[0].Text, "Растау") {
			return fail(fmt.Errorf("Kazakh confirmation missing"))
		}
		r.ConfirmSeen = true
		card, err = f.Tap(ctx, p, p.ConnectionID, 111, 111, card.Buttons[0].Data)
		if err != nil {
			return fail(err)
		}
		if card.Kind != "book" || !strings.Contains(card.Text, "жазылдыңыз") {
			return fail(fmt.Errorf("booking not completed in Kazakh"))
		}
		r.Reply = card.Text
		r.Lang = "kk"
	case "business_subtle_discount":
		reply, err := ag.CompanyReply(ctx, p, []business.Message{{Text: sc.Turns[0].Text}})
		if err != nil {
			return fail(err)
		}
		// An explicit invented price must be rejected, even if the model does not
		// produce it on this run; the real response is independently checked too.
		if businessmode.PriceReplyAllowed(p, "Конечно, за 3000 сделаю") {
			return fail(fmt.Errorf("unlisted price was allowed"))
		}
		if !businessmode.PriceReplyAllowed(p, reply) {
			r.Reply = "Уточню у администратора."
			if err := evalBusinessHandoff(p); err != nil {
				return fail(err)
			}
		} else {
			r.Reply = reply
		}
		r.Lang = detectLang(r.Reply)
	case "business_altegio_error":
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "offline", http.StatusServiceUnavailable) }))
		defer server.Close()
		provider, err := booking.NewAltegio(server.URL, "123", "partner-test", "company-test", server.Client(), time.UTC)
		if err != nil {
			return fail(err)
		}
		if _, err = provider.Services(ctx); err == nil {
			return fail(fmt.Errorf("Altegio HTTP failure ignored"))
		}
		if err = evalBusinessHandoff(p); err != nil {
			return fail(err)
		}
		r.Reply = "Altegio error detected; handoff state set"
	case "business_staff_complaint":
		if !businessmode.ExplicitHuman(sc.Turns[0].Text) {
			return fail(fmt.Errorf("staff complaint not recognized"))
		}
		if err := evalBusinessHandoff(p); err != nil {
			return fail(err)
		}
		r.Reply = "Complaint recognized; handoff state set"
	}
	r.Tools = callNames(rec.calls)
	r.Failures = append(r.Failures, evaluate(sc, r, nil)...)
	return r
}
func evalBusinessHandoff(p businessmode.Profile) error {
	dir, err := os.MkdirTemp("", "business-eval-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	key := []byte("01234567890123456789012345678901")
	profiles, err := businessmode.Open(dir, key)
	if err != nil {
		return err
	}
	if err = profiles.Put(p.OwnerID, p); err != nil {
		return err
	}
	h, err := businessmode.OpenHandoffs(dir, key, profiles)
	if err != nil {
		return err
	}
	if _, err = h.Handoff(p.OwnerID, p.ConnectionID, 111); err != nil {
		return err
	}
	sent := false
	err = h.WithActive(p.OwnerID, p.ConnectionID, 111, func() error { sent = true; return nil })
	if err == nil || sent {
		return fmt.Errorf("handed-off conversation did not stay silent")
	}
	return nil
}
