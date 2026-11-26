package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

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
	if risk := paymentURLRisk(target, ReasonPaymentURL); risk.Blocked {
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
	return s.afterNavigationWithPolicy(ctx, false)
}

func (s *Session) afterNavigationWithPolicy(ctx context.Context, ticketonLogin bool) error {
	risk, err := s.paymentRisk(ctx, ticketonLogin)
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
