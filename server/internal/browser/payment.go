package browser

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

// RiskReason is a stable code for why a page was blocked — never a free
// string. internal/app/cloudbrowser.go (the only place this reaches a
// human directly) looks it up in internal/i18n to compose a sentence in
// the person's own language; before this type existed, the reason was a
// hardcoded Russian phrase baked straight into the final message.
type RiskReason string

const (
	ReasonNone          RiskReason = ""
	ReasonPaymentURL    RiskReason = "payment_url"
	ReasonPaymentIframe RiskReason = "payment_iframe"
	ReasonCardField     RiskReason = "card_field"
	ReasonCardText      RiskReason = "card_text"
	ReasonPayButton     RiskReason = "pay_button"
)

type PaymentRisk struct {
	Blocked    bool
	Reason     RiskReason
	PaymentURL string // HTTPS main-frame or payment-frame URL for the human handoff
}

var (
	inputTag          = regexp.MustCompile(`(?is)<input\b[^>]*>`)
	iframeTag         = regexp.MustCompile(`(?is)<iframe\b[^>]*>`)
	iframeSrc         = regexp.MustCompile(`(?is)\bsrc\s*=\s*["']([^"']*)["']`)
	cardField         = regexp.MustCompile(`(?i)(card.?number|cardnumber|cc.?number|cc-number|credit.?card|card.?num|\bcvc\b|\bcvv\b|security.?code|expiration.?date|expiry.?date)`)
	cardText          = regexp.MustCompile(`(?i)(номер\s+карты|\bcvv\s*/\s*cvc\b|\bcvv\b|\bcvc\b|срок\s+действия|данные\s+карты|card\s+number)`)
	gateway           = regexp.MustCompile(`(?i)(cloudpayments|cloud\.kz|kaspi|halyk.?epay|epay\.halyk|epay\.homebank\.kz|homebank|jusan|tiptoppay|wooppay|forte|bcc|kassa24|onevision|stripe|checkout\.com|adyen|paypal|liqpay|freedom.?pay|robokassa|paybox|yookassa)`)
	paymentPath       = regexp.MustCompile(`(?i)(^|[/_-])(payment|checkout|pay)([/_-]|$)`)
	irreversibleLabel = regexp.MustCompile(`(?i)(купить|оплатить|к оплате|подтвердить брон|подтвердить заказ|забронировать|записаться|оформить заказ|confirm booking|place order|book now|reserve now|submit order)`)
	ticketonPayLabel  = regexp.MustCompile(`(?i)(оплатить|подтвердить плат[её]ж|pay now|confirm payment|complete payment)`)
	passwordField     = regexp.MustCompile(`(?i)type\s*=\s*["']?password|current-password`)
	codeField         = regexp.MustCompile(`(?i)(one-time-code|verification.?code|\b(?:otp|sms)[_-]?(?:code|token)?\b|(?:код|code)[_-]?(?:подтверждения|verification))`)
	captchaField      = regexp.MustCompile(`(?i)(captcha|recaptcha|hcaptcha|cf-challenge)`)
	humanInputTag     = regexp.MustCompile(`(?is)<(?:input|textarea|iframe|div|section)\b[^>]*>`)
)

// DetectPayment checks a main-frame URL and markup. Session.PaymentRisk also
// supplies URLs from cross-origin frames and the rendered visible text.
func DetectPayment(rawURL, html string) PaymentRisk {
	return DetectPaymentPage(rawURL, nil, "", html)
}

func DetectPaymentPage(mainURL string, frameURLs []string, visibleText, html string) PaymentRisk {
	return detectPaymentPage(mainURL, frameURLs, visibleText, html, false)
}

func detectPaymentPage(mainURL string, frameURLs []string, visibleText, html string, ticketonLogin bool) PaymentRisk {
	u, _ := url.Parse(mainURL)
	allowURL := ticketonLogin && u != nil && u.Scheme == "https" && u.Host == "ticketon.kz" && u.Path == "/checkout/new" && u.User == nil
	if risk := paymentURLRisk(mainURL, ReasonPaymentURL); risk.Blocked && !allowURL {
		return risk
	}
	for _, frameURL := range frameURLs {
		if risk := paymentURLRisk(frameURL, ReasonPaymentIframe); risk.Blocked {
			return risk
		}
	}
	for _, tag := range inputTag.FindAllString(html, -1) {
		attrs := strings.ToLower(tag)
		if cardField.MatchString(attrs) || (strings.Contains(attrs, "autocomplete=") && (strings.Contains(attrs, "cc-") || strings.Contains(attrs, "cc_"))) {
			return paymentContentRisk(ReasonCardField, mainURL)
		}
	}
	if cardText.MatchString(visibleText) {
		return paymentContentRisk(ReasonCardText, mainURL)
	}
	base, _ := url.Parse(mainURL)
	for _, tag := range iframeTag.FindAllString(html, -1) {
		for _, a := range iframeSrc.FindAllStringSubmatch(tag, -1) {
			frameURL := a[1]
			if base != nil {
				if ref, err := url.Parse(frameURL); err == nil {
					frameURL = base.ResolveReference(ref).String()
				}
			}
			if risk := paymentURLRisk(frameURL, ReasonPaymentIframe); risk.Blocked {
				return risk
			}
		}
	}
	return PaymentRisk{}
}

func paymentURLRisk(rawURL string, reason RiskReason) PaymentRisk {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return PaymentRisk{}
	}
	loc := strings.ToLower(u.Host + u.Path)
	if gateway.MatchString(loc) || paymentPath.MatchString(strings.ToLower(u.Path)) {
		return PaymentRisk{Blocked: true, Reason: reason, PaymentURL: httpsPaymentURL(rawURL)}
	}
	return PaymentRisk{}
}

func paymentContentRisk(reason RiskReason, mainURL string) PaymentRisk {
	return PaymentRisk{Blocked: true, Reason: reason, PaymentURL: httpsPaymentURL(mainURL)}
}

func httpsPaymentURL(raw string) string {
	if CanOpenPaymentURL(raw) {
		return raw
	}
	return ""
}

// CanOpenPaymentURL deliberately allows payment gateways. The link leads to
// the person's own device, never to an action performed by Ziz.
func CanOpenPaymentURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && strings.EqualFold(u.Scheme, "https") && u.Hostname() != ""
}

// PaymentRisk asks CDP for every frame URL. Page.getFrameTree includes
// cross-origin children, unlike DOM iframe inspection. The page text comes
// from document.body.innerText so visual payment prompts cannot be hidden in
// attributes alone.
func (s *Session) PaymentRisk(ctx context.Context) (PaymentRisk, error) {
	return s.paymentRisk(ctx, false)
}

func (s *Session) paymentRisk(ctx context.Context, ticketonLogin bool) (PaymentRisk, error) {
	var out struct {
		FrameTree frameTree `json:"frameTree"`
	}
	b, err := s.call(ctx, "Page.getFrameTree", nil)
	if err != nil {
		return PaymentRisk{}, err
	}
	if err = json.Unmarshal(b, &out); err != nil {
		return PaymentRisk{}, err
	}
	if out.FrameTree.Frame.URL == "" {
		return PaymentRisk{}, errors.New("Page.getFrameTree returned no main frame")
	}
	urls := out.FrameTree.urls()
	mainURL := ""
	if len(urls) > 0 {
		mainURL = urls[0]
		urls = urls[1:]
	}
	html, err := s.HTML(ctx)
	if err != nil {
		return PaymentRisk{}, err
	}
	text, err := s.VisibleText(ctx)
	if err != nil {
		return PaymentRisk{}, err
	}
	return detectPaymentPage(mainURL, urls, text, html, ticketonLogin), nil
}

type frameTree struct {
	Frame struct {
		URL string `json:"url"`
	} `json:"frame"`
	ChildFrames []frameTree `json:"childFrames"`
}

func (t frameTree) urls() []string {
	urls := []string{t.Frame.URL}
	for _, child := range t.ChildFrames {
		urls = append(urls, child.urls()...)
	}
	return urls
}

// HandoffReason is RiskReason's counterpart for a reason to hand the
// browser to the person that isn't a payment page — also a stable code,
// not prose, for the same reason (see RiskReason).
type HandoffReason string

const (
	HandoffNone             HandoffReason = ""
	HandoffPassword         HandoffReason = "password"
	HandoffVerificationCode HandoffReason = "verification_code"
	HandoffCaptcha          HandoffReason = "captcha"
)

func DetectHumanInput(html string) HandoffReason {
	// Do not scan the entire document: many ordinary pages merely load a
	// reCAPTCHA script or contain copy about a future code step. Only a real
	// form/widget is a reason to hand the browser over to the person.
	for _, tag := range humanInputTag.FindAllString(html, -1) {
		attrs := strings.ToLower(tag)
		if passwordField.MatchString(attrs) {
			return HandoffPassword
		}
		if codeField.MatchString(attrs) {
			return HandoffVerificationCode
		}
		if captchaField.MatchString(attrs) {
			return HandoffCaptcha
		}
	}
	return HandoffNone
}
