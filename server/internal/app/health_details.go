package app

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rauan/ziz/internal/config"
)

type sessionDetails struct {
	Enabled     bool       `json:"enabled"`
	LastSuccess *time.Time `json:"last_success"`
	Connected   bool       `json:"connected"`
	LoggedOut   bool       `json:"logged_out"`
	LastEvent   *time.Time `json:"last_event"`
}
type backupDetails struct {
	LastRun string `json:"last_run"`
	Result  string `json:"result"`
}
type diskDetails struct {
	UsedPercent *float64 `json:"used_percent"`
}
type healthDetails struct {
	Telegram    sessionDetails `json:"telegram"`
	WhatsApp    sessionDetails `json:"whatsapp"`
	Backup      backupDetails  `json:"backup"`
	Disk        diskDetails    `json:"disk"`
	PlacesCount int            `json:"places_count"`
	TwoGIS      int            `json:"twogis_requests_month"` // metered 2GIS fallback, this calendar month
}

func nonzeroTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

func systemBackup(ctx context.Context) backupDetails {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "systemctl", "show", "ziz-backup.service", "--property=LoadState,Result,ExecMainExitTimestamp").Output()
	if err != nil {
		return backupDetails{Result: "unknown"}
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(output), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			fields[k] = v
		}
	}
	if fields["LoadState"] != "loaded" || fields["ExecMainExitTimestamp"] == "" {
		return backupDetails{Result: "unknown"}
	}
	return backupDetails{LastRun: fields["ExecMainExitTimestamp"], Result: fields["Result"]}
}
func diskUsage(path string) diskDetails {
	var stat syscall.Statfs_t
	if syscall.Statfs(path, &stat) != nil || stat.Blocks == 0 {
		return diskDetails{}
	}
	used := stat.Blocks - stat.Bfree
	available := used + stat.Bavail
	if available == 0 {
		return diskDetails{}
	}
	percent := float64(used) * 100 / float64(available)
	return diskDetails{UsedPercent: &percent}
}
func (a *app) details(r router) healthDetails {
	d := healthDetails{Telegram: sessionDetails{Enabled: a.cfg.Has(config.ChannelTelegram)}, WhatsApp: sessionDetails{Enabled: a.cfg.Has(config.ChannelWhatsApp)}, Backup: systemBackup(context.Background()), Disk: diskUsage(a.cfg.DataDir)}
	if a.placesIndex != nil {
		d.PlacesCount, _, _ = a.placesIndex.Count()
		if t, ok := a.placesIndex.(interface{ TwoGISRequestsMonth() int }); ok {
			d.TwoGIS = t.TwoGISRequestsMonth()
		}
	}
	if r.tg != nil {
		d.Telegram.LastSuccess = nonzeroTime(r.tg.LastSuccessfulPoll())
	}
	for _, p := range r.plugins {
		if p.Name() == config.ChannelWhatsApp {
			if h, ok := p.(interface {
				HealthStatus() (bool, bool, time.Time)
			}); ok {
				connected, loggedOut, last := h.HealthStatus()
				d.WhatsApp.Connected = connected
				d.WhatsApp.LoggedOut = loggedOut
				d.WhatsApp.LastEvent = nonzeroTime(last)
			}
		}
	}
	return d
}
func detailsHandler(snapshot func() healthDetails) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz/details" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(snapshot())
	})
}
func (a *app) startHealthDetails(ctx context.Context, r router, wg *sync.WaitGroup) error {
	ln, err := net.Listen("tcp", a.cfg.HealthAddr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: detailsHandler(func() healthDetails { return a.details(r) }), ReadHeaderTimeout: 5 * time.Second}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			a.log.Error("health details", "err", err)
		}
	}()
	context.AfterFunc(ctx, func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	})
	return nil
}
