package group

import (
	"testing"
	"time"
)

var testTime = time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)

func TestItemBillClaimsAndSummary(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBill("tgg:1", "items", 4500, []BillItem{{Name: "пицца", Price: 3000}, {Name: "чай", Price: 1500}}, testTime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimBill(b.ID, "tg:1", "Аня", []int{0, 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimBill(b.ID, "tg:2", "Бек", []int{0}); err != nil {
		t.Fatal(err)
	}
	result, err := s.CloseBill(b.ID)
	if err != nil || len(result.Shares) != 2 || result.Shares[0].Total != 3000 || result.Shares[1].Total != 1500 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if got, ok := ParseBillClaim("Зиз, я 1, 3", 3); !ok || len(got) != 2 || got[1] != 2 {
		t.Fatalf("claim=%v ok=%v", got, ok)
	}
}

func TestEqualBill(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateBill("tgg:1", "equal", 5000, nil, testTime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SetBillPeople(b.ID, 4); err != nil {
		t.Fatal(err)
	}
	result, err := s.CloseBill(b.ID)
	if err != nil || result.People != 4 || result.Total != 5000 {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
