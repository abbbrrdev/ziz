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
