# Пакет / раздел: imessage

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/imessage` — macOS-мост: читает `~/Library/Messages/chat.db` через
  `sqlite3 -readonly`, отправляет AppleScript/`Messages` и держит изображения
  только в памяти (для исходящей картинки — краткий private temp-файл удаляется
  сразу после `osascript`). Нужны Full Disk Access и Automation → Messages.
- На Linux нет доступа к Messages: при `ZIZ_IMESSAGE=on` сервер поднимает на
  отдельном `ZIZ_IMESSAGE_ADDR` только два Bearer-защищённых маршрута,
  `POST /imessage/incoming` и long-poll `POST /imessage/poll`. В `config` от
  `ZIZ_IMESSAGE_RELAY_TOKEN` сохраняется лишь SHA-256; сам токен нужен только
  relay-процессу на Mac. Это не `ZIZ_HTTP_ADDR`/панель 8787.
- `ziz imessage-relay --server http://<tailscale>:8789 --token …` запускается
  под отдельным macOS-пользователем, сохраняет только последний ROWID и ack
  исходящей доставки в `~/Library/Application Support/Ziz/imessage-relay.json`.
  После обрыва обе стороны повторяют работу; серверная очередь повторяет
  исходящее сообщение до ack. Серверный monitor сообщает Telegram-операторам
  об offline через `ZIZ_IMESSAGE_RELAY_ALERT_AFTER` (5m) и повторяет не раньше
  `ZIZ_IMESSAGE_RELAY_ALERT_REPEAT` (2h); входящие дедуплицируются по
  ROWID/GUID. Новый relay в `poll` передаёт только фиксированный код
  `chat_db_access_denied` при потере Full Disk Access — без сырых ошибок,
  путей и текста сообщений; старый relay без поля совместим.
- Входящее `image/heic`/`image/heif` relay преобразует на Mac штатным
  `sips -s format jpeg` в краткий private temp-файл, читает JPEG в память и
  удаляет файл до отправки на сервер. Если преобразование не вышло, сервер не
  отдаёт HEIC vision-модели и просит человека прислать JPEG/PNG.
- Relay живёт по постоянному пути `/Users/Shared/ziz/ziz` и подписывается
  одним локальным code-signing сертификатом. `make imessage-relay-update`
  пересобирает, подписывает, проверяет `imessage-relay --check` (реальный
  read-only доступ к `chat.db`) и перезапускает launchd; это сохраняет Full
  Disk Access между обновлениями.
- У iMessage (как и у мобильного приложения) нет своего признака «это пересланное сообщение» —
  Messages это не передаёт. Задача 49 опирается на ручную метку «Fwd:»/«Переслано:»/«Пересылаю:»
  перед текстом (`internal/app.explicitForwardText`), которую релей просто доставляет как обычный
  текст — она разбирается в общем `processIncomingText`, см. `app.md`.
- Группы style 43 проходят только с `--groups` на Mac и
  `ZIZ_IMESSAGE_GROUPS=on` на сервере; до модели доходят лишь «Ziz, …»/«Зиз,
  …» и ответы на Ziz. `img:<chat-guid>` — хэндл группы. Тапбеки и typing
  отфильтрованы на чтении chat.db.
