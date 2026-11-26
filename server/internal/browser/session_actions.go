package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/desktop"
)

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
				risk, err := s.paymentRisk(ctx, j.AllowTicketonLoginCheckout)
				if err != nil {
					return desktop.Result{}, fmt.Errorf("browser: payment preflight failed: %w", err)
				}
				if risk.Blocked {
					return desktop.Result{}, &PaymentBlockedError{Risk: risk}
				}
			}
			if j.AllowTicketonLoginCheckout {
				label, _, checkErr := s.irreversibleTarget(ctx, a)
				if checkErr != nil {
					return desktop.Result{}, fmt.Errorf("browser: payment button preflight failed: %w", checkErr)
				}
				if ticketonPayLabel.MatchString(label) {
					return desktop.Result{}, &PaymentBlockedError{Risk: PaymentRisk{Blocked: true, Reason: ReasonPayButton}}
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
				if err := s.afterNavigationWithPolicy(ctx, j.AllowTicketonLoginCheckout); err != nil {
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
