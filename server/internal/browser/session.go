// Package browser controls an isolated headless Chromium session over CDP.
package browser

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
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
	profileUnlock  func()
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
	// capturedAuthByHost holds the last "Authorization" header value seen on
	// an outgoing request to a given host — passively observed via the CDP
	// Network domain (already enabled below), not computed or read out of
	// page storage. See CapturedAuthHeader.
	capturedAuthByHost map[string]string
}

type cdpResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// PaymentBlockedError/IrreversibleBlockedError carry structured data (a
// stable RiskReason code / the page's own button text) — not prose — so a
// human-facing caller (internal/app/cloudbrowser.go) can compose a
// translated sentence via internal/i18n instead of this Error() string,
// which stays English: it's a Go diagnostic for logs, generic callers, and
// %w-wrapping, never meant to reach a person directly.
type PaymentBlockedError struct{ Risk PaymentRisk }

func (e *PaymentBlockedError) Error() string {
	return "stopped before a payment page: " + string(e.Risk.Reason) + "; did not click or type anything"
}

type IrreversibleBlockedError struct{ Label string }

func (e *IrreversibleBlockedError) Error() string {
	return "stopped before an irreversible action \"" + e.Label + "\" — confirm it in chat first"
}

// Start launches one Chromium process with a persistent profile scoped to owner.

func Start(ctx context.Context, binary, dataDir, owner string, key []byte) (*Session, error) {
	return StartWithLogger(ctx, binary, dataDir, owner, key, nil)
}

// StartWithLogger launches Chromium and gives its private proxy a destination-
// only logger. Request paths and query strings are intentionally never logged.
func StartWithLogger(ctx context.Context, binary, dataDir, owner string, key []byte, log *slog.Logger) (*Session, error) {
	workDir, err := resolveWorkDir(filepath.Join(dataDir, "browser"), log)
	if err != nil {
		return nil, err
	}
	return startWithWorkDir(ctx, binary, dataDir, workDir, owner, key, log)
}

func startWithWorkDir(ctx context.Context, binary, dataDir, workDir, owner string, key []byte, log *slog.Logger) (*Session, error) {
	if binary == "" {
		binary = "chromium"
	}
	if owner == "" || len(key) != 32 {
		return nil, errors.New("browser: owner and 32-byte ZIZ_SECRET_KEY are required")
	}
	ownerHash := sha256.Sum256([]byte(owner))
	baseDir := filepath.Join(dataDir, "browser")
	profileName := hex.EncodeToString(ownerHash[:])
	unlock, err := lockProfile(baseDir, profileName)
	if err != nil {
		return nil, fmt.Errorf("browser: lock profile: %w", err)
	}
	locked := true
	defer func() {
		if locked {
			unlock()
		}
	}()
	profile := filepath.Join(workDir, profileName)
	if _, err := os.Lstat(profile); err == nil {
		return nil, errors.New("browser: working profile already exists; recovery required")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	profileFile := filepath.Join(baseDir, profileName+".profile.enc")
	if err := restoreProfile(profile, profileFile, key); err != nil {
		return nil, fmt.Errorf("browser: restore encrypted profile: %w", err)
	}
	if err := os.MkdirAll(profile, 0700); err != nil {
		return nil, err
	}
	homeDir, err := browserHome(profile)
	if err != nil {
		return nil, err
	}
	proxy, err := StartForwardProxyWithLogger(log)
	if err != nil {
		if saveErr := saveEncryptedProfile(profile, profileFile, key); saveErr == nil {
			_ = os.RemoveAll(profile)
		} else {
			return nil, errors.Join(err, fmt.Errorf("browser: save profile; working profile retained: %w", saveErr))
		}
		return nil, err
	}
	cmd := exec.Command(chromiumBinary(binary), "--headless=new", "--disable-dev-shm-usage", "--disable-gpu", "--disable-background-networking", "--disable-component-update", "--disable-sync", "--disable-default-apps", "--no-pings", "--disable-features=OptimizationHints,MediaRouter,Translate,AutofillServerCommunication", "--disable-extensions", "--disable-quic", "--disable-crash-reporter", "--disable-breakpad", "--no-first-run", "--no-default-browser-check", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--proxy-server=127.0.0.1:"+strings.TrimPrefix(proxy.Addr(), "127.0.0.1:"), "--proxy-bypass-list=<-loopback>", "--force-webrtc-ip-handling-policy=disable_non_proxied_udp", "--user-data-dir="+profile, "--window-size=1280,800", "--lang=ru-KZ", "about:blank")
	cmd.Stdout = io.Discard
	stderr := &stderrTail{}
	cmd.Stderr = stderr
	cmd.Env = chromiumEnv(homeDir)
	if err := cmd.Start(); err != nil {
		_ = proxy.Close()
		if saveErr := saveEncryptedProfile(profile, profileFile, key); saveErr == nil {
			_ = os.RemoveAll(profile)
		} else {
			return nil, errors.Join(err, fmt.Errorf("browser: save profile; working profile retained: %w", saveErr))
		}
		return nil, fmt.Errorf("browser: start chromium: %w", err)
	}
	s := &Session{profileUnlock: unlock, Owner: owner, cmd: cmd, pending: map[int64]chan cdpResponse{}, profileDir: profile, profileFile: profileFile, profileKey: append([]byte(nil), key...), proxy: proxy, stderr: stderr, processDone: make(chan struct{}), activeNet: map[string]struct{}{}}
	locked = false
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
		if s.profileUnlock != nil {
			defer s.profileUnlock()
		}
		s.profileMu.Lock()
		defer s.profileMu.Unlock()
		if s.profileDir != "" && len(s.profileKey) == 32 {
			if s.discardProfile {
				if err := os.Remove(s.profileFile); err != nil && !errors.Is(err, os.ErrNotExist) {
					s.closeErr = errors.Join(s.closeErr, err)
				}
			} else if err := saveEncryptedProfile(s.profileDir, s.profileFile, s.profileKey); err != nil {
				s.closeErr = errors.Join(s.closeErr, fmt.Errorf("browser: save profile; working profile retained at %s: %w", s.profileDir, err))
				return
			}
			if err := os.RemoveAll(s.profileDir); err != nil {
				s.closeErr = errors.Join(s.closeErr, err)
			}
		}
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
