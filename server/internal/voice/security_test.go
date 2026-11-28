package voice

import "testing"

func TestCallsFailClosedInTestMode(t *testing.T) {
	s := &Service{Direct: true, Mode: ModeTest, TestTo: "invalid", Acc: Account{User: "u", Password: "p"}}
	s.RT.Key = "key"
	if s.Enabled() == nil {
		t.Fatal("invalid test number accepted")
	}
	s.TestTo = "+77713061616"
	if err := s.Enabled(); err != nil {
		t.Fatal(err)
	}
	if got := s.holdTarget("+77011112233"); got != "+77713061616" {
		t.Fatalf("hold target = %q", got)
	}
	s.Mode = ModeOff
	if got := s.holdTarget("+77011112233"); got != "" {
		t.Fatalf("disabled hold target = %q", got)
	}
}
