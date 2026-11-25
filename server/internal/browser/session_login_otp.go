package browser

import (
	"context"
	"encoding/json"
)

// describeInputsJS summarizes the current page for diagnostics when
// SubmitPhoneLogin/SubmitOTPCode find nothing, to see why without a human
// opening devtools: every visible input (type/placeholder/name/id/maxlength),
// how many iframes exist (if nonzero, the real form may be inside one —
// document.querySelectorAll here only sees the top frame's own DOM, which
// this method deliberately doesn't try to reach into — would need CDP
// execution-context plumbing this package doesn't have yet), the text of up
// to 20 visible clickable controls (button/role=button/a — e.g. a "Купить"
// that needs clicking before any login form appears at all), and a count of
// elements whose class hints at being a seat-map cell, to tell "no login form
// anywhere" apart from "login form is one click away, behind the seat map".
const describeInputsJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const inputs=[...document.querySelectorAll('input')].filter(visible).map(e=>({type:e.getAttribute('type')||'text',placeholder:e.getAttribute('placeholder')||'',name:e.getAttribute('name')||'',id:e.getAttribute('id')||'',maxlength:e.getAttribute('maxlength')||''}));const buttons=[...document.querySelectorAll('button,[role="button"],a')].filter(visible).map(e=>(e.textContent||'').trim()).filter(t=>t&&t.length<40).slice(0,20);const seatish=document.querySelectorAll('[class*="seat" i]').length;return JSON.stringify({inputs,buttons,seatish,iframes:document.querySelectorAll('iframe').length,url:location.href})})()`

// DescribeVisibleInputs is a read-only diagnostic (never used for control
// flow) returning a JSON summary of visible <input> elements and iframe
// count on the current page — see describeInputsJS.
func (s *Session) DescribeVisibleInputs(ctx context.Context) (string, error) {
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": describeInputsJS, "returnByValue": true})
	if err != nil {
		return "", err
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err
	}
	return out.Result.Value, nil
}

// findPhoneFieldJS focuses a visible phone-number input. Unlike
// findLoginFieldJS's email+password forms (session_script.go), a phone-only
// login form has no password field to anchor against, so this scores every
// visible, enabled input by type/placeholder/name/id/inputmode/autocomplete
// against phone-ish vocabulary (Russian "телефон"/"номер", English "phone",
// type="tel") and focuses the best match.
const findPhoneFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const bad=['password','hidden','checkbox','radio','submit','button','file','image','reset'];const scored=[...document.querySelectorAll('input')].filter(e=>visible(e)&&!e.disabled&&!e.readOnly).map(e=>{const type=(e.getAttribute('type')||'text').toLowerCase();if(bad.includes(type))return{e,score:-1};const hay=[type,e.getAttribute('placeholder'),e.getAttribute('name'),e.getAttribute('id'),e.getAttribute('inputmode'),e.getAttribute('autocomplete')].filter(Boolean).join(' ').toLowerCase();let score=0;if(type==='tel')score+=3;if(/phone|tel|телефон|номер/.test(hay))score+=2;return{e,score}}).filter(c=>c.score>0).sort((a,b)=>b.score-a.score);if(!scored.length)return false;scored[0].e.focus();return true})()`

// findOTPFieldJS focuses a visible, empty, short numeric-ish input for the
// one-time code — same scoring idea as findPhoneFieldJS but for "код"/"otp"/
// "sms"/"смс" vocabulary and a short maxlength, restricted to empty fields so
// it never re-matches the already-filled phone input still on the page.
const findOTPFieldJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const bad=['password','hidden','checkbox','radio','submit','button','file','image','reset'];const scored=[...document.querySelectorAll('input')].filter(e=>visible(e)&&!e.disabled&&!e.readOnly&&!e.value).map(e=>{const type=(e.getAttribute('type')||'text').toLowerCase();if(bad.includes(type))return{e,score:-1};const hay=[type,e.getAttribute('placeholder'),e.getAttribute('name'),e.getAttribute('id'),e.getAttribute('inputmode'),e.getAttribute('autocomplete')].filter(Boolean).join(' ').toLowerCase();let score=0;if(/code|код|otp|sms|смс/.test(hay))score+=2;if(type==='tel'||type==='number')score+=1;const maxlen=parseInt(e.getAttribute('maxlength')||'0',10);if(maxlen>=4&&maxlen<=6)score+=2;return{e,score}}).filter(c=>c.score>0).sort((a,b)=>b.score-a.score);if(!scored.length)return false;scored[0].e.focus();return true})()`

// clickLoginEntryJS clicks a persistent header login/account control — used
// only when SubmitPhoneLogin can't find a phone field already visible on the
// current page, on the assumption the site (like most) keeps a "Войти" entry
// point in the header rather than only inside checkout. UNVERIFIED: the real
// trigger was never inspected (HAR captures network traffic, not markup) —
// if this picks nothing or the wrong element, SubmitPhoneLogin just returns
// false and the caller surfaces that as an error to fix against the real DOM.
const clickLoginEntryJS = `(()=>{const visible=e=>{const s=getComputedStyle(e),r=e.getBoundingClientRect();return s.display!=="none"&&s.visibility!=="hidden"&&r.width>0&&r.height>0};const btn=[...document.querySelectorAll('a,button,span,div[role="button"]')].find(b=>{if(!visible(b))return false;const t=(b.textContent||'').trim();return t.length>0&&t.length<40&&/войти|вход|кіру|личный кабинет|профиль|login|sign in/i.test(t)});if(!btn)return false;btn.click();return true})()`

// clickActionJS clicks the nearest submit-like control: a real submit
// input/button, or one whose text reads like a call to action in Russian,
// Kazakh or English — broader than clickSubmitJS (session_script.go, tuned
// to Platonus' email+password wording) since a phone/OTP form's button
// wording varies more ("отправить код", "получить код", "подтвердить", ...).
const clickActionJS = `(()=>{const btn=document.querySelector('input[type="submit"],button[type="submit"]')||[...document.querySelectorAll('button,input[type="button"],a[role="button"]')].find(b=>/отправить|получить код|войти|вход|кіру|продолжить|далее|подтвердить|confirm|continue|submit|send|get code/i.test(b.textContent||b.value||''));if(!btn)return false;btn.click();return true})()`

// SubmitPhoneLogin drives the real page to request a login code — typing the
// phone number via a genuine keyboard-input CDP command (Input.insertText,
// never a hand-built fetch()) and clicking a real button, so the page's own
// JS — including any anti-bot check it runs on submit, like Cloudflare
// Turnstile — sees a normal form interaction instead of a crafted HTTP
// request. This does NOT guarantee passing such a check: Cloudflare also
// fingerprints headless+CDP automation independent of how the interaction
// looks, and the exact markup here was never inspected directly, only
// ticketon.kz's network traffic (via HAR) — see docs/architecture/ticketon.md.
func (s *Session) SubmitPhoneLogin(ctx context.Context, phone string) (bool, error) {
	found, err := s.evalBool(ctx, findPhoneFieldJS)
	if err != nil {
		return false, err
	}
	if !found {
		marker := s.markPage()
		clickedEntry, err := s.evalBool(ctx, clickLoginEntryJS)
		if err != nil {
			return false, err
		}
		if !clickedEntry {
			return false, nil
		}
		if err := s.waitForPageIdle(ctx, marker); err != nil {
			return false, err
		}
		found, err = s.evalBool(ctx, findPhoneFieldJS)
		if err != nil || !found {
			return false, err
		}
	}
	if _, err := s.call(ctx, "Input.insertText", map[string]any{"text": phone}); err != nil {
		return false, err
	}
	marker := s.markPage()
	clicked, err := s.evalBool(ctx, clickActionJS)
	if err != nil || !clicked {
		return false, err
	}
	return true, s.waitForPageIdle(ctx, marker)
}

// SubmitOTPCode drives the real page to submit the one-time code, same
// reasoning as SubmitPhoneLogin. Whether the code was actually accepted is
// NOT this method's return value — a wrong code still "submits" fine from
// the page's perspective; the caller (ticketon.Client.VerifyOTP) checks the
// session_id cookie afterward instead.
func (s *Session) SubmitOTPCode(ctx context.Context, code string) (bool, error) {
	found, err := s.evalBool(ctx, findOTPFieldJS)
	if err != nil || !found {
		return false, err
	}
	if _, err := s.call(ctx, "Input.insertText", map[string]any{"text": code}); err != nil {
		return false, err
	}
	marker := s.markPage()
	clicked, err := s.evalBool(ctx, clickActionJS)
	if err != nil || !clicked {
		return false, err
	}
	return true, s.waitForPageIdle(ctx, marker)
}
