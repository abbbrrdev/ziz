package gov

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestDueThirtySevenAndOneDayOnce(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	expires := time.Date(2027, 3, 12, 0, 0, 0, 0, time.UTC)
	doc, err := s.Add(Document{Owner: "tg:1", Kind: KindDriverLicense, ExpiresOn: expires})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		days, lead int
	}{
		{30, 30}, {7, 7}, {1, 1},
	} {
		now := expires.AddDate(0, 0, -tc.days)
		due := s.Due(now)
		if len(due) != 1 || due[0].Lead != tc.lead || due[0].Days != tc.days {
			t.Fatalf("%d days: due = %+v", tc.days, due)
		}
		if err := s.MarkReminded(doc.Owner, doc.Kind, doc.Plate, tc.lead, expires); err != nil {
			t.Fatal(err)
		}
		if repeated := s.Due(now); len(repeated) != 0 {
			t.Fatalf("%d-day reminder repeated: %+v", tc.days, repeated)
		}
	}
}

func TestStoreKeepsOnlyAllowedDocumentFields(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(Document{
		Owner: "tg:1", Kind: KindInsurance, ExpiresOn: time.Date(2027, 3, 12, 0, 0, 0, 0, time.UTC),
		Make: "Toyota", Model: "Camry", Plate: "123 ABC 01",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Add(Document{Owner: "tg:1", Kind: KindVehicle, Make: "ИИН 950101123456", Plate: "123ABC01"}); err == nil {
		t.Fatal("IIN in a field must be rejected")
	}
	b, err := os.ReadFile(dir + "/gov.json")
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	for _, forbidden := range []string{"950101123456", "document_number", "iin", "паспорт"} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(forbidden)) {
			t.Fatalf("gov.json contains forbidden value %q: %s", forbidden, text)
		}
	}
	docs := s.List("tg:1")
	if len(docs) != 1 || docs[0].Plate != "123ABC01" || docs[0].Make != "Toyota" {
		t.Fatalf("documents = %+v", docs)
	}
}

func TestRemoveAllOnlyAffectsItsOwner(t *testing.T) {
	s, err := Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"tg:1", "tg:2"} {
		if _, err := s.Add(Document{Owner: owner, Kind: KindPassport, ExpiresOn: time.Date(2027, 3, 12, 0, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
	if removed, err := s.RemoveAll("tg:1"); err != nil || removed != 1 {
		t.Fatalf("remove all = %d, %v", removed, err)
	}
	if got := s.List("tg:2"); len(got) != 1 {
		t.Fatalf("another owner's document was removed: %+v", got)
	}
}

func TestGuidesLoadInRussianAndKazakh(t *testing.T) {
	ru, err := GuideFor("ru", "replace_driver_license")
	if err != nil {
		t.Fatal(err)
	}
	kk, err := GuideFor("kk", "replace_driver_license")
	if err != nil {
		t.Fatal(err)
	}
	if ru.Title == kk.Title || len(ru.Steps) == 0 || len(kk.Bring) == 0 || !strings.HasPrefix(ru.URL, "https://") {
		t.Fatalf("ru=%+v kk=%+v", ru, kk)
	}
}

func TestRedactSensitiveKeepsExpiryDate(t *testing.T) {
	text := RedactSensitive("ИИН 950101123456, номер паспорта AB12345, права до 12.03.2027")
	if strings.Contains(text, "950101123456") || strings.Contains(text, "AB12345") || !strings.Contains(text, "12.03.2027") {
		t.Fatalf("redacted = %q", text)
	}
}
