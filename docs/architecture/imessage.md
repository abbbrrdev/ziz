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
  исходящее сообщение до ack и предупреждает через две минуты офлайна. Входящие
  дедуплицируются по ROWID/GUID.
- Входящее `image/heic`/`image/heif` relay преобразует на Mac штатным
  `sips -s format jpeg` в краткий private temp-файл, читает JPEG в память и
  удаляет файл до отправки на сервер. Если преобразование не вышло, сервер не
  отдаёт HEIC vision-модели и просит человека прислать JPEG/PNG.
- Группы style 43 проходят только с `--groups` на Mac и
  `ZIZ_IMESSAGE_GROUPS=on` на сервере; до модели доходят лишь «Ziz, …»/«Зиз,
  …» и ответы на Ziz. `img:<chat-guid>` — хэндл группы. Тапбеки и typing
  отфильтрованы на чтении chat.db.
