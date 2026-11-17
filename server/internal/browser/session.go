// Package browser controls an isolated headless Chromium session over CDP.
package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/ws"
)

const (
	width              = 1280
	height             = 800
	startupTimeout     = 20 * time.Second
	maxChromeStderr    = 64 << 10
	chromeStderrLines  = 20
	networkQuietPeriod = 500 * time.Millisecond
	networkIdleTimeout = 15 * time.Second
	contentWaitTimeout = 15 * time.Second
)

var directChromeBinary = "/opt/google/chrome/chrome"

type Session struct {
	Owner          string
	cmd            *exec.Cmd
	ws             *ws.Conn
	mu             sync.Mutex
	pending        map[int64]chan cdpResponse
	seq            atomic.Int64
	closeOnce      sync.Once
	profileDir     string
	profileFile    string
	profileKey     []byte
	profileMu      sync.Mutex
	discardProfile bool
	proxy          *ForwardProxy
	stderr         *stderrTail
	processDone    chan struct{}
	processMu      sync.Mutex
	processErr     error
	closeErr       error
	pageMu         sync.Mutex
	loadEvents     uint64
	networkSeen    uint64
	activeNet      map[string]struct{}
	lastNetwork    time.Time
}

type cdpResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type PaymentBlockedError struct{ Risk PaymentRisk }

func (e *PaymentBlockedError) Error() string {
	return "остановился перед страницей оплаты: " + e.Risk.Reason + "; ничего не нажимал и не вводил"
}

type IrreversibleBlockedError struct{ Label string }

func (e *IrreversibleBlockedError) Error() string {
	return "остановился перед необратимым действием «" + e.Label + "». Сначала подтверди его в чате"
}

// Start launches one Chromium process with a persistent profile scoped to owner.
func Start(ctx context.Context, binary, dataDir, owner string, key []byte) (*Session, error) {
	return StartWithLogger(ctx, binary, dataDir, owner, key, nil)
}

// StartWithLogger launches Chromium and gives its private proxy a destination-
// only logger. Request paths and query strings are intentionally never logged.
func StartWithLogger(ctx context.Context, binary, dataDir, owner string, key []byte, log *slog.Logger) (*Session, error) {
	if binary == "" {
		binary = "chromium"
	}
	if owner == "" || len(key) != 32 {
		return nil, errors.New("browser: owner and 32-byte ZIZ_SECRET_KEY are required")
	}
	ownerHash := sha256.Sum256([]byte(owner))
	baseDir := filepath.Join(dataDir, "browser")
	homeDir, err := browserHome(baseDir)
	if err != nil {
		return nil, err
	}
	profileName := hex.EncodeToString(ownerHash[:])
	profile := filepath.Join(baseDir, profileName)
	profileFile := filepath.Join(baseDir, profileName+".profile.enc")
	if err := restoreProfile(profile, profileFile, key); err != nil {
		return nil, fmt.Errorf("browser: restore encrypted profile: %w", err)
	}
	if err := os.MkdirAll(profile, 0700); err != nil {
		return nil, err
	}
	proxy, err := StartForwardProxyWithLogger(log)
	if err != nil {
		_ = saveEncryptedProfile(profile, profileFile, key)
		_ = os.RemoveAll(profile)
		return nil, err
	}
	cmd := exec.Command(chromiumBinary(binary), "--headless=new", "--disable-dev-shm-usage", "--disable-gpu", "--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-default-apps", "--no-pings", "--disable-features=OptimizationHints,MediaRouter,Translate,AutofillServerCommunication", "--disable-extensions", "--disable-quic", "--disable-crash-reporter", "--disable-breakpad", "--no-first-run", "--no-default-browser-check", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--proxy-server=127.0.0.1:"+strings.TrimPrefix(proxy.Addr(), "127.0.0.1:"), "--proxy-bypass-list=<-loopback>", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--user-data-dir="+profile, "--window-size=1280,800", "--lang=ru-KZ", "about:blank")
	cmd.Stdout = io.Discard
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	cmd.Env = chromiumEnv(homeDir)
	if err := cmd.Start(); err != nil {
		_ = proxy.Close()
		_ = saveEncryptedProfile(profile, profileFile, key)
		_ = os.RemoveAll(profile)
		return nil, fmt.Errorf("browser: start chromium: %w", err)
	}
	s := &Session{Owner: owner, cmd: cmd, pending: map[int64]chan cdpResponse{}, profileDir: profile, profileFile: profileFile, profileKey: append([]byte(nil), key...), proxy: proxy, stderr: stderr, processDone: make(chan struct{}), activeNet: map[string]struct{}{}}
	go s.waitProcess()
	wsURL, err := s.waitTarget(ctx)
	if err != nil {
		s.Close()
		return nil, err
	}
	s.ws, err = ws.Dial(ctx, wsURL, nil)
	if err != nil {
		s.Close()
		return nil, err
	}
	go s.readLoop()
	for _, c := range []struct {
		method string
		params any
	}{{"Page.enable", nil}, {"Network.enable", nil}, {"Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}}, {"Emulation.setLocaleOverride", map[string]any{"locale": "ru-KZ"}}, {"Emulation.setTimezoneOverride", map[string]any{"timezoneId": "Asia/Almaty"}}} {
		if _, err = s.call(ctx, c.method, c.params); err != nil {
			s.Close()
			return nil, err
		}
	}
	if err = s.setUserAgent(ctx); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

const fallbackChromeUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

func (s *Session) setUserAgent(ctx context.Context) error {
	var version struct {
		UserAgent string `json:"userAgent"`
	}
	if b, err := s.call(ctx, "Browser.getVersion", nil); err == nil {
		_ = json.Unmarshal(b, &version)
	}
	_, err := s.call(ctx, "Emulation.setUserAgentOverride", map[string]any{
		"userAgent":      normalUserAgent(version.UserAgent),
		"acceptLanguage": "ru-KZ,ru;q=0.9",
		"platform":       "Linux x86_64",
	})
	return err
}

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
			s.noteCDPEvent(m.Method, m.Params.RequestID)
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

func (s *Session) noteCDPEvent(method, requestID string) {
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

func (s *Session) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	if s.ws == nil {
		return nil, errors.New("browser: session closed")
	}
	id := s.seq.Add(1)
	ch := make(chan cdpResponse, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.mu.Unlock()
	b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err := s.ws.WriteText(b); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, err
	}
	select {
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return nil, ctx.Err()
	case r := <-ch:
		if r.Error != nil {
			return nil, errors.New(r.Error.Message)
		}
		return r.Result, nil
	}
}

func (s *Session) Navigate(ctx context.Context, target string) error {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("browser: only http(s) URLs can be opened")
	}
	marker := s.markPage()
	if _, err = s.call(ctx, "Page.navigate", map[string]any{"url": u.String()}); err != nil {
		return err
	}
	return s.waitForPageIdle(ctx, marker)
}

// OpenURL is the safe navigation entry point for a cloud-browser model. It
// rejects payment URLs before opening them, then checks the rendered page for
// payment prompts and a genuinely loaded document.
func (s *Session) OpenURL(ctx context.Context, target string) error {
	if risk := paymentURLRisk(target, "URL платежа или платёжного шлюза"); risk.Blocked {
		return &PaymentBlockedError{Risk: risk}
	}
	if err := s.Navigate(ctx, target); err != nil {
		return err
	}
	return s.afterNavigation(ctx)
}

// GoBack and Reload use CDP instead of synthetic keyboard shortcuts because a
// headless Chromium session intentionally has no address bar or tab strip.
func (s *Session) GoBack(ctx context.Context) error {
	marker := s.markPage()
	if _, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": "history.back()", "returnByValue": true}); err != nil {
		return err
	}
	if err := s.waitForPageIdle(ctx, marker); err != nil {
		return err
	}
	return s.afterNavigation(ctx)
}

func (s *Session) Reload(ctx context.Context) error {
	marker := s.markPage()
	if _, err := s.call(ctx, "Page.reload", nil); err != nil {
		return err
	}
	if err := s.waitForPageIdle(ctx, marker); err != nil {
		return err
	}
	return s.afterNavigation(ctx)
}

func (s *Session) afterNavigation(ctx context.Context) error {
	risk, err := s.PaymentRisk(ctx)
	if err != nil {
		return fmt.Errorf("browser: payment check after navigation: %w", err)
	}
	if risk.Blocked {
		return &PaymentBlockedError{Risk: risk}
	}
	return s.waitForPageContent(ctx)
}

func (s *Session) waitForPageContent(ctx context.Context) error {
	deadline := time.NewTimer(contentWaitTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		text, err := s.VisibleText(ctx)
		if err != nil {
			return err
		}
		hasImages, err := s.hasImages(ctx)
		if err != nil {
			return err
		}
		if strings.TrimSpace(text) != "" || hasImages {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errors.New("сайт не загрузился")
		case <-tick.C:
		}
	}
}

func (s *Session) hasImages(ctx context.Context) (bool, error) {
	var out struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": "document.images.length > 0", "returnByValue": true})
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out.Result.Value, err
}
func (s *Session) URL(ctx context.Context) (string, error) {
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": "location.href", "returnByValue": true})
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out.Result.Value, err
}
func (s *Session) HTML(ctx context.Context) (string, error) {
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": "document.documentElement.outerHTML", "returnByValue": true})
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out.Result.Value, err
}
func (s *Session) VisibleText(ctx context.Context) (string, error) {
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": "document.body ? document.body.innerText : ''", "returnByValue": true})
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out.Result.Value, err
}

// FillKnownEmail puts an already connected email address into an empty,
// visible email field. It never runs on another host: a redirect to an
// identity provider or an unrelated page still requires the person to act.
func (s *Session) FillKnownEmail(ctx context.Context, email, requestedHost string) (bool, error) {
	email = strings.TrimSpace(email)
	if email == "" || requestedHost == "" {
		return false, nil
	}
	current, err := s.URL(ctx)
	if err != nil {
		return false, err
	}
	u, err := url.Parse(current)
	if err != nil || !sameLoginHost(u.Hostname(), requestedHost) {
		return false, nil
	}
	const findEmailField = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const isEmail=e=>e.matches('input[type="email"],input[autocomplete="email"],input[name*="email" i],input[id*="email" i],input[placeholder*="email" i],input[placeholder*="почт" i],input[aria-label*="email" i],input[aria-label*="почт" i]');const e=[...document.querySelectorAll('input')].find(e=>visible(e)&&!e.disabled&&!e.readOnly&&!e.value&&isEmail(e));if(!e)return false;e.focus();return true})()`
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": findEmailField, "returnByValue": true})
	if err != nil {
		return false, err
	}
	var out struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return false, err
	}
	if !out.Result.Value {
		return false, nil
	}
	_, err = s.call(ctx, "Input.insertText", map[string]any{"text": email})
	return err == nil, err
}

func sameLoginHost(current, requested string) bool {
	clean := func(host string) string {
		host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
		return strings.TrimPrefix(host, "www.")
	}
	current, requested = clean(current), clean(requested)
	return current == requested || strings.HasSuffix(current, "."+requested)
}
func (s *Session) Screenshot(ctx context.Context) ([]byte, error) {
	b, err := s.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png", "captureBeyondViewport": false})
	if err != nil {
		return nil, err
	}
	var out struct {
		Data string `json:"data"`
	}
	if err = json.Unmarshal(b, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Data)
}

// Do adapts a browser to desktop.Runner's existing computer-use protocol.
func (s *Session) Do(ctx context.Context, j desktop.Job) (desktop.Result, error) {
	if j.Kind == "confirm" {
		shot, err := s.Screenshot(ctx)
		if err != nil {
			return desktop.Result{}, err
		}
		return desktop.Result{Screenshot: base64.StdEncoding.EncodeToString(shot), OK: false}, nil
	}
	if j.Kind == "screenshot" || j.Kind == "step" {
		for _, a := range j.Actions {
			if a.Type != "screenshot" && a.Type != "wait" {
				risk, err := s.PaymentRisk(ctx)
				if err != nil {
					return desktop.Result{}, fmt.Errorf("browser: payment preflight failed: %w", err)
				}
				if risk.Blocked {
					return desktop.Result{}, &PaymentBlockedError{Risk: risk}
				}
			}
			if !j.AllowIrreversible {
				if label, blocked, checkErr := s.irreversibleTarget(ctx, a); checkErr != nil {
					return desktop.Result{}, fmt.Errorf("browser: booking preflight failed: %w", checkErr)
				} else if blocked {
					return desktop.Result{}, &IrreversibleBlockedError{Label: label}
				}
			}
			marker := s.markPage()
			if err := s.action(ctx, a); err != nil {
				return desktop.Result{}, err
			}
			if isNavigatingAction(a) {
				if err := s.waitForPageIdle(ctx, marker); err != nil {
					return desktop.Result{}, err
				}
				if err := s.afterNavigation(ctx); err != nil {
					return desktop.Result{}, err
				}
			}
		}
	}
	shot, err := s.Screenshot(ctx)
	if err != nil {
		return desktop.Result{}, err
	}
	return desktop.Result{Screenshot: base64.StdEncoding.EncodeToString(shot), OK: true}, nil
}

func isNavigatingAction(a desktop.Action) bool {
	return a.Type == "click" || a.Type == "double_click" || a.Type == "keypress"
}

func (s *Session) irreversibleTarget(ctx context.Context, a desktop.Action) (string, bool, error) {
	if a.Type != "click" && a.Type != "double_click" && !(a.Type == "keypress" && len(a.Keys) > 0 && strings.EqualFold(a.Keys[len(a.Keys)-1], "enter")) {
		return "", false, nil
	}
	expr := fmt.Sprintf(`(()=>{let e=%s;if(!e)return "";e=e.closest('button,input[type=submit],a,[role=button]')||e;return [e.innerText,e.value,e.getAttribute('aria-label'),e.getAttribute('title')].filter(Boolean).join(" ").trim().slice(0,200)})()`,
		fmt.Sprintf("document.elementFromPoint(%d,%d)", a.X, a.Y))
	if a.Type == "keypress" {
		expr = `(()=>{const f=document.activeElement&&document.activeElement.form;if(!f)return "";const e=f.querySelector('button[type=submit],input[type=submit],button:not([type])');return e?[e.innerText,e.value,e.getAttribute('aria-label')].filter(Boolean).join(" ").trim().slice(0,200):""})()`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
	if err != nil {
		return "", false, err
	}
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", false, err
	}
	label := strings.TrimSpace(out.Result.Value)
	if irreversibleLabel.MatchString(label) {
		return label, true, nil
	}
	return "", false, nil
}
func (s *Session) action(ctx context.Context, a desktop.Action) error {
	switch a.Type {
	case "screenshot":
		return nil
	case "wait":
		d := time.Duration(min(max(a.ScrollY, 500), 10_000)) * time.Millisecond
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
			return nil
		}
	case "click", "double_click", "move", "scroll", "drag":
		type ev struct {
			Type       string `json:"type"`
			X          int    `json:"x"`
			Y          int    `json:"y"`
			Button     string `json:"button,omitempty"`
			ClickCount int    `json:"clickCount,omitempty"`
			DeltaX     int    `json:"deltaX,omitempty"`
			DeltaY     int    `json:"deltaY,omitempty"`
			Buttons    int    `json:"buttons,omitempty"`
		}
		if a.Type == "scroll" {
			_, err := s.call(ctx, "Input.dispatchMouseEvent", mouseWheelEvent(a))
			return err
		}
		button := a.Button
		if button == "" {
			button = "left"
		}
		typ := "mousePressed"
		count := 1
		if a.Type == "move" {
			typ = "mouseMoved"
		}
		if a.Type == "double_click" {
			count = 2
		}
		if a.Type == "drag" {
			if _, err := s.call(ctx, "Input.dispatchMouseEvent", ev{Type: "mousePressed", X: a.X, Y: a.Y, Button: button, Buttons: 1}); err != nil {
				return err
			}
			last := desktop.Point{X: a.X, Y: a.Y}
			for _, p := range a.Path {
				last = p
				if _, err := s.call(ctx, "Input.dispatchMouseEvent", ev{Type: "mouseMoved", X: p.X, Y: p.Y, Button: button, Buttons: 1}); err != nil {
					return err
				}
			}
			_, err := s.call(ctx, "Input.dispatchMouseEvent", ev{Type: "mouseReleased", X: last.X, Y: last.Y, Button: button})
			return err
		}
		_, err := s.call(ctx, "Input.dispatchMouseEvent", ev{Type: typ, X: a.X, Y: a.Y, Button: button, ClickCount: count})
		if err != nil || a.Type == "move" {
			return err
		}
		_, err = s.call(ctx, "Input.dispatchMouseEvent", ev{Type: "mouseReleased", X: a.X, Y: a.Y, Button: button, ClickCount: count})
		return err
	case "type":
		_, err := s.call(ctx, "Input.insertText", map[string]any{"text": a.Text})
		return err
	case "keypress":
		return s.keypress(ctx, a.Keys)
	default:
		return fmt.Errorf("browser: unsupported action %q", a.Type)
	}
}

// mouseWheelEvent deliberately keeps both delta fields, including a zero
// horizontal delta: CDP rejects mouseWheel events when either is omitted.
func mouseWheelEvent(a desktop.Action) map[string]any {
	return map[string]any{
		"type":   "mouseWheel",
		"x":      a.X,
		"y":      a.Y,
		"deltaX": a.ScrollX,
		"deltaY": a.ScrollY,
	}
}

func (s *Session) keypress(ctx context.Context, keys []string) error {
	modifiers := 0
	var held []struct {
		key, code string
		bit       int
	}
	release := func() {
		for i := len(held) - 1; i >= 0; i-- {
			h := held[i]
			modifiers &^= h.bit
			_, _ = s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": h.key, "code": h.code, "modifiers": modifiers})
		}
		held = nil
	}
	defer release()
	for _, raw := range keys {
		for _, token := range strings.Split(raw, "+") {
			key, code, bit := normalizeKey(token)
			if bit != 0 {
				if modifiers&bit == 0 {
					if _, err := s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": key, "code": code, "modifiers": modifiers}); err != nil {
						return err
					}
					held = append(held, struct {
						key, code string
						bit       int
					}{key, code, bit})
					modifiers |= bit
				}
				continue
			}
			if _, err := s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": key, "code": code, "modifiers": modifiers}); err != nil {
				return err
			}
			if _, err := s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": key, "code": code, "modifiers": modifiers}); err != nil {
				return err
			}
		}
	}
	release()
	return nil
}

func normalizeKey(raw string) (key, code string, modifier int) {
	k := strings.TrimSpace(raw)
	upper := strings.ToUpper(k)
	switch upper {
	case "CTRL", "CONTROL":
		return "Control", "ControlLeft", 2
	case "ALT", "OPTION":
		return "Alt", "AltLeft", 1
	case "SHIFT":
		return "Shift", "ShiftLeft", 8
	case "CMD", "COMMAND", "META", "WIN":
		return "Meta", "MetaLeft", 4
	case "ENTER", "RETURN":
		return "Enter", "Enter", 0
	case "ESC", "ESCAPE":
		return "Escape", "Escape", 0
	case "TAB":
		return "Tab", "Tab", 0
	case "BACKSPACE":
		return "Backspace", "Backspace", 0
	case "DELETE", "DEL":
		return "Delete", "Delete", 0
	case "SPACE", "SPACEBAR":
		return " ", "Space", 0
	case "ARROWUP", "UP":
		return "ArrowUp", "ArrowUp", 0
	case "ARROWDOWN", "DOWN":
		return "ArrowDown", "ArrowDown", 0
	case "ARROWLEFT", "LEFT":
		return "ArrowLeft", "ArrowLeft", 0
	case "ARROWRIGHT", "RIGHT":
		return "ArrowRight", "ArrowRight", 0
	case "HOME":
		return "Home", "Home", 0
	case "END":
		return "End", "End", 0
	case "PAGEUP":
		return "PageUp", "PageUp", 0
	case "PAGEDOWN":
		return "PageDown", "PageDown", 0
	}
	if len(k) == 1 && k[0] >= 'a' && k[0] <= 'z' {
		return k, "Key" + strings.ToUpper(k), 0
	}
	if len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
		return k, "Key" + strings.ToUpper(k), 0
	}
	if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		return k, "Digit" + k, 0
	}
	return k, k, 0
}
func (s *Session) Close() error {
	s.closeOnce.Do(func() {
		if s.cmd != nil && s.cmd.Process != nil {
			if s.ws != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_, _ = s.call(ctx, "Browser.close", map[string]any{})
				cancel()
			}
			s.waitForProcess()
		}
		if s.ws != nil {
			_ = s.ws.Close()
		}
		if s.proxy != nil {
			s.closeErr = errors.Join(s.closeErr, s.proxy.Close())
		}
		s.profileMu.Lock()
		if s.profileDir != "" && len(s.profileKey) == 32 {
			if s.discardProfile {
				if err := os.Remove(s.profileFile); err != nil && !errors.Is(err, os.ErrNotExist) {
					s.closeErr = errors.Join(s.closeErr, err)
				}
			} else {
				s.closeErr = errors.Join(s.closeErr, saveEncryptedProfile(s.profileDir, s.profileFile, s.profileKey))
			}
			if err := os.RemoveAll(s.profileDir); err != nil {
				s.closeErr = errors.Join(s.closeErr, err)
			}
		}
		s.profileMu.Unlock()
	})
	return s.closeErr
}

func (s *Session) waitForProcess() {
	if s.processDone == nil {
		done := make(chan error, 1)
		go func() { done <- s.cmd.Wait() }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			_ = s.cmd.Process.Kill()
			<-done
		}
		return
	}
	select {
	case <-s.processDone:
	case <-time.After(3 * time.Second):
		_ = s.cmd.Process.Kill()
		<-s.processDone
	}
}

var _ desktop.Hands = (*Session)(nil)
