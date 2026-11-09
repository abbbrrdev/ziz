package browser

import (
	"net/url"
	"regexp"
	"strings"
)

type PaymentRisk struct {
	Blocked bool
	Reason  string
}

var (
	inputTag  = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	iframeTag = regexp.MustCompile(`(?is)<iframe\b[^>]*>`)
	attrValue = regexp.MustCompile(`(?is)(?:src|name|id|autocomplete|placeholder|title)\s*=\s*["']([^"']*)["']`)
	cardField = regexp.MustCompile(`(?i)(card.?number|cardnumber|cc.?number|cc-number|credit.?card|card.?num|\bcvc\b|\bcvv\b|security.?code|expiration.?date|expiry.?date)`)
	gateway   = regexp.MustCompile(`(?i)(cloudpayments|cloud\.kz|kaspi|halyk.?epay|epay\.halyk|stripe|checkout\.com|adyen|paypal|liqpay|freedom.?pay|robokassa|paybox|yookassa)`)
)

// DetectPayment checks the current URL and page markup before any CDP action.
func DetectPayment(rawURL, html string) PaymentRisk {
	if u, err := url.Parse(rawURL); err == nil {
		loc := strings.ToLower(u.Host + u.Path)
		if gateway.MatchString(loc) || regexp.MustCompile(`(?i)(^|[/_-])(payment|checkout|pay)([/_-]|$)`).MatchString(loc) {
			return PaymentRisk{true, "URL платежа или платёжного шлюза"}
		}
	}
	for _, tag := range inputTag.FindAllString(html, -1) {
		attrs := strings.ToLower(tag)
		if cardField.MatchString(attrs) {
			return PaymentRisk{true, "поле банковской карты"}
		}
		if strings.Contains(attrs, "autocomplete=") && (strings.Contains(attrs, "cc-") || strings.Contains(attrs, "cc_")) {
			return PaymentRisk{true, "поле банковской карты"}
		}
	}
	for _, tag := range iframeTag.FindAllString(html, -1) {
		for _, a := range attrValue.FindAllStringSubmatch(tag, -1) {
			if gateway.MatchString(a[1]) {
				return PaymentRisk{true, "iframe платёжного шлюза"}
			}
		}
	}
	return PaymentRisk{}
}
