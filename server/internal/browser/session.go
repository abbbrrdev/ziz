// Package browser controls an isolated headless Chromium session over CDP.
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	width  = 1280
	height = 800
)

type Session struct {
	Owner     string
	cmd       *exec.Cmd
	ws        *ws.Conn
	mu        sync.Mutex
	pending   map[int64]chan cdpResponse
	seq       atomic.Int64
	closeOnce sync.Once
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

// Start launches one Chromium process with a persistent profile scoped to owner.
func Start(ctx context.Context, binary, dataDir, owner string) (*Session, error) {
	if binary == "" {
		binary = "chromium"
	}
	if owner == "" {
		return nil, errors.New("browser: empty owner")
	}
	profile := filepath.Join(dataDir, "browser", base64.RawURLEncoding.EncodeToString([]byte(owner)))
	if err := os.MkdirAll(profile, 0700); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, binary, "--headless=new", "--no-sandbox", "--disable-dev-shm-usage", "--disable-gpu", "--no-first-run", "--no-default-browser-check", "--remote-debugging-port=0", "--remote-debugging-address=127.0.0.1", "--user-data-dir="+profile, "--window-size=1280,800", "--lang=ru-KZ", "about:blank")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("browser: start chromium: %w", err)
	}
	s := &Session{Owner: owner, cmd: cmd, pending: map[int64]chan cdpResponse{}}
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
	}{{"Emulation.setDeviceMetricsOverride", map[string]any{"width": width, "height": height, "deviceScaleFactor": 1, "mobile": false}}, {"Emulation.setLocaleOverride", map[string]any{"locale": "ru-KZ"}}, {"Emulation.setTimezoneOverride", map[string]any{"timezoneId": "Asia/Almaty"}}} {
		if _, err = s.call(ctx, c.method, c.params); err != nil {
			s.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Session) waitTarget(ctx context.Context) (string, error) {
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
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		b, err := os.ReadFile(portFile)
		if err == nil {
			port, _ := strconv.Atoi(strings.TrimSpace(strings.SplitN(string(b), "\n", 2)[0]))
			if port > 0 {
				base += ":" + strconv.Itoa(port)
				resp, e := client.Get(base + "/json/list")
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
			return "", ctx.Err()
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
			ID     int64           `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(b, &m) != nil || m.ID == 0 {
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
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("browser: only http(s) URLs can be opened")
	}
	_, err = s.call(ctx, "Page.navigate", map[string]any{"url": u.String()})
	return err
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
	if j.Kind == "screenshot" || j.Kind == "step" {
		for _, a := range j.Actions {
			if a.Type != "screenshot" && a.Type != "wait" {
				pageURL, urlErr := s.URL(ctx)
				pageHTML, htmlErr := s.HTML(ctx)
				if urlErr != nil || htmlErr != nil {
					return desktop.Result{}, fmt.Errorf("browser: payment preflight failed: %w", errors.Join(urlErr, htmlErr))
				}
				if risk := DetectPayment(pageURL, pageHTML); risk.Blocked {
					return desktop.Result{}, &PaymentBlockedError{Risk: risk}
				}
			}
			if err := s.action(ctx, a); err != nil {
				return desktop.Result{}, err
			}
		}
	}
	shot, err := s.Screenshot(ctx)
	if err != nil {
		return desktop.Result{}, err
	}
	return desktop.Result{Screenshot: base64.StdEncoding.EncodeToString(shot), OK: true}, nil
}
func (s *Session) action(ctx context.Context, a desktop.Action) error {
	switch a.Type {
	case "screenshot":
		return nil
	case "wait":
		d := time.Duration(max(a.ScrollY, 500)) * time.Millisecond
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
			_, err := s.call(ctx, "Input.dispatchMouseEvent", ev{Type: "mouseWheel", X: a.X, Y: a.Y, DeltaX: a.ScrollX, DeltaY: a.ScrollY})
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
		for _, k := range a.Keys {
			_, err := s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyDown", "key": k})
			if err != nil {
				return err
			}
			_, err = s.call(ctx, "Input.dispatchKeyEvent", map[string]any{"type": "keyUp", "key": k})
			if err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("browser: unsupported action %q", a.Type)
	}
}
func (s *Session) Close() {
	s.closeOnce.Do(func() {
		if s.ws != nil {
			_ = s.ws.Close()
		}
		if s.cmd != nil && s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
			_, _ = s.cmd.Process.Wait()
		}
	})
}

var _ desktop.Hands = (*Session)(nil)
