package imessage

import (
	"context"
	"testing"
	"time"
)

func TestRelayMonitorOfflineWarnsOnceRepeatsThenRecovers(t *testing.T) {
	const token = "12345678901234567890123456789012"
	start := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	h := newTestRelay(token)
	now := start
	h.now = func() time.Time { return now }
	h.started = start
	if err := h.Send(context.Background(), "+77713061616", "очередь"); err != nil {
		t.Fatal(err)
	}
	m := NewRelayMonitor(h, 5*time.Minute, 2*time.Hour)
	if alerts := m.Check(start.Add(5*time.Minute + time.Second)); len(alerts) != 1 || alerts[0].Kind != RelayAlertOffline || alerts[0].Queue != 1 {
		t.Fatalf("first offline alerts = %#v", alerts)
	}
	if alerts := m.Check(start.Add(5*time.Minute + time.Hour)); len(alerts) != 0 {
		t.Fatalf("early repeat = %#v", alerts)
	}
	repeatAt := start.Add(5*time.Minute + time.Second + 2*time.Hour)
	if alerts := m.Check(repeatAt); len(alerts) != 1 || alerts[0].Kind != RelayAlertOffline {
		t.Fatalf("repeat alerts = %#v", alerts)
	}

	now = repeatAt.Add(time.Second)
	delivery := h.poll(context.Background(), pollRequest{})
	if delivery == nil {
		t.Fatal("relay did not receive queued delivery")
	}
	_ = h.poll(context.Background(), pollRequest{Ack: delivery.ID})
	if alerts := m.Check(now); len(alerts) != 1 || alerts[0].Kind != RelayAlertRecovered || alerts[0].Sent != 1 {
		t.Fatalf("recovery alerts = %#v", alerts)
	}
	if alerts := m.Check(now.Add(time.Minute)); len(alerts) != 0 {
		t.Fatalf("duplicate recovery = %#v", alerts)
	}
}

func TestRelayMonitorReportsFDAOnceAndOldRelayStaysCompatible(t *testing.T) {
	const token = "12345678901234567890123456789012"
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	h := newTestRelay(token)
	h.now = func() time.Time { return now }
	if err := h.Send(context.Background(), "+77713061616", "очередь"); err != nil {
		t.Fatal(err)
	}
	m := NewRelayMonitor(h, 5*time.Minute, 2*time.Hour)
	// The zero-value request is exactly what an older relay sends.
	if d := h.poll(context.Background(), pollRequest{}); d == nil || h.Status().RelayError != "" {
		t.Fatalf("old relay status = %#v", h.Status())
	}
	_ = h.poll(context.Background(), pollRequest{RelayError: RelayErrorChatDBAccessDenied})
	if alerts := m.Check(now); len(alerts) != 1 || alerts[0].Kind != RelayAlertChatDBAccessLost {
		t.Fatalf("FDA alert = %#v", alerts)
	}
	if alerts := m.Check(now.Add(time.Minute)); len(alerts) != 0 {
		t.Fatalf("duplicate FDA alert = %#v", alerts)
	}
	_ = h.poll(context.Background(), pollRequest{RelayError: "untrusted local path"})
	if h.Status().RelayError != "" {
		t.Fatalf("unexpected relay error accepted: %#v", h.Status())
	}
}

func TestRelayErrorCodeRecognizesOnlyChatDBPermissionFailure(t *testing.T) {
	if got := relayErrorCode(context.DeadlineExceeded); got != "" {
		t.Fatalf("timeout code = %q", got)
	}
	if got := relayErrorCode(testRelayError("sqlite3: chat.db: authorization denied")); got != RelayErrorChatDBAccessDenied {
		t.Fatalf("FDA code = %q", got)
	}
	// sqlite3 often returns only this fragment after access is revoked while
	// the relay is already running; this function is called only for Bridge
	// reads, not for state-file or transport errors.
	if got := relayErrorCode(testRelayError("sqlite3: authorization denied")); got != RelayErrorChatDBAccessDenied {
		t.Fatalf("short FDA code = %q", got)
	}
}

type testRelayError string

func (e testRelayError) Error() string { return string(e) }
