package voice

import (
	"bytes"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// ---------- SIP messages (RFC 3261, just what an outgoing call needs) ----------

type sipMsg struct {
	// request
	Method, URI string
	// response
	Status int
	Reason string

	headers []header // in order; names canonical (long form)
	Body    []byte
}

type header struct{ name, value string }

var compact = map[string]string{
	"v": "Via", "f": "From", "t": "To", "i": "Call-ID", "m": "Contact",
	"l": "Content-Length", "c": "Content-Type", "k": "Supported",
}

func canonical(name string) string {
	name = strings.TrimSpace(name)
	if long, ok := compact[strings.ToLower(name)]; ok {
		return long
	}
	switch strings.ToLower(name) {
	case "call-id":
		return "Call-ID"
	case "cseq":
		return "CSeq"
	case "www-authenticate":
		return "WWW-Authenticate"
	}
	parts := strings.Split(strings.ToLower(name), "-")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}

func (m *sipMsg) Get(name string) string {
	name = canonical(name)
	for _, h := range m.headers {
		if h.name == name {
			return h.value
		}
	}
	return ""
}

func (m *sipMsg) All(name string) []string {
	name = canonical(name)
	var out []string
	for _, h := range m.headers {
		if h.name == name {
			out = append(out, h.value)
		}
	}
	return out
}

func (m *sipMsg) Add(name, value string) {
	m.headers = append(m.headers, header{canonical(name), value})
}

func (m *sipMsg) Set(name, value string) {
	name = canonical(name)
	for i, h := range m.headers {
		if h.name == name {
			m.headers[i].value = value
			return
		}
	}
	m.Add(name, value)
}

func (m *sipMsg) Del(name string) {
	name = canonical(name)
	out := m.headers[:0]
	for _, h := range m.headers {
		if h.name != name {
			out = append(out, h)
		}
	}
	m.headers = out
}

// CSeq returns the number and method of the CSeq header.
func (m *sipMsg) CSeq() (int, string) {
	f := strings.Fields(m.Get("CSeq"))
	if len(f) != 2 {
		return 0, ""
	}
	n, _ := strconv.Atoi(f[0])
	return n, strings.ToUpper(f[1])
}

func (m *sipMsg) IsRequest() bool { return m.Method != "" }

func (m *sipMsg) Bytes() []byte {
	var b bytes.Buffer
	if m.IsRequest() {
		fmt.Fprintf(&b, "%s %s SIP/2.0\r\n", m.Method, m.URI)
	} else {
		fmt.Fprintf(&b, "SIP/2.0 %d %s\r\n", m.Status, m.Reason)
	}
	for _, h := range m.headers {
		if h.name == "Content-Length" {
			continue
		}
		fmt.Fprintf(&b, "%s: %s\r\n", h.name, h.value)
	}
	fmt.Fprintf(&b, "Content-Length: %d\r\n\r\n", len(m.Body))
	b.Write(m.Body)
	return b.Bytes()
}

func parseSIP(data []byte) (*sipMsg, error) {
	head, body, _ := bytes.Cut(data, []byte("\r\n\r\n"))
	lines := strings.Split(string(head), "\r\n")
	if len(lines) == 0 || lines[0] == "" {
		return nil, fmt.Errorf("sip: empty message")
	}
	m := &sipMsg{}
	first := strings.SplitN(lines[0], " ", 3)
	if len(first) < 3 {
		return nil, fmt.Errorf("sip: bad start line %q", lines[0])
	}
	if strings.HasPrefix(first[0], "SIP/") {
		code, err := strconv.Atoi(first[1])
		if err != nil {
			return nil, fmt.Errorf("sip: bad status %q", lines[0])
		}
		m.Status, m.Reason = code, first[2]
	} else {
		m.Method, m.URI = strings.ToUpper(first[0]), first[1]
	}
	for _, line := range lines[1:] {
		if line == "" {
			continue
		}
		if (line[0] == ' ' || line[0] == '\t') && len(m.headers) > 0 { // folded header
			m.headers[len(m.headers)-1].value += " " + strings.TrimSpace(line)
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = canonical(name)
		value = strings.TrimSpace(value)
		// Via/Route/Record-Route/Contact may hold several comma-separated values in one line
		if name == "Via" || name == "Route" || name == "Record-Route" {
			for _, v := range splitComma(value) {
				m.headers = append(m.headers, header{name, v})
			}
			continue
		}
		m.headers = append(m.headers, header{name, value})
	}
	if n, err := strconv.Atoi(m.Get("Content-Length")); err == nil && n >= 0 && n <= len(body) {
		body = body[:n]
	}
	m.Body = body
	return m, nil
}

// splitComma splits on commas that are not inside <…> or "…".
func splitComma(s string) []string {
	var out []string
	depth, quoted, start := 0, false, 0
	for i, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case quoted:
		case r == '<':
			depth++
		case r == '>':
			depth--
		case r == ',' && depth == 0:
			out = append(out, strings.TrimSpace(s[start:i]))
			start = i + 1
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}

// tagOf returns the ;tag= parameter of a From/To header.
func tagOf(h string) string { return param(h, "tag") }

// param returns ;name=value from a header (outside <…>).
func param(h, name string) string {
	if i := strings.LastIndex(h, ">"); i >= 0 {
		h = h[i+1:]
	}
	for p := range strings.SplitSeq(h, ";") {
		k, v, _ := strings.Cut(strings.TrimSpace(p), "=")
		if strings.EqualFold(k, name) {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// uriOf extracts the URI from `"Name" <sip:x@y>;tag=…` or `sip:x@y;…`.
func uriOf(h string) string {
	if i := strings.Index(h, "<"); i >= 0 {
		if j := strings.Index(h[i:], ">"); j > 0 {
			return h[i+1 : i+j]
		}
	}
	u, _, _ := strings.Cut(strings.TrimSpace(h), ";")
	return u
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- digest auth (RFC 2617) ----------

type challenge struct {
	realm, nonce, opaque, algorithm, qop string
}

func parseChallenge(h string) (challenge, bool) {
	scheme, rest, _ := strings.Cut(strings.TrimSpace(h), " ")
	if !strings.EqualFold(scheme, "Digest") {
		return challenge{}, false
	}
	var c challenge
	for _, p := range splitComma(rest) {
		k, v, _ := strings.Cut(p, "=")
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "realm":
			c.realm = v
		case "nonce":
			c.nonce = v
		case "opaque":
			c.opaque = v
		case "algorithm":
			c.algorithm = v
		case "qop":
			for q := range strings.SplitSeq(v, ",") {
				if strings.TrimSpace(q) == "auth" {
					c.qop = "auth"
				}
			}
		}
	}
	return c, c.nonce != ""
}

func md5hex(s string) string {
	h := md5.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

// authorization builds the Authorization / Proxy-Authorization value.
func (c challenge) authorization(user, pass, method, uri, cnonce string, nc int) string {
	ha1 := md5hex(user + ":" + c.realm + ":" + pass)
	ha2 := md5hex(method + ":" + uri)
	ncs := fmt.Sprintf("%08x", nc)
	var resp string
	if c.qop == "auth" {
		resp = md5hex(ha1 + ":" + c.nonce + ":" + ncs + ":" + cnonce + ":auth:" + ha2)
	} else {
		resp = md5hex(ha1 + ":" + c.nonce + ":" + ha2)
	}
	v := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s", algorithm=MD5`,
		user, c.realm, c.nonce, uri, resp)
	if c.qop == "auth" {
		v += fmt.Sprintf(`, qop=auth, nc=%s, cnonce="%s"`, ncs, cnonce)
	}
	if c.opaque != "" {
		v += fmt.Sprintf(`, opaque="%s"`, c.opaque)
	}
	return v
}

// ---------- SDP ----------

func offerSDP(ip string, port int, sess string) []byte {
	return []byte(strings.Join([]string{
		"v=0",
		fmt.Sprintf("o=ziz %s %s IN IP4 %s", sess, sess, ip),
		"s=ziz",
		"c=IN IP4 " + ip,
		"t=0 0",
		fmt.Sprintf("m=audio %d RTP/AVP 0 8 101", port),
		"a=rtpmap:0 PCMU/8000",
		"a=rtpmap:8 PCMA/8000",
		"a=rtpmap:101 telephone-event/8000",
		"a=fmtp:101 0-16",
		"a=ptime:20",
		"a=sendrecv",
		"",
	}, "\r\n"))
}

// answerSDP returns the remote media address and the first audio codec
// payload type the other side picked (0 = PCMU, 8 = PCMA).
func answerSDP(body []byte) (ip string, port, pt int, err error) {
	pt = -1
	for _, line := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "c=IN IP4 "):
			ip = strings.TrimSpace(strings.TrimPrefix(line, "c=IN IP4 "))
		case strings.HasPrefix(line, "m=audio "):
			f := strings.Fields(line)
			if len(f) < 4 {
				return "", 0, 0, fmt.Errorf("sdp: bad m= line %q", line)
			}
			port, _ = strconv.Atoi(f[1])
			for _, p := range f[3:] {
				if n, e := strconv.Atoi(p); e == nil && (n == 0 || n == 8) {
					pt = n
					break
				}
			}
		}
	}
	if ip == "" || port == 0 {
		return "", 0, 0, fmt.Errorf("sdp: no audio address")
	}
	if pt < 0 {
		return "", 0, 0, fmt.Errorf("sdp: no G.711 codec in answer")
	}
	return ip, port, pt, nil
}
