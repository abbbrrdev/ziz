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
	inputTag          = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	iframeTag         = regexp.MustCompile(`(?is)<iframe\b[^>]*>`)
	attrValue         = regexp.MustCompile(`(?is)(?:src|name|id|autocomplete|placeholder|title)\s*=\s*["']([^"']*)["']`)
	cardField         = regexp.MustCompile(`(?i)(card.?number|cardnumber|cc.?number|cc-number|credit.?card|card.?num|\bcvc\b|\bcvv\b|security.?code|expiration.?date|expiry.?date)`)
	gateway           = regexp.MustCompile(`(?i)(cloudpayments|cloud\.kz|kaspi|halyk.?epay|epay\.halyk|stripe|checkout\.com|adyen|paypal|liqpay|freedom.?pay|robokassa|paybox|yookassa)`)
	irreversibleLabel = regexp.MustCompile(`(?i)(купить|оплатить|к оплате|подтвердить брон|подтвердить заказ|забронировать|записаться|оформить заказ|confirm booking|place order|book now|reserve now|submit order)`)
	humanInput        = regexp.MustCompile(`(?i)(captcha|recaptcha|hcaptcha|cf-challenge|one-time-code|verification code|sms.{0,20}код|код.{0,20}sms|одноразов.{0,15}код)`)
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

func CanOpenPaymentURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return false
	}
	return !gateway.MatchString(strings.ToLower(u.Host))
}

func DetectHumanInput(html string) string {
	low := strings.ToLower(html)
	if humanInput.MatchString(low) {
		return "нужно пройти CAPTCHA или ввести код подтверждения"
	}
	for _, tag := range inputTag.FindAllString(html, -1) {
		attrs := strings.ToLower(tag)
		if regexp.MustCompile(`(?i)type\s*=\s*["']?password`).MatchString(attrs) || strings.Contains(attrs, "current-password") {
			return "нужно войти в аккаунт"
		}
		if strings.Contains(attrs, "one-time-code") {
			return "нужно ввести код подтверждения"
		}
	}
	return ""
}
