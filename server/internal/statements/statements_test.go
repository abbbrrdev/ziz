package statements

import (
	"bytes"
	"compress/zlib"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

func TestParsePDFStatementFormats(t *testing.T) {
	now := time.Date(2026, time.February, 15, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		pdf  []byte
		want string
	}{
		{
			name: "kaspi-like literal strings",
			pdf:  pdfWithStream([]byte("BT\n(01.01.2026 Netflix -3 990,00 KZT) Tj\n(01.02.2026 Netflix -3 990,00 KZT) Tj\n(02.01.2026 Kcell -2 000,00 KZT) Tj\n(02.02.2026 Kcell -2 100,00 KZT) Tj\nET"), false),
			want: "Netflix",
		},
		{
			name: "halyk-like flate table",
			pdf:  pdfWithStream([]byte("BT\n[(2026-01-10 | Spotify | -2,490.00 KZT)] TJ\n[(2026-02-10 | Spotify | -2,490.00 KZT)] TJ\nET"), true),
			want: "Spotify",
		},
		{
			name: "semicolon export",
			pdf:  pdfWithStream([]byte("BT\n(05/01/2026; Google One; -1 299,00 KZT) Tj\n(05/02/2026; Google One; -1 299,00 KZT) Tj\nET"), false),
			want: "Google One",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			analysis, err := ParsePDF(tc.pdf, now)
			if err != nil {
				t.Fatal(err)
			}
			if len(analysis.Subscriptions) == 0 || analysis.Subscriptions[0].Name != tc.want {
				t.Fatalf("subscriptions = %#v", analysis.Subscriptions)
			}
			if analysis.Subscriptions[0].Frequency != "monthly" || analysis.MonthlyTotal <= 0 {
				t.Fatalf("analysis = %#v", analysis)
			}
		})
	}
}

func TestParsePDFScannedStatementRefusesHonestly(t *testing.T) {
	_, err := ParsePDF([]byte("%PDF-1.4\n1 0 obj << /Subtype /Image >>\nstream\n\x00\x01\x02\x03\nendstream\n%%EOF"), time.Now())
	if !errors.Is(err, ErrNoText) {
		t.Fatalf("error = %v, want ErrNoText", err)
	}
}

func TestMaskSensitive(t *testing.T) {
	got := MaskSensitive("CARD 4400 4300 1234 5678, счёт 123456789012")
	if got != "CARD **** 5678, счёт **** 9012" {
		t.Fatalf("masked = %q", got)
	}
}

func TestParseFileRemovesStatementAfterParsing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "synthetic-statement.pdf")
	pdf := pdfWithStream([]byte("BT\n(01.01.2026 Netflix -3 990,00 KZT) Tj\n(01.02.2026 Netflix -3 990,00 KZT) Tj\nET"), false)
	if err := os.WriteFile(path, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseFile(path, time.Date(2026, 2, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("statement file remains after parsing: %v", err)
	}
}

func TestStoreContainsOnlyConsentedSummary(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "statements.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("store wrote before consent: %v", err)
	}
	if err := s.Remember("tg:1", []Subscription{{Name: "Netflix card 4400430012345678", Amount: 3990, Frequency: "monthly", Category: "Развлечения"}}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "statements.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "Netflix") {
		t.Fatal("stored summary contains plaintext")
	}
	plain, err := crypt.LoadBytes(filepath.Join(dir, "statements.json"), []byte("01234567890123456789012345678901"), "statements")
	if err != nil || strings.Contains(string(plain), "4400430012345678") || !strings.Contains(string(plain), "**** 5678") {
		t.Fatalf("unsafe stored summary: %v", err)
	}
}

func pdfWithStream(content []byte, flate bool) []byte {
	if flate {
		var zipped bytes.Buffer
		zw := zlib.NewWriter(&zipped)
		_, _ = zw.Write(content)
		_ = zw.Close()
		content = zipped.Bytes()
		return append([]byte("%PDF-1.4\n1 0 obj << /Length "+itoa(len(content))+" /Filter /FlateDecode >>\nstream\n"), append(content, []byte("\nendstream\nendobj\n%%EOF")...)...)
	}
	return append([]byte("%PDF-1.4\n1 0 obj << /Length "+itoa(len(content))+" >>\nstream\n"), append(content, []byte("\nendstream\nendobj\n%%EOF")...)...)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
