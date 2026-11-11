package netguard

import (
	"context"
	"net/http"
	"net/netip"
	"testing"
)

func TestBlockedIPIncludesPrivateAndCGNAT(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "172.16.0.1", "192.168.1.1", "100.64.0.1", "169.254.1.1", "::1", "fd00::1"} {
		if !BlockedIP(netip.MustParseAddr(raw)) {
			t.Errorf("%s should be blocked", raw)
		}
	}
	if BlockedIP(netip.MustParseAddr("1.1.1.1")) {
		t.Fatal("public address was blocked")
	}
}

func TestValidateHTTPSURLRejectsPrivateLiteral(t *testing.T) {
	if err := ValidateHTTPSURL(context.Background(), "https://100.64.0.1/mcp"); err == nil {
		t.Fatal("CGNAT address was accepted")
	}
}

func TestRejectBlockedAtConnect(t *testing.T) {
	if err := rejectBlockedAtConnect("tcp", "100.64.0.1:443", nil); err == nil {
		t.Fatal("dial control accepted CGNAT")
	}
	if err := rejectBlockedAtConnect("tcp", "1.1.1.1:443", nil); err != nil {
		t.Fatalf("dial control rejected public address: %v", err)
	}
}

func TestRedirectRequiresHTTPS(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "http://example.test/next", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckRedirect(req, nil); err == nil {
		t.Fatal("HTTP redirect was accepted")
	}
}
