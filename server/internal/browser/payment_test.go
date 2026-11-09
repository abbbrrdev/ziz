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

func TestDetectHumanInput(t *testing.T) {
	if got := DetectHumanInput(`<input type="password" autocomplete="current-password">`); got == "" {
		t.Fatal("password field not detected")
	}
	if got := DetectHumanInput(`<div class="g-recaptcha">`); got == "" {
		t.Fatal("captcha not detected")
	}
	if got := DetectHumanInput(`<input name="email">`); got != "" {
		t.Fatalf("normal field flagged: %q", got)
	}
}
