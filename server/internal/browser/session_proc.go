package browser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

func normalUserAgent(reported string) string {
	candidate := strings.ReplaceAll(reported, "HeadlessChrome", "Chrome")
	if candidate == "" || strings.Contains(candidate, "HeadlessChrome") {
		return fallbackChromeUserAgent
	}
	return candidate
}

// browserHome gives Chromium a directory owned by the service's data tree,
// never the systemd account's unwritable HOME.
func browserHome(baseDir string) (string, error) {
	home := filepath.Join(baseDir, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		return "", fmt.Errorf("browser: create Chrome home: %w", err)
	}
	if err := os.Chmod(home, 0700); err != nil {
		return "", fmt.Errorf("browser: secure Chrome home: %w", err)
	}
	return home, nil
}

// chromiumBinary bypasses the google-chrome wrapper when the real executable
// is installed, so its setup logic cannot touch the service account's HOME.
func chromiumBinary(fallback string) string {
	if _, err := os.Stat(directChromeBinary); err == nil {
		return directChromeBinary
	}
	return fallback
}

func chromiumEnv(home string) []string {
	overrides := map[string]string{
		"HOME":            home,
		"XDG_CONFIG_HOME": home,
		"XDG_CACHE_HOME":  home,
		"XDG_DATA_HOME":   home,
	}
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, value := range os.Environ() {
		name, _, _ := strings.Cut(value, "=")
		if _, overridden := overrides[name]; !overridden {
			env = append(env, value)
		}
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		env = append(env, name+"="+overrides[name])
	}
	return env
}

type stderrTail struct {
	mu   sync.Mutex
	data []byte
}

func (t *stderrTail) Write(p []byte) (int, error) {
	n := len(p)
	t.mu.Lock()
	t.data = append(t.data, p...)
	if len(t.data) > maxChromeStderr {
		t.data = append([]byte(nil), t.data[len(t.data)-maxChromeStderr:]...)
	}
	t.mu.Unlock()
	return n, nil
}

func (t *stderrTail) String() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	data := append([]byte(nil), t.data...)
	t.mu.Unlock()
	var lines []string
	for _, line := range strings.Split(string(bytes.TrimSpace(data)), "\n") {
		line = strings.TrimSpace(line)
		low := strings.ToLower(line)
		if line == "" || strings.Contains(low, "dbus") || strings.Contains(low, "failed to connect to the bus") {
			continue
		}
		lines = append(lines, line)
	}
	if len(lines) > chromeStderrLines {
		lines = lines[len(lines)-chromeStderrLines:]
	}
	return strings.Join(lines, "\n")
}

func (s *Session) waitProcess() {
	err := s.cmd.Wait()
	s.processMu.Lock()
	s.processErr = err
	s.processMu.Unlock()
	close(s.processDone)
}

func (s *Session) processExitError() error {
	s.processMu.Lock()
	err := s.processErr
	s.processMu.Unlock()
	code := -1
	if s.cmd != nil && s.cmd.ProcessState != nil {
		code = s.cmd.ProcessState.ExitCode()
	}
	message := "browser: Chrome завершился до запуска DevTools"
	if code >= 0 {
		message += fmt.Sprintf(" (код %d)", code)
	}
	if stderr := s.stderr.String(); stderr != "" {
		message += ": " + stderr
	}
	if err != nil && code < 0 {
		message += ": " + err.Error()
	}
	return errors.New(message)
}

func (s *Session) waitTarget(ctx context.Context) (string, error) {
	select {
	case <-s.processDone:
		return "", s.processExitError()
	default:
	}
	if s.cmd == nil {
		return "", errors.New("browser: Chrome process not started")
	}
	base := "http://127.0.0.1"
	portFile := filepath.Join(filepath.Dir(s.cmd.Args[0]), "DevToolsActivePort")
	// Chromium writes the port inside user-data-dir; the path is its last argument.
	for _, a := range s.cmd.Args {
		if strings.HasPrefix(a, "--user-data-dir=") {
			portFile = filepath.Join(strings.TrimPrefix(a, "--user-data-dir="), "DevToolsActivePort")
		}
	}
	client := &http.Client{Timeout: time.Second}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-s.processDone:
			return "", s.processExitError()
		default:
		}
		b, err := os.ReadFile(portFile)
		if err == nil {
			port, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]))
			if port > 0 {
				endpoint := base + ":" + strconv.Itoa(port)
				resp, e := client.Get(endpoint + "/json/list")
				if e == nil {
					var targets []struct {
						Type         string `json:"type"`
						WebSocketURL string `json:"webSocketDebuggerUrl"`
					}
					e = json.NewDecoder(resp.Body).Decode(&targets)
					resp.Body.Close()
					if e == nil {
						for _, t := range targets {
							if t.Type == "page" && t.WebSocketURL != "" {
								return t.WebSocketURL, nil
							}
						}
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("browser: таймаут ожидания DevTools Chrome: %w", ctx.Err())
		case <-s.processDone:
			return "", s.processExitError()
		case <-ticker.C:
		}
	}
}

func (s *Session) readLoop() {
	for {
		b, err := s.ws.ReadMessage()
		if err != nil {
			return
		}
		var m struct {
			ID     int64  `json:"id"`
			Method string `json:"method"`
			Params struct {
				RequestID string `json:"requestId"`
				Request   struct {
					URL     string            `json:"url"`
					Headers map[string]string `json:"headers"`
				} `json:"request"`
			} `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		if m.ID == 0 {
			if m.Method == "Network.responseReceived" {
				var event struct {
					Params json.RawMessage `json:"params"`
				}
				if json.Unmarshal(b, &event) == nil {
					s.noteTicketonOTPResponse(event.Params)
				}
			}
			s.noteCDPEvent(m.Method, m.Params.RequestID, m.Params.Request.URL, m.Params.Request.Headers)
			continue
		}
		s.mu.Lock()
		ch := s.pending[m.ID]
		delete(s.pending, m.ID)
		s.mu.Unlock()
		if ch != nil {
			ch <- cdpResponse{m.Result, m.Error}
		}
	}
}

func (s *Session) noteCDPEvent(method, requestID, reqURL string, headers map[string]string) {
	if method == "Network.requestWillBeSent" && reqURL != "" {
		if auth, ok := headerValue(headers, "Authorization"); ok {
			if host := hostOf(reqURL); host != "" {
				s.pageMu.Lock()
				if s.capturedAuthByHost == nil {
					s.capturedAuthByHost = map[string]string{}
				}
				s.capturedAuthByHost[host] = auth
				s.pageMu.Unlock()
			}
		}
	}
	if method != "Page.loadEventFired" && method != "Network.requestWillBeSent" && method != "Network.loadingFinished" && method != "Network.loadingFailed" {
		return
	}
	s.pageMu.Lock()
	now := time.Now()
	s.lastNetwork = now
	s.networkSeen++
	switch method {
	case "Page.loadEventFired":
		s.loadEvents++
	case "Network.requestWillBeSent":
		if requestID != "" {
			if s.activeNet == nil {
				s.activeNet = map[string]struct{}{}
			}
			s.activeNet[requestID] = struct{}{}
		}
	case "Network.loadingFinished", "Network.loadingFailed":
		delete(s.activeNet, requestID)
	}
	s.pageMu.Unlock()
}

// headerValue looks up name in headers case-insensitively — CDP reports
// request headers as the page/browser constructed them, not normalized.
func headerValue(headers map[string]string, name string) (string, bool) {
	for k, v := range headers {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

func hostOf(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	return u.Host
}

// CapturedAuthHeader returns the last "Authorization" header value seen on
// an outgoing request to host (e.g. "api.kino.kz") — passively observed via
// the CDP Network domain (already enabled for every session), so it works
// regardless of whether or where the page's own code persists that token to
// storage. Empty/false means no such request has been seen yet in this
// session — not necessarily "not logged in": a fresh navigation that causes
// the page to make that request for the first time is usually enough.
func (s *Session) CapturedAuthHeader(host string) (string, bool) {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	v, ok := s.capturedAuthByHost[host]
	return v, ok
}

type pageMarker struct {
	loads, network uint64
}

func (s *Session) markPage() pageMarker {
	s.pageMu.Lock()
	defer s.pageMu.Unlock()
	return pageMarker{loads: s.loadEvents, network: s.networkSeen}
}

// waitForPageIdle waits for the load event and then for a quiet network. Some
// sites keep analytics connections alive forever, so the 15-second ceiling is
// intentionally a successful screenshot point, not a task failure.
func (s *Session) waitForPageIdle(ctx context.Context, marker pageMarker) error {
	started := time.Now()
	deadline := time.NewTimer(networkIdleTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		s.pageMu.Lock()
		sawLoad := s.loadEvents > marker.loads
		sawNetwork := s.networkSeen > marker.network
		active := len(s.activeNet)
		last := s.lastNetwork
		s.pageMu.Unlock()
		if sawLoad && active == 0 && time.Since(last) >= networkQuietPeriod {
			return nil
		}
		// A page may not emit Page.loadEventFired (for example a same-document
		// navigation), but after its network settles it is still safe to show.
		if !sawLoad && sawNetwork && active == 0 && time.Since(last) >= networkQuietPeriod {
			return nil
		}
		if !sawLoad && !sawNetwork && time.Since(started) >= networkQuietPeriod {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return nil
		case <-tick.C:
		}
	}
}
