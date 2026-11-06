package voice

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"time"
)

// stunMapped asks a STUN server (RFC 5389 binding request) which public
// address our UDP socket is seen from — that address goes into SIP Contact
// and SDP so the provider can reach us through the office NAT.
func stunMapped(conn *net.UDPConn, server string, timeout time.Duration) (*net.UDPAddr, error) {
	srv, err := net.ResolveUDPAddr("udp4", server)
	if err != nil {
		return nil, err
	}
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req[0:], 0x0001) // binding request
	binary.BigEndian.PutUint32(req[4:], 0x2112A442)
	_, _ = rand.Read(req[8:20])

	buf := make([]byte, 1500)
	deadline := time.Now().Add(timeout)
	defer conn.SetReadDeadline(time.Time{})
	for try := 0; try < 3 && time.Now().Before(deadline); try++ {
		if _, err := conn.WriteToUDP(req, srv); err != nil {
			return nil, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(timeout / 3))
		for {
			n, from, err := conn.ReadFromUDP(buf)
			if err != nil {
				break // timeout → retry
			}
			if !from.IP.Equal(srv.IP) || n < 20 || string(buf[8:20]) != string(req[8:20]) {
				continue
			}
			if a := parseStunAddr(buf[:n]); a != nil {
				return a, nil
			}
			return nil, errors.New("stun: no mapped address in response")
		}
	}
	return nil, errors.New("stun: no response from " + server)
}

func parseStunAddr(msg []byte) *net.UDPAddr {
	cookie := msg[4:8]
	attrs := msg[20:]
	var plain *net.UDPAddr
	for len(attrs) >= 4 {
		typ := binary.BigEndian.Uint16(attrs[0:])
		l := int(binary.BigEndian.Uint16(attrs[2:]))
		if len(attrs) < 4+l {
			break
		}
		v := attrs[4 : 4+l]
		if l >= 8 && v[1] == 0x01 { // IPv4
			port := binary.BigEndian.Uint16(v[2:])
			ip := net.IPv4(v[4], v[5], v[6], v[7])
			switch typ {
			case 0x0020: // XOR-MAPPED-ADDRESS
				port ^= 0x2112
				for i := range 4 {
					ip[12+i] ^= cookie[i]
				}
				return &net.UDPAddr{IP: ip, Port: int(port)}
			case 0x0001: // MAPPED-ADDRESS
				plain = &net.UDPAddr{IP: ip, Port: int(port)}
			}
		}
		attrs = attrs[4+((l+3)&^3):]
	}
	return plain
}
