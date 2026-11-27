package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// startTunnel binds only a loopback address, isolating Cloudflare header handling
// from the existing public listener. Local processes must still be trusted.
func (a *app) startTunnel(ctx context.Context, wg *sync.WaitGroup) error {
	host, _, err := net.SplitHostPort(a.cfg.TunnelAddr)
	if err != nil {
		return fmt.Errorf("ZIZ_TUNNEL_ADDR: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !ip.Unmap().IsLoopback() || ip.Zone() != "" {
		return fmt.Errorf("ZIZ_TUNNEL_ADDR must use a loopback IP")
	}
	listener, err := net.Listen("tcp", a.cfg.TunnelAddr)
	if err != nil {
		return fmt.Errorf("ZIZ_TUNNEL_ADDR: %w", err)
	}
	srv := &http.Server{Handler: a.web.TunnelHandler(), ReadHeaderTimeout: 5 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.log.Info("tunnel web listening", "addr", listener.Addr().String())
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			a.log.Error("tunnel web", "err", err)
		}
	}()
	context.AfterFunc(ctx, func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	})
	return nil
}
