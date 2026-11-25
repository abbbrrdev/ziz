package browser

import (
	"context"
	"encoding/json"
	"fmt"
)

// FetchResponse is what the in-page fetch in FetchJSON observed.
type FetchResponse struct {
	OK     bool   `json:"ok"`
	Status int    `json:"status"`
	Body   string `json:"body"`
}

// FetchJSON runs fetch(url, ...) from inside the page currently loaded in s,
// rather than issuing the HTTP request from Go. That matters for a site that
// requires login: the browser already attaches its own session cookies to a
// same-origin fetch, so a caller only needs to supply headers that aren't
// cookie-based (e.g. an Authorization bearer token found via FindStoredJWT).
// body, if non-nil, is JSON-encoded and sent with Content-Type application/json
// unless headers already sets one.
//
// Arguments are passed to the page as a JSON object literal embedded directly
// in the evaluated script (Go's encoding/json already escapes everything that
// would otherwise break out of that literal) — never by interpolating raw
// strings into JS source.
func (s *Session) FetchJSON(ctx context.Context, method, url string, headers map[string]string, body any) (FetchResponse, error) {
	var bodyJSON json.RawMessage
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return FetchResponse{}, err
		}
		bodyJSON = b
		if headers == nil {
			headers = map[string]string{}
		}
		if _, ok := headers["Content-Type"]; !ok {
			headers["Content-Type"] = "application/json"
		}
	}
	args, err := json.Marshal(struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body,omitempty"`
	}{Method: method, URL: url, Headers: headers, Body: bodyJSON})
	if err != nil {
		return FetchResponse{}, err
	}
	expr := `(async()=>{const a=` + string(args) + `;try{const res=await fetch(a.url,{method:a.method,headers:a.headers,body:a.body!==undefined?JSON.stringify(a.body):undefined,credentials:'same-origin'});const t=await res.text();return JSON.stringify({ok:res.ok,status:res.status,body:t})}catch(e){return JSON.stringify({ok:false,status:0,body:String(e&&e.message||e)})}})()`

	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true})
	if err != nil {
		return FetchResponse{}, err
	}
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
		ExceptionDetails json.RawMessage `json:"exceptionDetails,omitempty"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return FetchResponse{}, err
	}
	if out.ExceptionDetails != nil {
		return FetchResponse{}, fmt.Errorf("browser: fetch failed: %s", out.ExceptionDetails)
	}
	var fr FetchResponse
	if err := json.Unmarshal([]byte(out.Result.Value), &fr); err != nil {
		return FetchResponse{}, err
	}
	return fr, nil
}

// findStoredJWTJS scans localStorage and sessionStorage for a string shaped
// like a JSON Web Token (always starts with "eyJ", the base64 of {"). This is
// a heuristic, not a lookup by a known key name — different sites store their
// token under different keys, and this one wasn't written against this
// particular site's source. If it comes back empty, the real key may need a
// one-time adjustment once a live session is available to inspect.
const findStoredJWTJS = `(()=>{const isJWT=v=>typeof v==='string'&&/^eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(v);for(const store of [localStorage,sessionStorage]){for(let i=0;i<store.length;i++){const k=store.key(i);const v=store.getItem(k);if(isJWT(v))return v;if(typeof v==='string'&&v.length<4096){try{const parsed=JSON.parse(v);const scan=o=>{if(!o||typeof o!=='object')return null;for(const val of Object.values(o)){if(isJWT(val))return val;if(val&&typeof val==='object'){const r=scan(val);if(r)return r}}return null};const found=scan(parsed);if(found)return found}catch(e){}}}}return ''})()`

// FindStoredJWT looks for a JWT-shaped access token in the page's
// localStorage/sessionStorage (see findStoredJWTJS). Returns "" (not an
// error) if none was found — the caller should treat that as "not logged in
// (or token stored somewhere this heuristic doesn't look)".
func (s *Session) FindStoredJWT(ctx context.Context) (string, error) {
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": findStoredJWTJS, "returnByValue": true})
	if err != nil {
		return "", err
	}
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err
	}
	return out.Result.Value, nil
}

// Cookie reads one non-HttpOnly cookie's value from the page's own
// document.cookie — needed for a double-submit CSRF header (the server sets
// the cookie, the page is expected to read it back and echo it as a header
// on the next request; ticketon.kz's checkout does exactly this with
// csrf_token/X-CSRF-Token). Returns "" (not an error) if the cookie isn't
// set, same convention as FindStoredJWT. name is passed as a JSON-encoded
// literal, never interpolated as raw JS source.
func (s *Session) Cookie(ctx context.Context, name string) (string, error) {
	nameJSON, err := json.Marshal(name)
	if err != nil {
		return "", err
	}
	expr := fmt.Sprintf(`(n=>{const m=document.cookie.match(new RegExp('(?:^|; )'+n.replace(/[.*+?^${}()|[\]\\]/g,'\\$&')+'=([^;]*)'));return m?decodeURIComponent(m[1]):''})(%s)`, nameJSON)
	b, err := s.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true})
	if err != nil {
		return "", err
	}
	var out struct {
		Result struct {
			Value string `json:"value"`
		} `json:"result"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return "", err
	}
	return out.Result.Value, nil
}
