# Пакет / раздел: action

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/action` — короткоживущие opaque id для кнопки/опроса/нумерованного ответа
  (`data/actions.json`, атомарная запись, TTL 24ч): `Store.CreateBatch` создаёт пачку action-id под
  варианты карточки (owner/group/author — чужое нажатие в группе не проходит), `Resolve` — по
  callback, `ResolveNumber` — по чистому «1»–«8» в тексте, `ResolveNativePoll` — по SHA-256 хэшам
  вариантов WhatsApp-опроса (тот же приём хэширования, что у групповых опросов). Payload — точная
  фраза, которую агент должен получить как будто её напечатал человек (не обёртка), поэтому выбор
  «✅ Да» на карточке подтверждения проходит через тот же `explicitYes`, что и обычное «да».
  Для задачи 14 `Batch` ещё хранит `WidgetChatID`/`WidgetMessageID`/`WidgetKind`/`WidgetData`:
  `BindWidget`/`ResolveWidget` (виджет резолвится по owner + ровно тому chat+message, что
  `BindWidget` запомнил — угаданный/старый id для того же owner не пройдёт), `Batch`/
  `UpdateWidgetData` — прочитать/перезаписать последний chat_data (editMessageWidgetData заменяет
  его целиком, поэтому следующий тап должен дособрать его из предыдущего, а не угадывать поля).
