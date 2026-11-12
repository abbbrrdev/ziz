# Пакет / раздел: rich

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/rich` — канало-нейтральная модель карточки: `Options{Title, Items, Note}` (валидация —
  2–8 вариантов, https-ссылки) и её текстовый рендер (`Text()`), который `internal/render` потом
  превращает в HTML/WhatsApp-разметку. Инструмент агента `show_options` (internal/agent/rich.go)
  вызывается вместо длинного списка сеансов/мест или вопроса да/нет. Доставка по каналу —
  `internal/app/rich.go` (`richManager`, реализует `agent.RichActions`): Telegram — кнопки
  «Выбрать N» + «🎟 Билеты» (url), фото по URL если у одного варианта есть `image_url`; WhatsApp —
  нумерованный текст (+ ссылка отдельной строкой, если render её бы не показал) и в личных чатах
  ещё нативный опрос (`channel.SendPoll` в whatsapp/whatsapp.go, обнаруживается интерфейсом
  `pollSender`, как `GroupChannel()`); WhatsApp-группа — только нумерованный текст (без опроса,
  осознанное упрощение). Нажатие/ответ цифрой/голос в опросе резолвится в `app.incoming` /
  `groupManager.Incoming` / `app.handleTelegramOption` раньше обычного потока сообщений.
  `ZIZ_TG_WIDGETS=on` (по умолчанию off): в личном Telegram-чате `richManager.showTelegram`
  сначала пробует живой виджет (internal/widget) и только при любой ошибке (слишком много
  вариантов, data не влезает, sendWidget вернул ошибку) падает на карточку с кнопками выше; у
  варианта с `image_url` виджет не пробуется совсем — в виджете нет сети, только `data:`/inline
  SVG, а карточка с фото уже умеет показать картинку по URL. 2 варианта с choice «да»/«нет» —
  отдельный шаблон confirm, не options. Тап редактирует то же сообщение (`editMessageWidgetData`)
  через `app.updateWidgetAfterTap`, а не просто отвечает на запрос.
