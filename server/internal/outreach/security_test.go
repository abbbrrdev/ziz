package outreach

import (
	"context"
	"testing"
	"time"
)

func TestLiveThreadUsesCurrentTestTarget(t *testing.T) {
	dir := t.TempDir()
	f := &fakeSender{}
	live, err := Open(dir, f, ModeLive, "", time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	th, err := live.Start(context.Background(), "tg:1", "venue", "+77011112233", "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := live.Incoming("wa:77011112233@s.whatsapp.net", []string{"+77011112233"}, "reply"); !ok {
		t.Fatal("live reply not matched")
	}
	test, err := Open(dir, f, ModeTest, "+77713061616", time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := test.Reply(context.Background(), "tg:1", th.ID, "again"); err != nil {
		t.Fatal(err)
	}
	if got := f.out[len(f.out)-1].to; got != "wa:+77713061616" {
		t.Fatalf("reply went to %q", got)
	}
	if _, err := test.Start(context.Background(), "tg:1", "venue", "+77011112233", "", "again"); err != nil {
		t.Fatal(err)
	}
	if got := f.out[len(f.out)-1].to; got != "wa:+77713061616" {
		t.Fatalf("reused start went to %q", got)
	}
	if _, ok := test.Incoming("wa:77011112233@s.whatsapp.net", nil, "old live reply"); ok {
		t.Fatal("live reply accepted in test")
	}
	if _, ok := test.Incoming("wa:77713061616@s.whatsapp.net", nil, "test reply"); !ok {
		t.Fatal("test reply not matched")
	}
	test.Mode = ModeLive
	if _, err := test.Reply(context.Background(), "tg:1", th.ID, "live again"); err != nil {
		t.Fatal(err)
	}
	if got := f.out[len(f.out)-1].to; got != "wa:+77011112233" {
		t.Fatalf("test ReplyTo reused in live: %q", got)
	}
	test.Mode, test.TestTo = ModeTest, "invalid"
	if _, err := test.Reply(context.Background(), "tg:1", th.ID, "no"); err == nil {
		t.Fatal("invalid test number accepted")
	}
}
