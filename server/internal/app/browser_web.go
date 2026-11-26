package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/rauan/ziz/internal/browser"
	"github.com/rauan/ziz/internal/desktop"
	"github.com/rauan/ziz/internal/web"
)

const liveViewCookie = "ziz_browser_view"

type liveView struct {
	SessionID string
	// Resolve returns the current live browser.Session for this view (and
	// marks it recently used / not idle), or ok=false once it's gone. A
	// closure, not a stored *browser.Session, because the concrete session
	// behind an owner can be replaced between Issue and the person actually
	// opening the link minutes later — exactly what the two existing
	// callers (browser.Manager for web_task, the kino booking session cache)
	// already each do their own way.
	Resolve    func() (*browser.Session, bool)
	PaymentURL string
	Expires    time.Time
}

// ensureBrowserLinks lazily sets up the one-time live-view link plumbing
// (browserLinks/liveBySession/liveViewers). web_task's own local-Chrome path
// (startWebBrowser) and kino booking (kinobooking.go) each need this
// independently of the other — neither should silently lose live-view
// support just because the other is disabled or using Browserbase instead.
func (a *app) ensureBrowserLinks() error {
	if a.browserLinks != nil {
		return nil
	}
	if a.cfg.PublicURL == "" || len(a.cfg.SecretKey) != 32 {
		return errors.New("ZIZ_PUBLIC_URL and 32-byte ZIZ_SECRET_KEY are required for the live view")
	}
	links, err := web.NewOneTimeLink(a.cfg.SecretKey, 15*time.Minute)
	if err != nil {
		return err
	}
	a.browserLinks = links
	a.liveBySession = map[string]liveView{}
	a.liveViewers = map[string]liveView{}
	return nil
}

func (a *app) registerBrowserRoutes() {
	a.web.Handle("GET /s/{token}", a.handleBrowserLink)
	a.web.Handle("POST /s/redeem", a.handleBrowserRedeem)
	a.web.Handle("GET /s/view/{id}", a.handleBrowserView)
	a.web.Handle("GET /s/view/{id}/shot", a.handleBrowserShot)
	a.web.Handle("POST /s/view/{id}/action", a.handleBrowserAction)
	a.web.Handle("GET /s/view/{id}/pay", a.handleBrowserPayment)
}

func (a *app) handleBrowserLink(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	token := r.PathValue("token")
	tokenJSON, _ := json.Marshal(token)
	body := `<p>Открываю живой вид браузера Ziz…</p><script>fetch('/s/redeem',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({token:` + string(tokenJSON) + `})}).then(r=>{if(!r.ok)throw Error();return r.json()}).then(x=>location.replace('/s/view/'+x.id)).catch(()=>{document.body.innerHTML='<p>Ссылка уже использована или истекла. Попроси Ziz прислать новую.</p>'})</script>`
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
	web.WriteHTML(w, http.StatusOK, "ru", "Живой вид браузера Ziz", body)
}

func (a *app) handleBrowserRedeem(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var body struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, "invalid link", http.StatusBadRequest)
		return
	}
	sessionID, err := a.browserLinks.Consume(body.Token)
	if err != nil {
		http.Error(w, "expired link", http.StatusGone)
		return
	}
	a.liveMu.Lock()
	view, ok := a.liveBySession[sessionID]
	if ok && !view.Expires.After(a.now()) {
		delete(a.liveBySession, sessionID)
		ok = false
	}
	if ok {
		delete(a.liveBySession, sessionID)
	}
	a.liveMu.Unlock()
	if !ok || view.Resolve == nil {
		http.Error(w, "browser session expired", http.StatusGone)
		return
	}
	if _, stillLive := view.Resolve(); !stillLive {
		http.Error(w, "browser session expired", http.StatusGone)
		return
	}
	key := make([]byte, 32)
	if _, err = rand.Read(key); err != nil {
		http.Error(w, "unavailable", http.StatusInternalServerError)
		return
	}
	viewer := hex.EncodeToString(key)
	a.liveMu.Lock()
	for oldKey, oldView := range a.liveViewers {
		if !oldView.Expires.After(a.now()) {
			delete(a.liveViewers, oldKey)
		}
	}
	a.liveViewers[viewer] = view
	a.liveMu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: liveViewCookie, Value: viewer, Path: "/s/view/", MaxAge: 900, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = fmt.Fprintf(w, `{"id":%q}`, sessionID)
}

func (a *app) browserViewer(w http.ResponseWriter, r *http.Request) (liveView, *browser.Session, bool) {
	cookie, err := r.Cookie(liveViewCookie)
	if err != nil {
		return liveView{}, nil, false
	}
	a.liveMu.Lock()
	view, ok := a.liveViewers[cookie.Value]
	if ok && !view.Expires.After(a.now()) {
		delete(a.liveViewers, cookie.Value)
		ok = false
	}
	a.liveMu.Unlock()
	if !ok || view.SessionID != r.PathValue("id") || view.Resolve == nil {
		return liveView{}, nil, false
	}
	s, resolved := view.Resolve()
	return view, s, resolved
}

func (a *app) handleBrowserView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	view, _, ok := a.browserViewer(w, r)
	if !ok {
		http.Error(w, "ссылка истекла", http.StatusGone)
		return
	}
	idJSON, _ := json.Marshal(view.SessionID)
	payButton := ""
	if view.PaymentURL != "" {
		payButton = `<p><a class="pay" href="/s/view/` + view.SessionID + `/pay">Открыть оплату у себя</a></p>`
	}
	body := `<p class="warn">Вы управляете браузером Ziz. Не вводите здесь данные карты.</p><p class="hint">Вход, CAPTCHA и SMS-код вводите сами. Действия бронирования и записи сначала подтверди в чате с Ziz.</p>` + payButton + `
<div class="screen-wrap"><img id="screen" alt="Экран браузера"></div><div class="row"><input id="text" autocomplete="off" placeholder="Текст для текущего поля"><button id="send">Ввести</button></div><p id="status"></p>
<style>
body{max-width:720px!important;padding:0 16px!important}
h1{font-size:19px;font-weight:600;margin:0 0 14px}
.warn{background:#fff2cc;padding:12px 14px;border-radius:10px;font-weight:600;font-size:14px;margin:0 0 8px}
.hint{color:#666;font-size:14px;margin:0 0 14px}
.pay{display:inline-block;background:#1769aa;color:#fff;padding:12px 18px;border-radius:10px;text-decoration:none;font-weight:600;margin-bottom:14px}
.screen-wrap{background:#eee;border-radius:14px;overflow:hidden;border:1px solid #ddd;line-height:0}
#screen{width:100%;touch-action:none;display:block}
.row{display:flex;gap:8px;margin-top:12px}
input{font-size:16px;padding:12px 14px;flex:1;min-width:0;border:1px solid #ccc;border-radius:10px}
button{font-size:16px;padding:12px 20px;border:none;border-radius:10px;background:#1769aa;color:#fff;font-weight:600}
#status{color:#c0392b;margin-top:8px;font-size:14px;min-height:1.2em}
</style>
<script>const sid=` + string(idJSON) + `,img=document.getElementById('screen'),status=document.getElementById('status');function refresh(){img.src='/s/view/'+sid+'/shot?t='+Date.now()}setInterval(refresh,1800);refresh();async function act(a){status.textContent='';const r=await fetch('/s/view/'+sid+'/action',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify(a)});if(!r.ok){status.textContent=await r.text()}else{setTimeout(refresh,250)}}img.addEventListener('pointerup',e=>{const r=img.getBoundingClientRect();act({type:'click',x:Math.round((e.clientX-r.left)*1280/r.width),y:Math.round((e.clientY-r.top)*800/r.height)})});img.addEventListener('wheel',e=>{e.preventDefault();act({type:'scroll',x:Math.round(e.offsetX*1280/img.clientWidth),y:Math.round(e.offsetY*800/img.clientHeight),scroll_y:Math.round(e.deltaY)})},{passive:false});document.getElementById('send').onclick=()=>{const x=document.getElementById('text');if(x.value){act({type:'type',text:x.value});x.value=''}};document.getElementById('text').addEventListener('keydown',e=>{if(e.key==='Enter'){e.preventDefault();document.getElementById('send').click()}})</script>`
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'")
	web.WriteHTML(w, http.StatusOK, "ru", "Живой вид браузера Ziz", body)
}

func (a *app) handleBrowserShot(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, s, ok := a.browserViewer(w, r)
	if !ok {
		http.Error(w, "ссылка истекла", http.StatusGone)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	b, err := s.Screenshot(ctx)
	if err != nil {
		http.Error(w, "снимок экрана недоступен", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(b)
}

func (a *app) handleBrowserAction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, s, ok := a.browserViewer(w, r)
	if !ok {
		http.Error(w, "ссылка истекла", http.StatusGone)
		return
	}
	var in struct {
		Type    string `json:"type"`
		X       int    `json:"x"`
		Y       int    `json:"y"`
		Text    string `json:"text"`
		ScrollY int    `json:"scroll_y"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil || len(in.Text) > 2000 {
		http.Error(w, "invalid action", http.StatusBadRequest)
		return
	}
	var action desktop.Action
	switch in.Type {
	case "click":
		if in.X < 0 || in.X >= 1280 || in.Y < 0 || in.Y >= 800 {
			http.Error(w, "out of bounds", http.StatusBadRequest)
			return
		}
		action = desktop.Action{Type: "click", X: in.X, Y: in.Y}
	case "type":
		action = desktop.Action{Type: "type", Text: in.Text}
	case "scroll":
		action = desktop.Action{Type: "scroll", X: in.X, Y: in.Y, ScrollY: in.ScrollY}
	default:
		http.Error(w, "unsupported action", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if _, err := s.Do(ctx, liveBrowserActionJob(action)); err != nil {
		var pay *browser.PaymentBlockedError
		var irreversible *browser.IrreversibleBlockedError
		if errors.As(err, &pay) || errors.As(err, &irreversible) {
			http.Error(w, err.Error(), http.StatusConflict)
		} else {
			http.Error(w, "не удалось выполнить действие", http.StatusServiceUnavailable)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// liveBrowserActionJob records that the action came directly from the person
// in the live view. Session.Do still runs its payment preflight before this
// flag can permit an irreversible booking action.
func liveBrowserActionJob(action desktop.Action) desktop.Job {
	return desktop.Job{Kind: "step", Actions: []desktop.Action{action}, AllowIrreversible: true}
}

func (a *app) handleBrowserPayment(w http.ResponseWriter, r *http.Request) {
	view, _, ok := a.browserViewer(w, r)
	if !ok {
		http.Error(w, "ссылка истекла", http.StatusGone)
		return
	}
	if view.PaymentURL == "" || !browser.CanOpenPaymentURL(view.PaymentURL) {
		http.Error(w, "эту страницу нельзя открыть отдельно", http.StatusNotFound)
		return
	}
	http.Redirect(w, r, view.PaymentURL, http.StatusSeeOther)
}
