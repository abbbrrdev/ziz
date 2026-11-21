package browser

import (
	"context"
	"encoding/json"
)

// findLoginFieldJS focuses the first visible, empty login-like text field: an
// email input, or a plain text input whose name/id/placeholder hints at a
// login/username. Mirrors the matcher shape of findEmailField in
// session_nav.go, but also accepts plain text (many portals use a bare
// <input type=text name=login>, not type=email).
const findLoginFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const isLogin=e=>e.matches('input[type="email"],input[type="text"][name*="login" i],input[type="text"][id*="login" i],input[type="text"][name*="email" i],input[type="text"][id*="email" i],input[type="text"][name*="user" i],input[type="text"][id*="user" i],input[placeholder*="почт" i],input[placeholder*="email" i],input[placeholder*="логин" i]');const e=[...document.querySelectorAll('input')].find(e=>visible(e)&&!e.disabled&&!e.readOnly&&!e.value&&isLogin(e));if(!e)return false;e.focus();return true})()`

// findPasswordFieldJS focuses the first visible password field. hasPasswordFieldJS
// is the read-only variant used to check whether the page is still a login
// form (no .focus(), no mutation — safe to call after submit to detect success).
const findPasswordFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const e=[...document.querySelectorAll('input[type="password"]')].find(e=>visible(e)&&!e.disabled&&!e.readOnly);if(!e)return false;e.focus();return true})()`
const hasPasswordFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};return [...document.querySelectorAll('input[type="password"]')].some(visible)})()`

// clickSubmitJS clicks the nearest submit control: a real submit input/button,
// or a button whose text reads like "войти"/"вход"/"login"/"sign in".
const clickSubmitJS = `(()=>{const btn=document.querySelector('input[type="submit"],button[type="submit"]')||[...document.querySelectorAll('button,input[type="button"],a[role="button"]')].find(b=>/войти|вход|логин|login|sign in/i.test(b.textContent||b.value||''));if(!btn)return false;btn.click();return true})()`

func (s *Session) evalBool(ctx context.Context, js string) (bool, error) {
	var out struct {
		Result struct {
			Value bool `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": js, "returnByValue": true})
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out.Result.Value, err
}

// SubmitLoginForm finds a visible login/email field and a visible password
// field on the current page, types email and password into them, and clicks
// the nearest submit control. ok=false means it could not find both fields
// (wrong page, or already logged in) — the caller should treat that as "not
// a login form", not retry blindly. Credentials are typed via Input.insertText
// (a real keyboard-input CDP command, the same primitive FillKnownEmail in
// session_nav.go uses) — never interpolated into JS source, so neither value
// can break out of the script or get logged alongside it.
func (s *Session) SubmitLoginForm(ctx context.Context, email, password string) (bool, error) {
	foundLogin, err := s.evalBool(ctx, findLoginFieldJS)
	if err != nil || !foundLogin {
		return false, err
	}
	if _, err := s.call(ctx, "Input.insertText", map[string]any{"text": email}); err != nil {
		return false, err
	}
	foundPassword, err := s.evalBool(ctx, findPasswordFieldJS)
	if err != nil || !foundPassword {
		return false, err
	}
	if _, err := s.call(ctx, "Input.insertText", map[string]any{"text": password}); err != nil {
		return false, err
	}
	marker := s.markPage()
	clicked, err := s.evalBool(ctx, clickSubmitJS)
	if err != nil || !clicked {
		return false, err
	}
	return true, s.waitForPageIdle(ctx, marker)
}

// LoggedIn reports whether the current page still looks like a login form —
// i.e. a visible password field is still present. A heuristic (good enough
// for "did the submit succeed", not a general auth check), but asking nothing
// more specific of the page keeps this independent of any one portal's markup.
func (s *Session) LoggedIn(ctx context.Context) (bool, error) {
	stillLogin, err := s.evalBool(ctx, hasPasswordFieldJS)
	return !stillLogin, err
}
