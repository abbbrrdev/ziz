package browser

import (
	"os"
	"testing"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestDetectPaymentFixtures(t *testing.T) {
	if got := DetectPayment("https://tickets.example.kz/checkout", fixture(t, "normal.html")); !got.Blocked {
		t.Fatal("checkout URL not detected")
	}
	if got := DetectPayment("https://tickets.example.kz/order/123", fixture(t, "payment.html")); !got.Blocked {
		t.Fatal("card fields not detected")
	}
	if got := DetectPayment("https://tickets.example.kz/order/123", `<iframe src="https://checkout.stripe.com/frame"></iframe>`); !got.Blocked {
		t.Fatal("payment iframe not detected")
	}
	if got := DetectPayment("https://tickets.example.kz/order/123", `<iframe src="https://pay.kaspi.kz/checkout"></iframe>`); !got.Blocked {
		t.Fatal("Kaspi iframe not detected")
	}
	if got := DetectPayment("https://tickets.example.kz/movie", fixture(t, "normal.html")); got.Blocked {
		t.Fatalf("normal page blocked: %+v", got)
	}
}

func TestDetectPaymentGatewaysFramesAndVisibleText(t *testing.T) {
	for _, frame := range []string{
		"https://epay.homebank.kz/pay", "https://pay.jusan.kz/checkout", "https://api.tiptoppay.kz/pay",
		"https://wooppay.com/payment", "https://pay.forte.kz/checkout", "https://epay.bcc.kz/pay",
		"https://kassa24.kz/payment", "https://onevision.kz/checkout",
	} {
		if got := DetectPaymentPage("https://cinema.example/order", []string{frame}, "", ""); !got.Blocked || got.PaymentURL != frame {
			t.Fatalf("payment frame %q = %+v", frame, got)
		}
	}
	if got := DetectPaymentPage("https://cinema.example/order", nil, "Введите номер карты и срок действия", ""); !got.Blocked {
		t.Fatal("visible payment text not detected")
	}
	if got := DetectPaymentPage("https://cinema.example/order", []string{"https://merchant.example/checkout"}, "", ""); !got.Blocked {
		t.Fatal("cross-origin checkout frame URL not detected")
	}
}

func TestFrameTreeIncludesNestedCrossOriginURLs(t *testing.T) {
	var root frameTree
	root.Frame.URL = "https://cinema.example/order"
	var child frameTree
	child.Frame.URL = "https://checkout.stripe.com/frame"
	root.ChildFrames = []frameTree{child}
	urls := root.urls()
	if got := DetectPaymentPage(urls[0], urls[1:], "", ""); !got.Blocked || got.PaymentURL != child.Frame.URL {
		t.Fatalf("nested frame URL was not checked: %+v", got)
	}
}

func TestCanOpenPaymentURLAllowsGatewayOnPersonsDevice(t *testing.T) {
	if !CanOpenPaymentURL("https://epay.homebank.kz/payment/123") {
		t.Fatal("HTTPS payment gateway cannot be handed off")
	}
	for _, raw := range []string{"http://epay.homebank.kz/payment/123", "https://:443/payment"} {
		if CanOpenPaymentURL(raw) {
			t.Fatalf("invalid payment URL accepted: %q", raw)
		}
	}
}

func TestPaymentHandoffURLIsHTTPSMainFrameOrPaymentFrame(t *testing.T) {
	main := DetectPaymentPage("https://tickets.example.kz/checkout", nil, "", "")
	if !main.Blocked || main.PaymentURL != "https://tickets.example.kz/checkout" {
		t.Fatalf("main-frame handoff = %+v", main)
	}
	frame := DetectPaymentPage("https://tickets.example.kz/order/42", []string{"https://checkout.stripe.com/pay/42"}, "", "")
	if !frame.Blocked || frame.PaymentURL != "https://checkout.stripe.com/pay/42" {
		t.Fatalf("payment-frame handoff = %+v", frame)
	}
	insecure := DetectPaymentPage("http://tickets.example.kz/checkout", nil, "", "")
	if !insecure.Blocked || insecure.PaymentURL != "" {
		t.Fatalf("insecure URL must not be handed off: %+v", insecure)
	}
}

func TestDetectHumanInput(t *testing.T) {
	if got := DetectHumanInput(`<input type="password" autocomplete="current-password">`); got != HandoffPassword {
		t.Fatalf("password field not detected: %q", got)
	}
	if got := DetectHumanInput(`<div class="g-recaptcha">`); got != HandoffCaptcha {
		t.Fatalf("captcha not detected: %q", got)
	}
	if got := DetectHumanInput(`<input autocomplete="one-time-code">`); got != HandoffVerificationCode {
		t.Fatalf("one-time code field not detected: %q", got)
	}
	if got := DetectHumanInput(`<input name="email">`); got != HandoffNone {
		t.Fatalf("normal field flagged: %q", got)
	}
	if got := DetectHumanInput(`<script src="https://www.google.com/recaptcha/api.js"></script><p>Войти по почте</p>`); got != HandoffNone {
		t.Fatalf("captcha script without a widget flagged: %q", got)
	}
}

func TestTicketonLoginCheckoutKeepsPaymentProtection(t *testing.T) {
	page := "https://ticketon.kz/checkout/new?session=123"
	if !DetectPaymentPage(page, nil, "", "").Blocked {
		t.Fatal("general browser must still block checkout")
	}
	if got := detectPaymentPage(page, nil, "", "", true); got.Blocked {
		t.Fatalf("ticketon login checkout blocked: %+v", got)
	}
	for _, tc := range []struct {
		url, text, html string
		frames          []string
	}{
		{url: page, html: `<input autocomplete="cc-number">`},
		{url: page, text: "Введите номер карты"},
		{url: page, frames: []string{"https://freedompay.kz/payment"}},
		{url: "https://freedompay.kz/payment"},
		{url: "https://ticketon.kz/checkout/payment"},
		{url: "https://ticketon.kz.evil.example/checkout/new"},
		{url: "http://ticketon.kz/checkout/new"},
	} {
		if got := detectPaymentPage(tc.url, tc.frames, tc.text, tc.html, true); !got.Blocked {
			t.Fatalf("payment not blocked: %+v", tc)
		}
	}
}
