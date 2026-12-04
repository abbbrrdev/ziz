package app

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/usage"
)

// incomingPollVote resolves a vote on a native poll Ziz created for a
// personal show_options card and feeds the chosen option back to the agent
// exactly as if the person had typed it (see internal/rich).
func (a *app) incomingPollVote(d *dispatcher, r router, handle, nativeID string, optionHashes [][]byte, identities ...string) {
	if a.actions == nil || !a.allowed(d, r, handle, "", identities) {
		return
	}
	acts, err := a.actions.ResolveNativePoll(nativeID, handle, "", "", optionHashes)
	if err != nil || len(acts) == 0 {
		return
	}
	if a.handleOAuthNoticeAction(d.ctx, r, handle, acts[0]) {
		return
	}
	a.incoming(d, r, handle, a.resolveAction(d.ctx, acts[0]), identities...)
}

func (a *app) agentGroupActions() (*groupManager, bool) {
	a.groupMu.Lock()
	defer a.groupMu.Unlock()
	return a.groupManager, a.groupManager != nil
}

// allowed applies the access mode and sends an initial welcome or a policy
// update before any normal message reaches the agent.
func (a *app) allowed(d *dispatcher, r router, handle, text string, identities []string) bool {
	result := a.allowIncoming(d.ctx, r, handle, text, identities)
	if !result.allowed {
		return false
	}
	if result.fresh {
		a.showOnboarding(d.ctx, r, handle)
		return false
	}
	return !a.maybeShowPrivacyUpdate(d.ctx, r, handle)
}

// incoming applies the allow-list and hands a message to the dispatcher.
// On a first contact with an unknown city, Ziz also offers the location button.
func (a *app) incoming(d *dispatcher, r router, handle, text string, identities ...string) {
	a.incomingNamed(d, r, handle, text, "", identities...)
}

// incomingNamed keeps a Telegram first name only for the waitlist. It never
// enters chat history or an LLM prompt.
func (a *app) incomingNamed(d *dispatcher, r router, handle, text, name string, identities ...string) {
	if a.handleOnboardingOperator(d.ctx, r, handle, handle, text) {
		return
	}
	// A business Ziz is writing to on someone's behalf answered — hand it to that person's conversation.
	if t, ok := a.outreach.Incoming(handle, identities, text); ok {
		a.log.Info("business reply", "chat", t.ID, "business", t.Business, "owner", t.Owner, "len", len(text))
		businessText := text
		if n := len(t.Messages); n > 0 {
			businessText = t.Messages[n-1].Text // test-mode "N:" routing already stripped its prefix
		}
		if a.rfqManager != nil && a.rfqManager.HandleOutreach(d.ctx, t.ID, businessText) {
			return
		}
		if a.orderFlow != nil && a.orderFlow.venueReply(d.ctx, t, businessText) {
			return
		}
		if a.tasks != nil {
			if tk, ok := a.tasks.FindByLink(task.LinkOutreach, t.ID); ok {
				a.advanceTask(d.ctx, d, tk.ID, fmt.Sprintf("заведение «%s» ответило в WhatsApp (переписка %s): «%s»", t.Business, t.ID, strings.TrimSpace(text)))
				return
			}
		}
		d.dispatchSystem(t.Owner, t.Owner, fmt.Sprintf("[Заведение «%s» ответило в WhatsApp (переписка %s): «%s»\n"+
			"Это написал администратор, не я. Действуй по правилам брони: подтвердили — сообщи мне и закрой переписку; "+
			"меняют условия (время, депозит, предоплата) — обязательно напиши мне, что именно они просят (сумму и реквизиты как прислали), и спроси меня; "+
			"сам никогда не плати и не соглашайся на оплату; простое уточнение — ответь им сам через business_reply.]",
			t.Business, t.ID, strings.TrimSpace(text)))
		return
	}
	if a.actions != nil {
		if act, err := a.actions.ResolveNumber(handle, "", "", text); err == nil {
			if a.handleOAuthNoticeAction(d.ctx, r, handle, act) {
				return
			}
			text = a.resolveAction(d.ctx, act)
		} else if act, err := a.actions.ResolveWord(handle, "", "", text); err == nil {
			if a.handleOAuthNoticeAction(d.ctx, r, handle, act) {
				return
			}
			text = a.resolveAction(d.ctx, act)

		}
	}
	if a.handleOnboardingText(d.ctx, r, handle, text, name) {
		return
	}
	if !a.allowed(d, r, handle, text, identities) {
		return
	}
	if a.orderFlow != nil && (a.orderFlow.privateMessage(d.ctx, handle, text) || a.orderFlow.chatMessage(d.ctx, handle, handle, text, true)) {
		return
	}
	if a.photoPairs != nil {
		paired, stale := a.photoPairs.take(handle)
		if stale != nil {
			stale("")
		}
		if paired != nil {
			if isPhotoFollowupGreeting(text) {
				// A greeting starts a chat turn, not a caption for the photo.
				paired("")
			} else {
				paired(strings.TrimSpace(text))
				return
			}
		}
		_, delayedText, _ := a.photoPairs.takeText(handle)
		if delayedText != nil {
			delayedText()
		}
		if a.photos != nil && photoReferenceText(text) {
			previous := a.photoPairs.holdText(handle, text, func() {
				a.processIncomingText(d, r, handle, text, identities...)
			})
			if previous != nil {
				previous()
			}
			return
		}
	}
	a.processIncomingText(d, r, handle, text, identities...)
}

func (a *app) processIncomingText(d *dispatcher, r router, handle, text string, identities ...string) {
	// A channel with no native forward signal (iMessage) — the person typed
	// the marker themselves, see explicitForwardText. Telegram and personal
	// WhatsApp detect a forward in their own protocol and call
	// incomingForwarded directly, before this shared text path.
	if content, ok := explicitForwardText(text); ok {
		a.incomingForwarded(d, r, handle, content, identities...)
		return
	}
	if mode, ok := voiceReplyCommand(text); ok {
		lang := a.userLang(handle)
		if err := a.store.SetVoiceReplies(handle, mode); err != nil {
			a.log.Error("save voice reply preference", "from", handle, "err", err)
			_ = r.Send(d.ctx, handle, i18n.T(lang, "voice.save_preference_failed"))
			return
		}
		if mode == "on" {
			_ = r.Send(d.ctx, handle, i18n.T(lang, "voice.replying_with_voice"))
		} else {
			_ = r.Send(d.ctx, handle, i18n.T(lang, "voice.replying_with_text"))
		}
		return
	}
	if a.routeTicketOwner(d.ctx, r, handle, text) {
		return
	}
	if a.mobile != nil && isLogoutCommand(text) {
		lang := a.userLang(handle)
		n, err := a.mobile.auth.RevokeAllForHandle(handle)
		if a.mobile.push != nil {
			_, _ = a.mobile.push.DeleteOwner(handle)
		}
		if err != nil {
			_ = r.Send(d.ctx, handle, i18n.T(lang, "mobile.logout_failed"))
		} else if n == 0 {
			_ = r.Send(d.ctx, handle, i18n.T(lang, "mobile.logout_not_signed_in"))
		} else {
			_ = r.Send(d.ctx, handle, i18n.T(lang, "mobile.logout_done"))
		}
		return
	}
	// «связать 482913» / «помогать 482913»: a code from the Ziz app on a computer
	if m := linkRe.FindStringSubmatch(strings.TrimSpace(text)); m != nil && a.desktop != nil {
		a.linkComputer(d, handle, strings.ToLower(m[1]), m[2])
		return
	}
	// A clean "1"–"8" reply, or a да/нет reply to a confirm card (Telegram
	// and iMessage can use this too, but it matters mainly for WhatsApp,
	// which has no buttons).
	if a.actions != nil {
		if act, err := a.actions.ResolveNumber(handle, "", "", text); err == nil {
			if a.handleOAuthNoticeAction(d.ctx, r, handle, act) {
				return
			}
			text = a.resolveAction(d.ctx, act)
		} else if act, err := a.actions.ResolveWord(handle, "", "", text); err == nil {
			if a.handleOAuthNoticeAction(d.ctx, r, handle, act) {
				return
			}
			text = a.resolveAction(d.ctx, act)

		}
	}
	if a.myData != nil && a.myData.HandleText(d.ctx, handle, text) {
		return
	}
	if a.photos != nil && a.photos.HandlePersonal(d.ctx, handle, text) {
		return
	}
	if u := a.store.User(handle, 0); u.City == 0 && len(u.History) == 0 {
		d.offerLocation.Store(handle, true)
	}
	a.log.Info("message", "from", handle, "len", len(text))
	d.dispatch(handle, handle, text)
}

// incomingLocation turns a shared geo point into a city. Only the city is
// stored — never the coordinates.
func (a *app) incomingLocation(d *dispatcher, r router, handle string, lat, lon float64, identities ...string) {
	if !a.allowed(d, r, handle, "", identities) {
		return
	}
	d.offerLocation.Delete(handle)
	city, km, ok := kino.NearestCity(lat, lon, 80)
	if a.orderFlow != nil && a.orderFlow.locationShared(d.ctx, handle, lat, lon) {
		if ok {
			_ = a.store.SetCity(handle, city.ID)
		}
		return // the branch list, nearest first, is the answer
	}
	if !ok {
		a.log.Info("location: no kino.kz city nearby", "from", handle, "km", int(km))
		d.dispatchSystem(handle, handle, "[Я отправил геолокацию, но рядом нет городов, которые ты знаешь. Скажи это коротко и по-дружески.]")
		return
	}
	if err := a.store.SetCity(handle, city.ID); err != nil {
		a.log.Error("save city", "err", err)
	}
	a.log.Info("location → city", "from", handle, "city", city.Name)
	d.dispatchSystem(handle, handle, "[Я отправил геолокацию — система определила мой город: "+city.Name+
		". Коротко подтверди и предложи, чем помочь рядом.]")
}

// incomingVoice transcribes a voice note or audio file and hands the
// recognized text to the agent as a bracketed note (same pattern as
// incomingLocation), so Ziz can hedge if the transcription looks shaky.
// The caller must already have checked the audio's duration — this always
// downloads-free bytes straight into memory and never writes them to disk.
func (a *app) incomingVoice(d *dispatcher, r router, handle string, audio []byte, mime string, identities ...string) {
	a.incomingVoiceDuration(d, r, handle, audio, mime, 0, identities...)
}

func (a *app) incomingVoiceDuration(d *dispatcher, r router, handle string, audio []byte, mime string, duration time.Duration, identities ...string) {
	if !a.allowed(d, r, handle, "", identities) {
		return
	}
	if a.speech == nil {
		a.log.Info("voice: speech-to-text unavailable (no OPENAI_API_KEY)", "from", handle)
		d.dispatchSystem(handle, handle, "[Я отправил голосовое, но у Ziz сейчас нет доступа к распознаванию речи. "+
			"Вежливо скажи, что голосовые пока не понимаешь, и попроси написать текстом.]")
		return
	}

	stop := showTyping(d.ctx, r, handle)
	text, err := a.speech.Transcribe(d.ctx, audio, mime)
	stop()
	if err != nil {
		a.log.Error("transcribe", "from", handle, "err", err)
		d.dispatchSystem(handle, handle, "[Я отправил голосовое, но распознать не получилось — технический сбой у Ziz. "+
			"Вежливо попроси написать текстом или прислать ещё раз.]")
		return
	}
	a.recordUsage(usage.With(d.ctx, handle, usage.FeatureSTT), usage.Event{Provider: "openai", Model: a.speech.Model, Requests: 1, AudioSeconds: duration.Seconds()})
	text = strings.TrimSpace(text)
	if text == "" {
		d.dispatchSystem(handle, handle, "[Я отправил голосовое, но там, кажется, не было разборчивой речи (тишина или шум). "+
			"Спроси, что я хотел сказать, или попроси написать текстом.]")
		return
	}
	if _, ok := voiceReplyCommand(text); ok {
		a.processIncomingText(d, r, handle, text, identities...)
		return
	}
	a.log.Info("message", "channel", "voice", "from", handle, "len", len(text))
	d.voiceNext.Store(handle, true)
	d.dispatchSystem(handle, handle, "[Голосовое сообщение, распознано автоматически (язык определяется сам, текст может быть неточным): «"+text+"»]")
}

var linkRe = regexp.MustCompile(`(?i)^(связать|привязать|link|помогать|помочь)\s*:?\s*(\d{6})$`)

// isLogoutCommand is a deterministic, no-model-fallback phrase match (like
// voiceReplyCommand above) — covers ru/kk/en so it isn't Russian-only by
// accident, since nothing instructs a person to type the exact phrase in
// their own language (unlike, say, onboarding's waitlist prompt).
func isLogoutCommand(text string) bool {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "выйди из приложения", "қолданбадан шық", "log out of the app", "log me out":
		return true
	default:
		return false
	}
}

func trim(s string, n int) string {
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n]) + "…"
}

// isPhotoFollowupGreeting distinguishes a standalone greeting from a photo
// caption, preserving the existing pairing behavior for photo requests.
func isPhotoFollowupGreeting(text string) bool {
	switch strings.Trim(strings.ToLower(strings.TrimSpace(text)), " \t\r\n.,!?…") {
	case "привет", "здравствуй", "здравствуйте", "добрый день", "доброе утро", "добрый вечер", "сәлем", "сәлеметсіз бе", "hello", "hi", "hey":
		return true
	}
	return false
}
