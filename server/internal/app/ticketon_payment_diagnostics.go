package app

import (
	"errors"
	"net/url"
	"strings"

	"github.com/rauan/ziz/internal/browser"
)

// Log only a fixed classification, never the URL or query containing order data.
func (m *ticketonBookingManager) logPaymentBlock(err error) {
	var blocked *browser.PaymentBlockedError
	if !errors.As(err, &blocked) {
		return
	}
	kind := "other_or_unknown"
	if u, parseErr := url.Parse(blocked.Risk.PaymentURL); parseErr == nil {
		host := strings.ToLower(u.Hostname())
		if host == "ticketon.kz" && u.Path == "/checkout/new" {
			kind = "ticketon_checkout_new"
		} else if host != "" && host != "ticketon.kz" && !strings.HasSuffix(host, ".ticketon.kz") {
			kind = "external_host"
		}
	}
	m.a.log.Warn("ticketon payment block", "location", kind, "reason", blocked.Risk.Reason)
}
