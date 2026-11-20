package voice

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"time"
)

// Account is a SIP account at the telephony provider (Zadarma PBX extension).
type Account struct {
	Server   string // host or host:port, e.g. pbx.zadarma.com
	User     string // e.g. 560107-100
	Password string
	STUN     string // host:port; empty = use the local address as is
}

func (a Account) host() string {
	h, _, err := net.SplitHostPort(a.Server)
	if err != nil {
		return a.Server
	}
	return h
}

func (a Account) addr() string {
	if _, _, err := net.SplitHostPort(a.Server); err == nil {
		return a.Server
	}
	return net.JoinHostPort(a.Server, "5060")
}

// CallError is a call that ended before being answered.
type CallError struct {
	Status int
	Reason string
}

func (e *CallError) Error() string { return fmt.Sprintf("sip %d %s", e.Status, e.Reason) }

// Busy / no answer / rejected etc., in words for the person.
func (e *CallError) Human() string {
	switch {
	case e.Status == 486 || e.Status == 600:
		return "занято"
	case e.Status == 480 || e.Status == 408 || e.Status == 487:
		return "не берут трубку"
	case e.Status == 603:
		return "сбросили звонок"
	case e.Status == 404 || e.Status == 484:
		return "номер не существует"
	case e.Status == 401 || e.Status == 403 || e.Status == 407:
		return "телефония не пустила звонок (логин/пароль SIP или нет денег на балансе)"
	default:
		return fmt.Sprintf("не дозвонился (%d %s)", e.Status, e.Reason)
	}
}

// sipConn is one UDP socket talking to the provider.
type sipConn struct {
	acc    Account
	conn   *net.UDPConn
	server *net.UDPAddr
	pub    *net.UDPAddr // our address as the provider sees it
	in     chan *sipMsg
	log    *slog.Logger
	t1     time.Duration // retransmit base, 500ms
}

func openSIP(ctx context.Context, acc Account, log *slog.Logger) (*sipConn, error) {
	server, err := net.ResolveUDPAddr("udp4", acc.addr())
	if err != nil {
		return nil, fmt.Errorf("sip: resolve %s: %w", acc.addr(), err)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	s := &sipConn{acc: acc, conn: conn, server: server, in: make(chan *sipMsg, 32), log: log, t1: 500 * time.Millisecond}
	s.pub = publicAddr(conn, acc.STUN, server, log)
	go s.read()
	context.AfterFunc(ctx, func() { conn.Close() })
	return s, nil
}

// publicAddr finds the address to advertise: STUN if possible, else the
// local address of the interface that routes to the provider.
func publicAddr(conn *net.UDPConn, stun string, toward *net.UDPAddr, log *slog.Logger) *net.UDPAddr {
	if stun != "" {
		if a, err := stunMapped(conn, stun, 3*time.Second); err == nil {
			return a
		} else {
			log.Warn("stun failed, using local address", "err", err)
		}
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if c, err := net.DialUDP("udp4", nil, toward); err == nil {
		ip := c.LocalAddr().(*net.UDPAddr).IP
		c.Close()
		return &net.UDPAddr{IP: ip, Port: port}
	}
	return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
}

func (s *sipConn) read() {
	defer close(s.in)
	buf := make([]byte, 65535)
	for {
		n, _, err := s.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		if n < 12 || buf[0] == 0 || buf[0] == 1 { // keep-alives, stray STUN
			continue
		}
		m, err := parseSIP(append([]byte(nil), buf[:n]...))
		if err != nil {
			s.log.Debug("sip: unparsable packet", "err", err)
			continue
		}
		s.log.Debug("sip <-", "first", firstLine(m), "cseq", m.Get("CSeq"))
		s.in <- m
	}
}

func firstLine(m *sipMsg) string {
	if m.IsRequest() {
		return m.Method + " " + m.URI
	}
	return strconv.Itoa(m.Status) + " " + m.Reason
}

func (s *sipConn) send(m *sipMsg) error {
	s.log.Debug("sip ->", "first", firstLine(m), "cseq", m.Get("CSeq"))
	_, err := s.conn.WriteToUDP(m.Bytes(), s.server)
	return err
}

func (s *sipConn) close() { s.conn.Close() }

func (s *sipConn) via(branch string) string {
	return fmt.Sprintf("SIP/2.0/UDP %s;branch=z9hG4bK%s;rport", s.pub, branch)
}

func (s *sipConn) contact() string {
	return fmt.Sprintf("<sip:%s@%s>", s.acc.User, s.pub)
}

// respond answers a request from the provider (BYE, OPTIONS, re-INVITE…).
func (s *sipConn) respond(req *sipMsg, status int, reason string, body []byte) {
	r := &sipMsg{Status: status, Reason: reason}
	for _, v := range req.All("Via") {
		r.Add("Via", v)
	}
	for _, name := range []string{"Record-Route", "From", "To", "Call-ID", "CSeq"} {
		for _, v := range req.All(name) {
			r.Add(name, v)
		}
	}
	if body != nil {
		r.Add("Contact", s.contact())
		r.Add("Content-Type", "application/sdp")
		r.Body = body
	}
	_ = s.send(r)
}
