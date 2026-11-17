package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/usage"
)

const inviteWaitlistText = "Ziz сейчас в закрытом тесте. Оставь заявку — напишу, когда будет место."

type accessResult struct {
	allowed bool
	fresh   bool
}

// allowIncoming applies the configured access mode. It owns all admission
// side effects so a retried messenger update cannot create a second user.
func (a *app) allowIncoming(ctx context.Context, r router, handle, text string, identities []string) accessResult {
	if a.onboarding == nil {
		if a.cfg.Allowed(append([]string{handle}, identities...)...) {
			return accessResult{allowed: true}
		}
		a.closedTestReply(ctx, r, handle)
		return accessResult{}
	}
	if _, known := a.onboarding.User(handle); known {
		return accessResult{allowed: true}
	}

	mode := a.cfg.Access
	if mode == "" {
		mode = "allowlist"
	}
	switch mode {
	case "allowlist":
		if !a.cfg.Allowed(append([]string{handle}, identities...)...) {
			a.closedTestReply(ctx, r, handle)
			return accessResult{}
		}
		// Existing named contacts are a migration, not a new signup. An empty
		// old allow-list means the previous configuration was effectively open,
		// so its first contacts do get the new introduction.
		if a.explicitlyAllowed(handle, identities) {
			if _, err := a.onboarding.Legacy(handle, a.cfg.PrivacyVersion, a.now()); err != nil {
				a.log.Warn("onboarding: migrate allowlist user", "err", err)
			}
			return accessResult{allowed: true}
		}
		user, fresh, err := a.admitOpen(handle)
		if err != nil {
			a.log.Warn("onboarding: admit unlisted legacy-open user", "err", err)
			return accessResult{}
		}
		if fresh {
			a.recordNewUser(ctx, user)
		}
		return accessResult{allowed: true, fresh: fresh}
	case "invite":
		if code, ok := inviteCode(text); ok {
			user, fresh, err := a.onboarding.Redeem(handle, code, a.cfg.InvitesPerUser, a.now())
			if err == nil {
				if fresh {
					a.recordNewUser(ctx, user)
				}
				return accessResult{allowed: true, fresh: fresh}
			}
			if !errors.Is(err, onboarding.ErrInvalidCode) {
				a.log.Warn("onboarding: redeem invite", "err", err)
			}
			_ = r.Send(ctx, handle, "Код не подошёл. "+inviteWaitlistText)
			return accessResult{}
		}
		a.offerWaitlist(ctx, r, handle)
		return accessResult{}
	case "open":
		user, fresh, admitted, err := a.onboarding.AdmitOpen(handle, a.cfg.NewUsersPerDay, a.cfg.Location, a.cfg.InvitesPerUser, a.now())
		if err != nil {
			a.log.Warn("onboarding: admit open user", "err", err)
			_ = r.Send(ctx, handle, "Не получилось открыть доступ. Попробуй чуть позже.")
			return accessResult{}
		}
		if !admitted {
			_ = r.Send(ctx, handle, "На сегодня новые места закончились. "+inviteWaitlistText)
			return accessResult{}
		}
		if fresh {
			a.recordNewUser(ctx, user)
		}
		return accessResult{allowed: true, fresh: fresh}
	default:
		a.log.Warn("onboarding: unsupported access mode", "mode", mode)
		return accessResult{}
	}
}

func (a *app) admitOpen(handle string) (onboarding.User, bool, error) {
	// A permissive legacy configuration must retain its old behaviour; its
	// implicit open mode intentionally does not impose the new explicit-open cap.
	user, fresh, _, err := a.onboarding.AdmitOpen(handle, int(^uint(0)>>1), a.cfg.Location, a.cfg.InvitesPerUser, a.now())
	return user, fresh, err
}

func (a *app) explicitlyAllowed(handle string, identities []string) bool {
	if len(a.cfg.AllowedHandles) == 0 {
		return false
	}
	for _, id := range append([]string{handle}, identities...) {
		if a.cfg.AllowedHandles[config.NormalizeHandle(id)] {
			return true
		}
	}
	return false
}

func (a *app) closedTestReply(ctx context.Context, r router, handle string) {
	a.log.Info("not admitted", "handle", handle)
	_ = r.Send(ctx, handle, "Привет! Я Ziz, сейчас в закрытом тесте 🔒\nТвой id: "+handle+"\nПопроси создателя добавить его в список.")
}

// inviteCode accepts only a standalone Ziz-shaped code. Ordinary messages in
// invite mode continue to receive the waitlist card instead of "bad code".
func inviteCode(text string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 2 && strings.EqualFold(fields[0], "/start") {
		fields = fields[1:]
	}
	if len(fields) != 1 {
		return "", false
	}
	code := strings.ToLower(fields[0])
	if len(code) != 17 || !strings.HasPrefix(code, "z") {
		return "", false
	}
	for _, r := range code[1:] {
		if !unicode.Is(unicode.ASCII_Hex_Digit, r) {
			return "", false
		}
	}
	return code, true
}

func (a *app) recordNewUser(ctx context.Context, user onboarding.User) {
	if user.Source != onboarding.SourceInvite && user.Source != onboarding.SourceWaitlist && user.Source != onboarding.SourceOpen {
		return
	}
	// This is a local product event, not a paid provider request. "local/*"
	// is a known zero-price usage provider, so it stays visible without a
	// misleading unknown-price warning in production logs.
	a.recordUsage(usage.With(ctx, user.Handle, usage.FeatureNewUser), usage.Event{Provider: "local", Model: "onboarding", Requests: 1, NewUserSource: user.Source})
}

// showOnboarding sends the short first-contact introduction exactly once.
// The button store gives Telegram buttons and safe text fallbacks elsewhere.
func (a *app) showOnboarding(ctx context.Context, r router, handle string) {
	if a.onboarding == nil {
		return
	}
	if err := a.onboarding.MarkWelcome(handle, a.cfg.PrivacyVersion, a.now()); err != nil {
		a.log.Warn("onboarding: mark welcome", "err", err)
		return
	}
	text := "Привет, я Ziz — личный ИИ-помощник. Помогаю доводить дела до результата.\n\n" +
		"Например: «сделай сайт для дня рождения», «напомни позвонить маме в пятницу», «собери документ» или «позвони в ресторан и узнай, есть ли столик».\n\n" +
		"Я храню наш чат, чтобы помогать. Подробно: " + a.cfg.PrivacyURL + ". Удалить всё — «удали мои данные»."
	if err := r.Send(ctx, handle, text); err != nil {
		a.log.Warn("onboarding: send welcome", "err", err)
		return
	}
	a.askOnboardingChoice(ctx, r, handle)
}

func (a *app) askOnboardingChoice(ctx context.Context, r router, handle string) {
	choices := rich.Choices{Title: "С чего начнём?", Buttons: []rich.Choice{
		{Label: "Понятно, начнём", Value: "onboarding_start"},
		{Label: "Что ты умеешь?", Value: "onboarding_capabilities"},
	}}
	if a.actions == nil {
		_ = r.Send(ctx, handle, "Понятно, начнём / Что ты умеешь?")
		return
	}
	if err := newRichManager(a, r, nil).AskChoice(ctx, handle, nil, choices); err != nil {
		a.log.Warn("onboarding: send choices", "err", err)
	}
}

// maybeShowPrivacyUpdate uses the persisted version as the de-duplication
// key: one update message even if a client retries its last inbound message.
func (a *app) maybeShowPrivacyUpdate(ctx context.Context, r router, handle string) bool {
	if a.onboarding == nil {
		return false
	}
	user, ok := a.onboarding.User(handle)
	if !ok {
		return false
	}
	if user.WelcomeAt.IsZero() {
		a.showOnboarding(ctx, r, handle)
		return true
	}
	if user.PrivacyVersion == a.cfg.PrivacyVersion {
		return false
	}
	if err := a.onboarding.UpdatePrivacyVersion(handle, a.cfg.PrivacyVersion, a.now()); err != nil {
		a.log.Warn("onboarding: update privacy version", "err", err)
		return false
	}
	_ = r.Send(ctx, handle, "Обновил политику конфиденциальности. Подробно: "+a.cfg.PrivacyURL+". Продолжая пользоваться Ziz, ты принимаешь обновление.")
	return true
}

// handleOnboardingText consumes server-owned choice payloads and a typed
// waitlist request before normal access checks, so text-only channels work.
func (a *app) handleOnboardingText(ctx context.Context, r router, handle, text, name string) bool {
	normalized := strings.ToLower(strings.Join(strings.Fields(text), " "))
	switch normalized {
	case "onboarding_waitlist", "хочу в лист ожидания":
		if a.onboarding == nil {
			return false
		}
		from := "сообщение"
		if normalized == "onboarding_waitlist" {
			from = "кнопка"
		}
		entry, added, err := a.onboarding.JoinWaitlist(channelName(handle), handle, strings.TrimSpace(name), from, a.now())
		if err != nil {
			a.log.Warn("onboarding: add waitlist", "err", err)
			_ = r.Send(ctx, handle, "Не получилось записать в лист ожидания. Попробуй ещё раз чуть позже.")
			return true
		}
		if added {
			_ = r.Send(ctx, handle, fmt.Sprintf("Записал в лист ожидания, номер %d. Напишу, когда появится место.", entry.Number))
		} else {
			_ = r.Send(ctx, handle, fmt.Sprintf("Ты уже в листе ожидания, номер %d. Напишу, когда появится место.", entry.Number))
		}
		return true
	case "onboarding_start":
		if a.onboarding == nil {
			return false
		}
		if _, admitted := a.onboarding.User(handle); !admitted {
			return false
		}
		a.recordOnboardingConsent(handle)
		_ = r.Send(ctx, handle, "Поехали. Что сделаем первым?")
		return true
	case "onboarding_capabilities":
		if a.onboarding == nil {
			return false
		}
		if _, admitted := a.onboarding.User(handle); !admitted {
			return false
		}
		a.recordOnboardingConsent(handle)
		_ = r.Send(ctx, handle, "Могу сделать сайт по твоему сообщению, поставить напоминание, собрать документ, найти варианты и позвонить в заведение за тебя. С чего начнём?")
		return true
	default:
		return false
	}
}

func (a *app) recordOnboardingConsent(handle string) {
	if a.onboarding == nil {
		return
	}
	if err := a.onboarding.RecordConsent(handle, a.cfg.PrivacyVersion, a.now()); err != nil {
		a.log.Warn("onboarding: save consent", "err", err)
	}
}

func (a *app) offerWaitlist(ctx context.Context, r router, handle string) {
	if a.actions == nil {
		_ = r.Send(ctx, handle, inviteWaitlistText+"\n\nНапиши: хочу в лист ожидания")
		return
	}
	choices := rich.Choices{Title: inviteWaitlistText, Buttons: []rich.Choice{{Label: "Хочу в лист ожидания", Value: "onboarding_waitlist"}}}
	if err := newRichManager(a, r, nil).AskChoice(ctx, handle, nil, choices); err != nil {
		a.log.Warn("onboarding: offer waitlist", "err", err)
		_ = r.Send(ctx, handle, inviteWaitlistText+"\n\nНапиши: хочу в лист ожидания")
	}
}

func channelName(handle string) string {
	switch {
	case strings.HasPrefix(handle, "tg:"):
		return "telegram"
	case strings.HasPrefix(handle, "wa:"):
		return "whatsapp"
	case strings.HasPrefix(handle, "img:"):
		return "imessage"
	default:
		return "direct"
	}
}

// handleOnboardingOperator accepts access commands from any configured
// operator, both in their private chat and in ZIZ_OPERATOR_CHAT.
func (a *app) handleOnboardingOperator(ctx context.Context, r router, operator, replyTo, text string) bool {
	if a.onboarding == nil {
		return false
	}
	if _, ok := a.cfg.Operators[operator]; !ok {
		return false
	}
	fields := strings.Fields(strings.TrimSpace(text))
	if len(fields) == 0 {
		return false
	}
	command := strings.ToLower(strings.Split(fields[0], "@")[0])
	switch command {
	case "/invite":
		if len(fields) != 2 {
			_ = r.Send(ctx, replyTo, "Используй: /invite 5")
			return true
		}
		count, err := strconv.Atoi(fields[1])
		if err != nil || count < 1 || count > 50 {
			_ = r.Send(ctx, replyTo, "Количество кодов — от 1 до 50.")
			return true
		}
		codes, err := a.onboarding.CreateInvites(operator, count, a.now())
		if err != nil {
			a.log.Warn("onboarding: create invites", "err", err)
			_ = r.Send(ctx, replyTo, "Не получилось создать коды. Попробуй ещё раз.")
			return true
		}
		lines := []string{"Инвайты:"}
		for _, code := range codes {
			line := code.Code
			if a.telegramBot != "" {
				line += " — https://t.me/" + a.telegramBot + "?start=" + code.Code
			}
			lines = append(lines, line)
		}
		_ = r.Send(ctx, replyTo, strings.Join(lines, "\n"))
		return true
	case "/waitlist":
		if len(fields) != 1 {
			_ = r.Send(ctx, replyTo, "Используй: /waitlist")
			return true
		}
		entries := a.onboarding.PendingWaitlist()
		lines := []string{fmt.Sprintf("В листе ожидания: %d", len(entries))}
		for i, entry := range entries {
			if i == 10 {
				break
			}
			name := firstNonEmpty(entry.Name, entry.Handle)
			lines = append(lines, fmt.Sprintf("%d. %s — %s, %s, откуда: %s", entry.Number, name, entry.Channel, entry.CreatedAt.In(a.cfg.Location).Format("02.01 15:04"), entry.From))
		}
		_ = r.Send(ctx, replyTo, strings.Join(lines, "\n"))
		return true
	case "/approve":
		if len(fields) != 2 {
			_ = r.Send(ctx, replyTo, "Используй: /approve <номер>")
			return true
		}
		number, err := strconv.Atoi(fields[1])
		if err != nil || number < 1 {
			_ = r.Send(ctx, replyTo, "Нужен номер из /waitlist.")
			return true
		}
		user, entry, err := a.onboarding.Approve(number, a.cfg.InvitesPerUser, a.now())
		if errors.Is(err, onboarding.ErrWaitlistRow) {
			_ = r.Send(ctx, replyTo, "Такой ожидающей заявки нет.")
			return true
		}
		if err != nil {
			a.log.Warn("onboarding: approve waitlist", "err", err)
			_ = r.Send(ctx, replyTo, "Не получилось одобрить заявку. Попробуй ещё раз.")
			return true
		}
		a.recordNewUser(ctx, user)
		_ = r.Send(ctx, entry.Handle, "Ты в Ziz!")
		a.showOnboarding(ctx, r, entry.Handle)
		_ = r.Send(ctx, replyTo, "Готово: "+firstNonEmpty(entry.Name, entry.Handle)+" теперь в Ziz.")
		return true
	default:
		return false
	}
}
