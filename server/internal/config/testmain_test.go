package config

import (
	"os"
	"testing"
)

// TestMain sets a default ZIZ_SECRET_KEY for every test in this package:
// since задача 54 (docs/security-audit-2026-11.md №12) it's required
// unconditionally, and almost none of these tests are actually about that
// requirement — they'd otherwise all need their own t.Setenv just to reach
// the setting they're really testing. Tests that ARE about the key itself
// (TestLoadRequiresSecretKey, TestLoadGoogleMailRequiresPublicURLAndSecretKey)
// override it back to empty with their own t.Setenv first.
func TestMain(m *testing.M) {
	os.Setenv("ZIZ_SECRET_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=") // 32 zero bytes, base64
	os.Exit(m.Run())
}
