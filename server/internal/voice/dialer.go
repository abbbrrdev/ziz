package voice

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strconv"
	"strings"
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

// ---------- a call ----------

type dialog struct {
	s         *sipConn
	callID    string
	from, to  string // From/To header values (with tags once established)
	target    string // remote Contact URI for in-dialog requests
	routes    []string
	cseq      int
	auth      string // last Authorization header name ("Authorization" | "Proxy-Authorization")
	challenge challenge
	nc        int
	sdp       []byte // our offer
	answer    []byte // remote SDP
}

// invite places a call to number (digits, international, no "+") and waits
// until it is answered, rejected, ringTimeout passes or ctx is cancelled.
// onRinging is called once on 180/183.
func (s *sipConn) invite(ctx context.Context, number string, sdp []byte, ringTimeout time.Duration, onRinging func()) (*dialog, error) {
	d := &dialog{
		s:      s,
		callID: randHex(12) + "@ziz",
		from:   fmt.Sprintf("<sip:%s@%s>;tag=%s", s.acc.User, s.acc.host(), randHex(6)),
		to:     fmt.Sprintf("<sip:%s@%s>", number, s.acc.host()),
		target: fmt.Sprintf("sip:%s@%s", number, s.acc.host()),
		sdp:    sdp,
	}
	ringCtx, cancel := context.WithTimeout(ctx, ringTimeout)
	defer cancel()

	req := d.request("INVITE", d.target)
	if err := s.send(req); err != nil {
		return nil, err
	}
	branch := param(req.Get("Via"), "branch")
	retransmit := time.NewTimer(s.t1)
	defer retransmit.Stop()
	interval := s.t1
	provisional, ringing, authTries, cancelled := false, false, 0, false

	for {
		select {
		case <-ringCtx.Done():
			if cancelled {
				return nil, &CallError{487, "Request Terminated"}
			}
			cancelled = true
			if provisional { // CANCEL only after a provisional response (RFC 3261 9.1)
				c := d.cancelFor(req)
				_ = s.send(c)
			} else {
				return nil, &CallError{408, "Request Timeout"}
			}
			// wait a little for 487 to ACK it properly
			var stop context.CancelFunc
			ringCtx, stop = context.WithTimeout(context.Background(), 4*time.Second)
			defer stop()
			continue
		case <-retransmit.C:
			if !provisional {
				_ = s.send(req)
				interval = min(interval*2, 4*time.Second)
				retransmit.Reset(interval)
			}
			continue
		case m, ok := <-s.in:
			if !ok {
				return nil, errors.New("sip: socket closed")
			}
			if m.IsRequest() {
				d.handleRequest(m)
				continue
			}
			if param(m.Get("Via"), "branch") != branch || m.Get("Call-ID") != d.callID {
				continue // a late answer to an earlier attempt
			}
			_, method := m.CSeq()
			if method == "CANCEL" {
				continue
			}
			if m.Status != 100 {
				s.log.Info("call: sip", "status", m.Status, "reason", m.Reason, "q850", m.Get("Reason"))
			}
			switch {
			case m.Status < 200:
				provisional = true
				if (m.Status == 180 || m.Status == 183) && !ringing {
					ringing = true
					if onRinging != nil {
						onRinging()
					}
				}
			case m.Status < 300:
				d.establish(m)
				_ = s.send(d.ack(m))
				if cancelled { // answered just as we gave up
					d.bye()
					return nil, &CallError{487, "Request Terminated"}
				}
				return d, nil
			case (m.Status == 401 || m.Status == 407) && authTries < 2 && !cancelled:
				_ = s.send(d.ackError(req, m))
				hdr, auth := "WWW-Authenticate", "Authorization"
				if m.Status == 407 {
					hdr, auth = "Proxy-Authenticate", "Proxy-Authorization"
				}
				ch, ok := parseChallenge(m.Get(hdr))
				if !ok {
					return nil, &CallError{m.Status, m.Reason}
				}
				authTries++
				d.auth, d.challenge = auth, ch
				req = d.request("INVITE", d.target)
				branch = param(req.Get("Via"), "branch")
				provisional, interval = false, s.t1
				retransmit.Reset(interval)
				if err := s.send(req); err != nil {
					return nil, err
				}
			default:
				_ = s.send(d.ackError(req, m))
				return nil, &CallError{m.Status, m.Reason}
			}
		}
	}
}

// request builds a new request in this dialog (fresh branch, next CSeq,
// credentials if the provider asked for them).
func (d *dialog) request(method, uri string) *sipMsg {
	d.cseq++
	m := &sipMsg{Method: method, URI: uri}
	m.Add("Via", d.s.via(randHex(8)))
	m.Add("Max-Forwards", "70")
	for _, r := range d.routes {
		m.Add("Route", r)
	}
	m.Add("From", d.from)
	m.Add("To", d.to)
	m.Add("Call-ID", d.callID)
	m.Add("CSeq", fmt.Sprintf("%d %s", d.cseq, method))
	m.Add("Contact", d.s.contact())
	m.Add("User-Agent", "Ziz")
	if d.auth != "" {
		d.nc++
		m.Add(d.auth, d.challenge.authorization(d.s.acc.User, d.s.acc.Password, method, uri, randHex(8), d.nc))
	}
	if method == "INVITE" {
		m.Add("Allow", "INVITE, ACK, BYE, CANCEL, OPTIONS")
		m.Add("Content-Type", "application/sdp")
		m.Body = d.sdp
	}
	return m
}

// ackError ACKs a final non-2xx response: same branch and CSeq number as the INVITE.
func (d *dialog) ackError(inv, resp *sipMsg) *sipMsg {
	n, _ := inv.CSeq()
	m := &sipMsg{Method: "ACK", URI: inv.URI}
	m.Add("Via", inv.Get("Via"))
	m.Add("Max-Forwards", "70")
	m.Add("From", inv.Get("From"))
	m.Add("To", resp.Get("To"))
	m.Add("Call-ID", d.callID)
	m.Add("CSeq", fmt.Sprintf("%d ACK", n))
	return m
}

func (d *dialog) cancelFor(inv *sipMsg) *sipMsg {
	n, _ := inv.CSeq()
	m := &sipMsg{Method: "CANCEL", URI: inv.URI}
	m.Add("Via", inv.Get("Via"))
	m.Add("Max-Forwards", "70")
	m.Add("From", inv.Get("From"))
	m.Add("To", inv.Get("To"))
	m.Add("Call-ID", d.callID)
	m.Add("CSeq", fmt.Sprintf("%d CANCEL", n))
	return m
}

func (d *dialog) establish(ok *sipMsg) {
	d.to = ok.Get("To")
	if c := ok.Get("Contact"); c != "" {
		d.target = uriOf(c)
	}
	rr := ok.All("Record-Route")
	d.routes = nil
	for i := len(rr) - 1; i >= 0; i-- { // UAC uses the route set in reverse
		d.routes = append(d.routes, rr[i])
	}
	d.answer = ok.Body
}

// ack confirms a 2xx: a new transaction, CSeq number of the INVITE.
func (d *dialog) ack(ok *sipMsg) *sipMsg {
	n, _ := ok.CSeq()
	m := &sipMsg{Method: "ACK", URI: d.target}
	m.Add("Via", d.s.via(randHex(8)))
	m.Add("Max-Forwards", "70")
	for _, r := range d.routes {
		m.Add("Route", r)
	}
	m.Add("From", d.from)
	m.Add("To", d.to)
	m.Add("Call-ID", d.callID)
	m.Add("CSeq", fmt.Sprintf("%d ACK", n))
	if d.auth != "" {
		m.Add(d.auth, d.challenge.authorization(d.s.acc.User, d.s.acc.Password, "ACK", d.target, randHex(8), d.nc+1))
	}
	return m
}

// handleRequest answers what the provider sends us during a call. It
// reports whether the call is over (BYE / CANCEL).
func (d *dialog) handleRequest(m *sipMsg) (ended bool) {
	switch m.Method {
	case "BYE", "CANCEL":
		d.s.respond(m, 200, "OK", nil)
		return m.Get("Call-ID") == d.callID
	case "INVITE": // re-INVITE (session refresh): keep the same media
		d.s.respond(m, 200, "OK", d.sdp)
	case "ACK":
	case "OPTIONS", "NOTIFY", "INFO", "UPDATE":
		d.s.respond(m, 200, "OK", nil)
	default:
		d.s.respond(m, 501, "Not Implemented", nil)
	}
	return false
}

// bye hangs up an established call and waits briefly for the answer.
func (d *dialog) bye() {
	req := d.request("BYE", d.target)
	_ = d.s.send(req)
	timeout := time.After(4 * time.Second)
	for tries := 0; ; {
		select {
		case <-timeout:
			return
		case m, ok := <-d.s.in:
			if !ok {
				return
			}
			if m.IsRequest() {
				d.handleRequest(m)
				continue
			}
			if _, method := m.CSeq(); method != "BYE" {
				if m.Status >= 200 && m.Status < 300 { // a retransmitted 200 to INVITE
					_ = d.s.send(d.ack(m))
				}
				continue
			}
			if (m.Status == 401 || m.Status == 407) && tries == 0 {
				tries++
				hdr, auth := "WWW-Authenticate", "Authorization"
				if m.Status == 407 {
					hdr, auth = "Proxy-Authenticate", "Proxy-Authorization"
				}
				if ch, ok := parseChallenge(m.Get(hdr)); ok {
					d.auth, d.challenge = auth, ch
					_ = d.s.send(d.request("BYE", d.target))
					continue
				}
			}
			if m.Status >= 200 {
				return
			}
		}
	}
}

// registrationDialog builds the (fake) dialog REGISTER requests are sent in
// — there's no real dialog for REGISTER, but reusing *dialog gives us
// request()'s CSeq/branch/auth bookkeeping for free, including across
// repeated calls to registerAttempt (periodic re-registration keeps the
// same dialog, so it only gets challenged once).
func registrationDialog(s *sipConn) *dialog {
	return &dialog{
		s:      s,
		callID: randHex(12) + "@ziz",
		from:   fmt.Sprintf("<sip:%s@%s>;tag=%s", s.acc.User, s.acc.host(), randHex(6)),
		to:     fmt.Sprintf("<sip:%s@%s>", s.acc.User, s.acc.host()),
	}
}

// registerAttempt sends one REGISTER with the given Expires (0 = unregister)
// and waits for success, answering one digest challenge if asked. d carries
// auth state across calls, so a long-lived registration that's re-sent
// periodically (see Service.Listen) only gets challenged the first time.
func registerAttempt(ctx context.Context, s *sipConn, d *dialog, expires int) error {
	uri := "sip:" + s.acc.host()
	for attempt := 0; attempt < 3; attempt++ {
		req := d.request("REGISTER", uri)
		req.Set("Expires", strconv.Itoa(expires))
		if err := s.send(req); err != nil {
			return err
		}
		branch := param(req.Get("Via"), "branch")
		timeout := time.After(5 * time.Second)
	wait:
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timeout:
				return errors.New("телефония не отвечает (нет связи с " + s.acc.addr() + " по UDP)")
			case m, ok := <-s.in:
				if !ok {
					return errors.New("sip: socket closed")
				}
				if m.IsRequest() || param(m.Get("Via"), "branch") != branch {
					continue
				}
				switch {
				case m.Status < 200:
					continue
				case m.Status < 300:
					return nil
				case m.Status == 401 || m.Status == 407:
					hdr, auth := "WWW-Authenticate", "Authorization"
					if m.Status == 407 {
						hdr, auth = "Proxy-Authenticate", "Proxy-Authorization"
					}
					ch, ok := parseChallenge(m.Get(hdr))
					if !ok || (d.auth != "" && !strings.EqualFold(param(m.Get(hdr), "stale"), "true") && attempt > 0) {
						return errors.New("неверный SIP-логин или пароль")
					}
					d.auth, d.challenge = auth, ch
					break wait
				default:
					return &CallError{m.Status, m.Reason}
				}
			}
		}
	}
	return errors.New("неверный SIP-логин или пароль")
}

// register checks the credentials (used by `ziz doctor`): REGISTER with a
// short expiry, then unregister.
func (s *sipConn) register(ctx context.Context) error {
	d := registrationDialog(s)
	if err := registerAttempt(ctx, s, d, 60); err != nil {
		return err
	}
	return registerAttempt(ctx, s, d, 0)
}
