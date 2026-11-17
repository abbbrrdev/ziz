package imessage

import "time"

const (
	DefaultRelayAlertAfter  = 5 * time.Minute
	DefaultRelayAlertRepeat = 2 * time.Hour
)

type RelayAlertKind string

const (
	RelayAlertOffline          RelayAlertKind = "offline"
	RelayAlertRecovered        RelayAlertKind = "recovered"
	RelayAlertChatDBAccessLost RelayAlertKind = "chat_db_access_lost"
)

// RelayAlert contains no chat content or recipient: it is safe to send to an
// operator and holds only transport timing and aggregate counts.
type RelayAlert struct {
	Kind  RelayAlertKind
	Since time.Time
	Queue int
	Sent  uint64
}

// RelayMonitor converts RelayHub snapshots into sparse episode alerts. It is
// deliberately clock-driven so the policy can be tested without sleeping.
type RelayMonitor struct {
	hub           *RelayHub
	after, repeat time.Duration
	offline       bool
	lastAlert     time.Time
	sentAtOffline uint64
	fdaActive     bool
}

func NewRelayMonitor(hub *RelayHub, after, repeat time.Duration) *RelayMonitor {
	if after <= 0 {
		after = DefaultRelayAlertAfter
	}
	if repeat <= 0 {
		repeat = DefaultRelayAlertRepeat
	}
	return &RelayMonitor{hub: hub, after: after, repeat: repeat}
}

// Check emits at most one offline/repeat event per call and one recovery per
// outage. A relay still polling with an FDA failure gets its own independent
// event, because outgoing messages can be healthy while incoming chat.db
// reads are not.
func (m *RelayMonitor) Check(now time.Time) []RelayAlert {
	if m == nil || m.hub == nil {
		return nil
	}
	status := m.hub.Status()
	alerts := []RelayAlert{}
	if status.RelayError == RelayErrorChatDBAccessDenied {
		if !m.fdaActive {
			alerts = append(alerts, RelayAlert{Kind: RelayAlertChatDBAccessLost})
			m.fdaActive = true
		}
	} else {
		m.fdaActive = false
	}

	last := status.LastPoll
	if last.IsZero() {
		last = status.Started
	}
	offline := !last.IsZero() && now.Sub(last) > m.after
	if !offline {
		if m.offline {
			sent := status.Delivered - m.sentAtOffline
			alerts = append(alerts, RelayAlert{Kind: RelayAlertRecovered, Sent: sent})
			m.offline = false
		}
		return alerts
	}
	if !m.offline {
		m.offline, m.lastAlert, m.sentAtOffline = true, now, status.Delivered
		return append(alerts, RelayAlert{Kind: RelayAlertOffline, Since: last, Queue: status.Queued})
	}
	if now.Sub(m.lastAlert) >= m.repeat {
		m.lastAlert = now
		alerts = append(alerts, RelayAlert{Kind: RelayAlertOffline, Since: last, Queue: status.Queued})
	}
	return alerts
}
