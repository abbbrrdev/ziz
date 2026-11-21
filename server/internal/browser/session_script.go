package browser

import (
	"context"
	"encoding/json"
)

// findLoginFieldJS focuses the login field. Universities label this field in
// Kazakh, Russian or English, with text that's often a floating <label> next
// to the input rather than a placeholder/name/id attribute — so instead of
// guessing vocabulary, this looks for the visible, empty, non-password
// text-like input nearest to the password field (same <form> and earliest in
// DOM order when there is one), falling back to the first such field on the
// page if there's no password field yet to anchor on.
const findLoginFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const textish=e=>{const t=(e.getAttribute('type')||'text').toLowerCase();return !['password','hidden','checkbox','radio','submit','button','file','image','reset'].includes(t)};const candidates=[...document.querySelectorAll('input')].filter(e=>visible(e)&&!e.disabled&&!e.readOnly&&!e.value&&textish(e));if(!candidates.length)return false;const pwd=[...document.querySelectorAll('input[type="password"]')].find(visible);let field=candidates[0];if(pwd&&pwd.form){const scoped=candidates.filter(e=>e.form===pwd.form);if(scoped.length)field=scoped[0]}field.focus();return true})()`

// findPasswordFieldJS focuses the first visible password field. hasPasswordFieldJS
// is the read-only variant used to check whether the page is still a login
// form (no .focus(), no mutation — safe to call after submit to detect success).
const findPasswordFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const e=[...document.querySelectorAll('input[type="password"]')].find(e=>visible(e)&&!e.disabled&&!e.readOnly);if(!e)return false;e.focus();return true})()`
const hasPasswordFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};return [...document.querySelectorAll('input[type="password"]')].some(visible)})()`

// clickSubmitJS clicks the nearest submit control: a real submit input/button,
// or a button whose text reads like "войти"/"вход"/"кіру"/"login"/"sign in"
// (Russian, Kazakh, English — the three languages Platonus instances use).
const clickSubmitJS = `(()=>{const btn=document.querySelector('input[type="submit"],button[type="submit"]')||[...document.querySelectorAll('button,input[type="button"],a[role="button"]')].find(b=>/войти|вход|кіру|кіруі|логин|login|sign in/i.test(b.textContent||b.value||''));if(!btn)return false;btn.click();return true})()`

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
