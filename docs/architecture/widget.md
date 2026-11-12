# Пакет / раздел: widget

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/widget` — 4 самодостаточных HTML-шаблона Telegram-виджета (options/confirm/status/
  briefing; go:embed, вручную минифицированы, без сети/input/alert, тема через `--tg-theme-*`):
  виджет не может измениться после отправки, поэтому шаблон ничего не знает о содержимом — он
  только читает `TelegramWidget.chatData` (короткие JSON-ключи) и перерисовывается по
  `chatDataChanged`; тап по строке/кнопке — `TelegramWidget.request(<id>)`, где `<id>` — тот же
  короткий id из `internal/action`. `CheckHTML` проверяет оба лимита Telegram (32768 байт и 4096
  после zlib(9) — у всех четырёх шаблонов с большим запасом, ≤1.8 КБ / ≤830 Б). `OptionsData`/
  `ConfirmData`/`StatusData`/`BriefingData.Marshal()` держат chat_data ≤1024 байт и возвращают
  ошибку, если не влезло (вызывающий код падает на обычную карточку, не обрезает втихую).
