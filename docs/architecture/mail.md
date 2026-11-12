# Пакет / раздел: mail

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/mail` — Gmail REST API (`Client`: Search/Get/CreateDraft/SendDraft/
  History/Profile) и дешёвые правила важности письма (`Candidate`, пропуск
  рассылок по лейблам Gmail) + состояние опроса на человека в data/mail.json
  (`Watch`: history id, дневной лимит уведомлений). `Get` отдаёт текст без HTML
  и вложений, обрезанный до ~4000 символов. Заготовка под `mail.Provider` для
  IMAP (mail.ru/Yandex, пароль приложения через одноразовую веб-форму, не в
  чат) — пока не сделана, но формы `Message`/`Full`/`Draft` этому не мешают.
  Инструменты агента (internal/agent/mail.go): `connect_email`, `email_search`,
  `email_read`, `email_draft_reply` (только готовит черновик), `email_send_draft`
  (ТОЛЬКО после явного «да» в чате — это в описании инструмента и в persona.go),
  `email_disconnect`, `set_mail_notify`. Тестовый режим (`ZIZ_OUTREACH=test`):
  ответ незнакомому адресату реально уходит на `ZIZ_MAIL_TEST_TO`, в тексте и
  превью — пометка, человеку это не показывается.
  Фоновый опрос (`app.watchMail`, раз в `ZIZ_MAIL_POLL`, по умолчанию 5м): по
  history id, дешёвые правила → для кандидатов один короткий вызов модели
  (`agent.JudgeEmail`) → в чат идёт `[Пришло письмо от … Ответить?]`, как
  обычная системная пометка (аналог ответа заведения). Лимит уведомлений в день
  — `ZIZ_MAIL_NOTIFY_LIMIT`, тихие часы 22:00–09:00 зашиты (`mail.QuietHours`).
  `agent.Agent.Briefing` добавляет туда же 1–3 важных письма за ночь той же
  логикой. Включается у человека автоматически при подключении почты,
  выключается/включается фразой (`set_mail_notify`).
