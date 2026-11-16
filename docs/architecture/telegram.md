# Пакет / раздел: telegram

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/telegram` — Bot API, long polling. Inline-кнопки карточек: `SendCard`/`SendCardPhoto`
  (клавиатура `InlineButton{Text, URL|Data}`), `AnswerCallback`/`AnswerCallbackAlert` (блокирующий
  алерт — для чужого нажатия чужой карточки). `Poll` отдаёт `callback_query` и из личных чатов
  (раньше — только при `IncludeGroups`, для операторской/групповой переписки).
  Живые виджеты (Bot API 10.4, задача 14, поля сверены с core.telegram.org/bots/widgets):
  `SendWidget`/`EditWidgetData`/`AnswerWidgetQuery`, `Poll` отдаёт `widget_query` (`WidgetQueryID`/
  `WidgetData`/`WidgetMessageID` в `Message`); `shared_widget_query` не обрабатывается — Ziz никогда
  не шлёт `is_shared`-виджеты.
- Telegram Business (задача 32): `Poll` запрашивает `business_connection`,
  `business_message`, `edited_business_message`, `deleted_business_messages`;
  они маршрутизируются отдельно в `app/telegram_business.go`, не в обычный
  dispatcher. `SendBusinessMessage` всегда передаёт `business_connection_id`.
