package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rauan/ziz/internal/calllog"
)

func TestLiveCallLogDeletionInvalidatesActiveCall(t *testing.T) {
	a := newMyDataTestApp(t)
	if _, err := os.Stat(filepath.Join(a.cfg.DataDir, "calllog")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("call log created before initialization: %v", err)
	}
	if err := a.initLiveCallLog(); err != nil {
		t.Fatal(err)
	}
	old, err := a.callLog.Begin("tg:one")
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.callLog.Begin("tg:two")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.callLog.AddCurrent(old, calllog.Entry{Text: "private"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.callLog.AddCurrent(other, calllog.Entry{Text: "other"}); err != nil {
		t.Fatal(err)
	}
	if _, err := newMyDataTestManager(a).Delete(context.Background(), "tg:one"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.callLog.AddCurrent(old, calllog.Entry{Text: "late"}); !errors.Is(err, calllog.ErrStaleTicket) {
		t.Fatalf("stale call: %v", err)
	}
	entries, err := a.callLog.List("tg:one")
	if err != nil || len(entries) != 0 {
		t.Fatalf("deleted entries: %v, %v", entries, err)
	}
	entries, err = a.callLog.List("tg:two")
	if err != nil || len(entries) != 1 {
		t.Fatalf("other entries: %v, %v", entries, err)
	}
}

func TestLiveCallLogRequiresEncryptionKey(t *testing.T) {
	a := newMyDataTestApp(t)
	a.cfg.SecretKey = nil
	if err := a.initLiveCallLog(); err == nil {
		t.Fatal("expected missing key error")
	}
	if a.callLog != nil {
		t.Fatal("store initialized without key")
	}
}
