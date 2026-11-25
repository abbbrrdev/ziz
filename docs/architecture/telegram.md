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
- Признак пересылки (задача 49) — `Message.Forwarded`, по полю `forward_origin` (Bot API 7.0+,
  замена устаревших `forward_from`/`forward_from_chat`; значим только сам факт присутствия, не
  содержимое). Обрабатывается в `internal/app` (`app.incomingForwarded`, см. `app.md`) только для
  текстовых личных сообщений — пересланное фото/голос/документ идёт прежним путём: в
  `internal/app/telegram.go` эта проверка стоит до текстового блока, поэтому вложение без подписи
  до неё просто не доходит.
- Короткие варианты `ask_choice` (задача 35) используют тот же `action.Store`, что
  `show_options`, с отдельным callback-префиксом `btn:`. Общий маршрутизатор обрабатывает
  `biz:` раньше `btn:`/`opt:`, поэтому Business «Отправить/Изменить/Пропустить» идёт
  прежним путём. Успешный callback резолвит сохранённый value в обычное входящее сообщение
  агента и очищает клавиатуру методом `editMessageReplyMarkup`; callback содержит только
  короткий случайный id. Однокнопочные действия доступны только для `button*` batch и
  разрешаются один раз. Развёрнутые карточки `show_options` остаются прежними.
