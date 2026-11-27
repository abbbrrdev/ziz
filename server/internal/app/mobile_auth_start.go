package app

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/httpx"
	"github.com/rauan/ziz/internal/i18n"
)

const mobileDeliveryQueueSize = 128
const mobileDeliveryTimeout = 10 * time.Second

// All authentication responses wait at least this long, independent of lookup or storage.
const mobileAuthMinimumTime = 75 * time.Millisecond

type mobileAuthJob struct {
	input   string
	barrier chan struct{}
}
type mobileAuthDelivery struct {
	jobs chan mobileAuthJob
	ctx  context.Context
}

// startMobileAuthDelivery starts one worker: code issuance and delivery stay ordered,
// including when several aliases resolve to the same owner.
func (a *app) startMobileAuthDelivery(ctx context.Context, wg *sync.WaitGroup) {
	q := &mobileAuthDelivery{jobs: make(chan mobileAuthJob, mobileDeliveryQueueSize), ctx: ctx}
	a.mobile.authDelivery = q
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case job := <-q.jobs:
				if job.barrier != nil {
					close(job.barrier)
					continue
				}
				a.deliverMobileCode(ctx, job.input)
			}
		}
	}()
}

func (a *app) deliverMobileCode(parent context.Context, input string) {
	ctx, cancel := context.WithTimeout(parent, mobileDeliveryTimeout)
	defer cancel()
	handle, _, found := a.resolveMobileHandle(ctx, input)
	if !found {
		return
	}
	// A separate owner limit prevents aliases from bypassing the input limit.
	if ok, err := a.mobile.auth.AllowCanonicalAuth("start", handle); err != nil || !ok {
		return
	}
	code, err := a.mobile.auth.IssueCode(handle)
	if err != nil {
		a.log.Warn("mobile auth code issue failed")
		return
	}
	if err := a.mobile.router.Send(ctx, handle, i18n.T(a.userLang(handle), "mobile.code_text", code)); err != nil {
		a.log.Warn("mobile auth code delivery failed")
	}
}

func waitMobileAuthMinimum(start time.Time) {
	if wait := mobileAuthMinimumTime - time.Since(start); wait > 0 {
		time.Sleep(wait)
	}
}

func (a *app) handleMobileAuthStart(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	defer waitMobileAuthMinimum(started)
	lang := a.mobileLang(r)
	var in struct {
		Handle string `json:"handle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Handle) == "" {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.auth_handle_required"))
		return
	}
	normalized := config.NormalizeHandle(in.Handle)
	if normalized == "" {
		normalized = strings.ToLower(strings.TrimSpace(in.Handle))
	}
	ok, err := a.mobile.auth.AllowAuthAttempt("start", httpx.ClientIP(r), normalized)
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error"))
		return
	}
	if !ok {
		writeMobileError(w, http.StatusTooManyRequests, i18n.T(lang, "mobile.too_many_code_requests"))
		return
	}
	// Queue overflow and cancellation have the same response for every handle.
	if q := a.mobile.authDelivery; q != nil {
		select {
		case <-q.ctx.Done():
		case q.jobs <- mobileAuthJob{input: normalized}:
		default:
		}
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true, "channel": ""})
}

func (a *app) handleMobileAuthVerify(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	defer waitMobileAuthMinimum(started)
	lang := a.mobileLang(r)
	var in struct{ Handle, Code string }
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Handle) == "" || strings.TrimSpace(in.Code) == "" {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.auth_credentials_required"))
		return
	}
	normalized := config.NormalizeHandle(in.Handle)
	if normalized == "" {
		normalized = strings.ToLower(strings.TrimSpace(in.Handle))
	}
	ok, err := a.mobile.auth.AllowAuthAttempt("verify", httpx.ClientIP(r), normalized)
	if err != nil || !ok {
		writeMobileError(w, http.StatusUnauthorized, i18n.T(lang, "mobile.code_wrong"))
		return
	}
	handle, _, found := a.resolveMobileHandle(r.Context(), normalized)
	// Unknown identifiers go through the same code verification path.
	if !found {
		handle = a.mobile.auth.UnknownAuthHandle(normalized)
	}
	allowed, limitErr := a.mobile.auth.AllowCanonicalAuth("verify", handle)
	verifyHandle := handle
	if !allowed || limitErr != nil {
		verifyHandle = a.mobile.auth.UnknownAuthHandle(normalized)
	}
	verifyErr := a.mobile.auth.VerifyCode(verifyHandle, strings.TrimSpace(in.Code))
	if !found || !allowed || limitErr != nil || verifyErr != nil {
		writeMobileError(w, http.StatusUnauthorized, i18n.T(lang, "mobile.code_wrong"))
		return
	}
	token, err := a.mobile.auth.IssueToken(handle)
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.technical_error_retry"))
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]string{"token": token, "name": mobileDisplayName(handle)})
}
