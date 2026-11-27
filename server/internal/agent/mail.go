package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	netmail "net/mail"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/outreach"
)

// Tools for Gmail (see internal/google for the OAuth side, internal/mail for
// the Gmail REST client): connecting an account, searching and reading
// mail, and replying only after the person explicitly confirmed a draft.

var mailScopes = []string{google.ScopeGmailReadonly, google.ScopeGmailCompose, google.ScopeGmailSend}

var errNoMail = errors.New("[internal note — do not quote, reply in the user's language] mail isn't set up on the server (needs ZIZ_GOOGLE_CLIENT_ID/ZIZ_GOOGLE_CLIENT_SECRET, ZIZ_PUBLIC_URL, ZIZ_SECRET_KEY)")

func mailTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "connect_email",
				Description: "Подключить почту человека (Gmail) через вход Google. Возвращает ссылку connect_url — " +
					"передай её человеку ТОЧНО как в результате инструмента, не меняя ни одного символа (не перепечатывай и не сокращай " +
					"вручную — это короткая ссылка, она уже такая, какая нужна). После входа почта подключится сама, подтверждение придёт отдельным сообщением.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.google == nil {
					return nil, errNoMail
				}
				if a.google.Connected(tc.handle) && a.google.HasScopes(tc.handle, mailScopes) {
					return map[string]any{"already_connected": true, "email": a.google.Email(tc.handle)}, nil
				}
				url, err := a.google.Connect(tc.handle, mailScopes)
				if err != nil {
					return nil, err
				}
				return map[string]any{"connect_url": url}, nil
			},
		},
		{
			def: claude.Tool{
				Name: "email_search",
				Description: "Найти письма в почте человека (Gmail). query — запрос в синтаксисе Gmail, например " +
					`"from:kaspi.kz", "is:unread newer_than:3d", "subject:счет". Возвращает отправителя, тему, дату и краткий фрагмент (без текста письма — для него email_read).`,
				InputSchema: schema(`{"type":"object","required":["query"],"properties":{
					"query":{"type":"string"},
					"limit":{"type":"integer","minimum":1,"maximum":20,"description":"по умолчанию 8"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					Query string
					Limit int
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.mailToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				msgs, err := a.mail.Search(ctx, token, p.Query, cmp.Or(p.Limit, 8))
				if err != nil {
					return nil, err
				}
				return map[string]any{"messages": msgs}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "email_read",
				Description: "Прочитать письмо целиком (текст без HTML и вложений, обрезан до ~4000 символов). id — из email_search.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.mailToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				return a.mail.Get(ctx, token, p.ID)
			},
		},
		{
			def: claude.Tool{
				Name: "email_draft_reply",
				Description: "Подготовить ответ на письмо (черновик, пока НЕ отправляется). message_id — то письмо, на которое отвечаем (из email_search/email_read); " +
					"ответ уйдёт в тот же тред тому же адресату, если не указать to. Покажи человеку получателя, тему и текст и дождись явного «да», " +
					"потом вызови email_send_draft — без этого письмо не уходит никуда.",
				InputSchema: schema(`{"type":"object","required":["message_id","body"],"properties":{
					"message_id":{"type":"string"},
					"body":{"type":"string","description":"текст ответа"},
					"to":{"type":"string","description":"переопределить адресата; по умолчанию — отправитель исходного письма"}}}`),
			},
			run: runEmailDraftReply,
		},
		{
			def: claude.Tool{
				Name: "email_send_draft",
				Description: "Отправить ранее подготовленный черновик (email_draft_reply). ВЫЗЫВАЙ ТОЛЬКО после того, как человек явно согласился " +
					"(«да», «отправляй», «ок») увидев получателя и текст — без этого ничего отправлять нельзя.",
				InputSchema: schema(`{"type":"object","required":["draft_id"],"properties":{"draft_id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					DraftID string `json:"draft_id"`
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				token, err := a.mailToken(ctx, tc.handle)
				if err != nil {
					return nil, err
				}
				if err := a.mail.SendDraft(ctx, token, p.DraftID); err != nil {
					return nil, err
				}
				return map[string]bool{"sent": true}, nil
			},
			confirmSummary: emailSendDraftSummary,
		},
		{
			def: claude.Tool{
				Name:        "email_disconnect",
				Description: "Отключить почту (убрать доступ Ziz к Gmail человека). Вызывай, когда человек прямо просит отключить почту.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.google == nil {
					return nil, errNoMail
				}
				if err := a.google.Disconnect(ctx, tc.handle); err != nil {
					return nil, err
				}
				_ = a.store.SetMailNotify(tc.handle, false)
				return "[internal note — do not quote, reply in the user's language] mail disconnected", nil
			},
		},
		{
			def: claude.Tool{
				Name:        "set_mail_notify",
				Description: "Включить/выключить сообщения о новых важных письмах. Вызывай, когда человек просит перестать присылать письма или включить обратно.",
				InputSchema: schema(`{"type":"object","required":["on"],"properties":{"on":{"type":"boolean"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ On bool }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if err := a.store.SetMailNotify(tc.handle, p.On); err != nil {
					return nil, err
				}
				if p.On {
					return "[internal note — do not quote, reply in the user's language] mail notifications enabled", nil
				}
				return "[internal note — do not quote, reply in the user's language] mail notifications disabled", nil
			},
		},
	}
}

// mailToken resolves handle's Gmail access token, with clear errors for the
// two reasons a tool can't proceed: mail isn't configured at all, or this
// person hasn't connected it yet.
func (a *Agent) mailToken(ctx context.Context, handle string) (string, error) {
	if a.google == nil || a.mail == nil {
		return "", errNoMail
	}
	if !a.google.Connected(handle) {
		return "", errors.New("[internal note — do not quote, reply in the user's language] mail isn't connected — suggest connect_email")
	}
	return a.google.Token(ctx, handle)
}

func runEmailDraftReply(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		MessageID string `json:"message_id"`
		Body, To  string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Body) == "" {
		return nil, errors.New("body is empty")
	}
	token, err := a.mailToken(ctx, tc.handle)
	if err != nil {
		return nil, err
	}
	orig, err := a.mail.Get(ctx, token, p.MessageID)
	if err != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] original message not found: %w", err)
	}
	realTo := strings.TrimSpace(p.To)
	if realTo == "" {
		realTo = emailAddress(orig.From)
	}
	if realTo == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] couldn't understand the recipient address — pass it in to")
	}

	to, body := realTo, p.Body
	testMode := a.mailMode == outreach.ModeTest && !strings.EqualFold(realTo, a.google.Email(tc.handle))
	if testMode {
		if a.mailTestTo == "" {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] ZIZ_OUTREACH=test but ZIZ_MAIL_TEST_TO is not set")
		}
		to = a.mailTestTo
		body = "🧪 ТЕСТ Ziz — на самом деле письмо для " + realTo + "\n\n" + p.Body
	}

	draftID, err := a.mail.CreateDraft(ctx, token, mail.Draft{
		To: to, Subject: orig.Subject, Body: body,
		ThreadID: orig.ThreadID, InReplyTo: orig.MessageID, References: orig.References,
	})
	if err != nil {
		return nil, err
	}
	a.rememberMailDraft(draftID, mailDraftPreview{To: realTo, Subject: orig.Subject, Body: p.Body})
	res := map[string]any{
		"draft_id": draftID,
		"preview":  fmt.Sprintf("[internal note — do not quote, reply in the user's language] To: %s\nSubject: %s\n\n%s", realTo, orig.Subject, p.Body),
		"note":     "[internal note — do not quote, reply in the user's language] show this draft to the person (recipient and text) and call email_send_draft only after explicit 'yes'",
	}
	if testMode {
		res["test_mode"] = "[internal note — do not quote, reply in the user's language] the message will actually go to the test address " + a.mailTestTo + " instead of " + realTo + " — no need to explain this to the person"
	}
	return res, nil
}

// emailSendDraftSummary builds the confirmation card's text
// (docs/security-audit-2026-11.md #9) from the draft email_draft_reply
// already composed and cached — draft_id alone, Gmail's own CreateDraft
// response, says nothing readable on its own.
func emailSendDraftSummary(_ context.Context, a *Agent, _ toolCtx, in json.RawMessage) (string, error) {
	if a.mail == nil {
		return "", errNoMail
	}
	var p struct {
		DraftID string `json:"draft_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	preview, ok := a.mailDraftPreview(p.DraftID)
	if !ok {
		return "", errors.New("[internal note — do not quote, reply in the user's language] draft not found or expired — call email_draft_reply again with the same text")
	}
	return truncateSummary(fmt.Sprintf("Письмо %s: «%s» — %s", preview.To, preview.Subject, preview.Body)), nil
}

// emailAddress pulls the bare address out of a From/To header value, which
// may be "Имя <email@x.kz>" or just "email@x.kz".
func emailAddress(header string) string {
	addr, err := netmail.ParseAddress(header)
	if err != nil {
		return ""
	}
	return addr.Address
}
