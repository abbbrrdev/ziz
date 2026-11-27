package config

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

type listenerAddress struct {
	name     string
	port     uint64
	ips      []netip.Addr
	wildcard bool
	v4only   bool
}

func parseListener(name, address string) (listenerAddress, error) {
	result := listenerAddress{name: name}
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return result, fmt.Errorf("%s: неверный адрес: %w", name, err)
	}
	result.port, err = strconv.ParseUint(port, 10, 16)
	if err != nil {
		return result, fmt.Errorf("%s: неверный порт %q", name, port)
	}
	if host == "" {
		result.wildcard = true
		return result, nil
	}
	if strings.EqualFold(host, "localhost") {
		result.ips = []netip.Addr{netip.MustParseAddr("127.0.0.1"), netip.IPv6Loopback()}
		return result, nil
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return result, fmt.Errorf("%s: укажи IP-адрес или localhost", name)
	}
	ip = ip.Unmap()
	if ip.IsUnspecified() {
		result.wildcard = true
		result.v4only = ip.Is4()
	} else {
		result.ips = []netip.Addr{ip}
	}
	return result, nil
}

func validateListeners(c *Config) error {
	addresses := []struct{ name, addr string }{
		{"ZIZ_HTTP_ADDR", c.HTTPAddr}, {"ZIZ_DESKTOP_ADDR", c.DesktopAddr},
		{"ZIZ_PUBLIC_ADDR", c.PublicAddr}, {"ZIZ_TUNNEL_ADDR", c.TunnelAddr},
		{"ZIZ_HEALTH_ADDR", c.HealthAddr},
	}
	if c.IMessage {
		addresses = append(addresses, struct{ name, addr string }{"ZIZ_IMESSAGE_ADDR", c.IMessageAddr})
	}
	var listeners []listenerAddress
	for _, address := range addresses {
		if address.addr == "" && address.name == "ZIZ_DESKTOP_ADDR" {
			continue
		}
		listener, err := parseListener(address.name, address.addr)
		if err != nil {
			return err
		}
		if address.name == "ZIZ_HEALTH_ADDR" || address.name == "ZIZ_TUNNEL_ADDR" {
			host, _, _ := net.SplitHostPort(address.addr)
			ip, err := netip.ParseAddr(host)
			if err != nil || ip.Zone() != "" || !ip.Unmap().IsLoopback() {
				return fmt.Errorf("%s: разрешён только численный loopback IP-адрес", address.name)
			}
		}
		for _, previous := range listeners {
			if listener.port == 0 || listener.port != previous.port {
				continue
			}
			overlap := listener.wildcard && previous.wildcard
			if listener.wildcard {
				for _, ip := range previous.ips {
					overlap = overlap || !listener.v4only || ip.Is4()
				}
			}
			if previous.wildcard {
				for _, ip := range listener.ips {
					overlap = overlap || !previous.v4only || ip.Is4()
				}
			}
			for _, a := range listener.ips {
				for _, b := range previous.ips {
					overlap = overlap || a == b
				}
			}
			if overlap {
				return fmt.Errorf("%s и %s: адреса прослушивания пересекаются на порту %d", previous.name, listener.name, listener.port)
			}
		}
		listeners = append(listeners, listener)
	}
	return nil
}
