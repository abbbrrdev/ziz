# После задачи 6 — iMessage relay

## Один раз на сервере botest

1. Сгенерируй отдельный токен: `openssl rand -hex 32`. Не отправляй его в
   чат и не добавляй в git.
2. В серверном `.env` задай (значения подставь свои):

   ```dotenv
   ZIZ_CHANNEL=telegram,imessage
   ZIZ_IMESSAGE=on
   ZIZ_IMESSAGE_ADDR=100.95.143.21:8789
   ZIZ_IMESSAGE_RELAY_TOKEN=<сгенерированный-токен>
   ```

   Это отдельный Tailscale listener, а не `ZIZ_HTTP_ADDR=…:8787`. В памяти
   конфигурации сервера остаётся только SHA-256 токена.
3. Задеплой обычным способом и проверь на botest:

   ```sh
   sudo systemctl restart ziz
   sudo journalctl -u ziz -f
   ```

   Должна появиться строка `imessage relay listening`. Порт не публикуй через
   Funnel и не открывай в интернет: он нужен только узлам Tailscale.

## Установка на Mac под пользователем `ziz`

1. Войди именно в отдельного пользователя macOS `ziz` (быстрая смена
   пользователей), войди в **Messages** под отдельным Apple ID Ziz вручную.
   Никакой пароль Apple ID в Ziz не вводится и не сохраняется.
2. Один раз создай стабильный локальный сертификат именно под этим пользователем:

   **Связка ключей → Ассистент сертификации → Создать сертификат** → имя,
   например, `Ziz iMessage Relay`; тип сертификата — **«Подписание кода»**.
   Не создавай новый сертификат при каждом обновлении: Full Disk Access связан
   со стабильной подписью. Затем в корне репозитория собери, подпиши и проверь
   бинарник:

   ```sh
   make imessage-relay-update IMESSAGE_RELAY_SIGN_IDENTITY='Ziz iMessage Relay'
   ```

   Цель кладёт бинарник в постоянный путь `/Users/Shared/ziz/ziz`, проверяет
   его подпись и пробует прочитать `chat.db`. Если launchd уже установлен,
   relay перезапустится сам.

3. В **System Settings → Privacy & Security → Full Disk Access** добавь
   `/Users/Shared/ziz/ziz` (через `+`, при необходимости `⌘⇧G`) и включи
   переключатель. После этого повтори `make imessage-relay-update`: команда
   `imessage-relay --check` должна подтвердить read-only доступ к
   `~/Library/Messages/chat.db`.
4. До установки агента один раз запусти relay в Terminal пользователя `ziz`:

   ```sh
   /Users/Shared/ziz/ziz imessage-relay --server http://100.95.143.21:8789 --token '<токен>'
   ```

   В логе не должно быть ошибки `chat.db`; останови `Ctrl-C`. При первой
   исходящей отправке macOS спросит разрешение **Automation → Messages** для
   Terminal/`ziz`; разреши его. Если диалог не появился, сделай тестовую
   отправку в этом же Terminal: `./bin/ziz send +7… 'проверка Ziz'` — и
   разреши управление Messages.
5. Поставь launchd-агент (скрипт спросит токен без эха, положит его в
   `~/Library/Application Support/Ziz/imessage-relay.token` с правами 600):

   ```sh
   ./deploy/install-imessage-relay.sh http://100.95.143.21:8789
   ```

   Для iMessage-групп сначала задай на сервере `ZIZ_GROUPS=test|live`,
   `ZIZ_IMESSAGE_GROUPS=on` и при `test` добавь `img:<chat-guid>` в
   `ZIZ_GROUP_ALLOW`; затем установи агент с `groups` вторым аргументом:

   ```sh
   ./deploy/install-imessage-relay.sh http://100.95.143.21:8789 groups
   ```

   launchd-файл лежит в
   `~/Library/LaunchAgents/kz.ziz.imessage-relay.plist`; stdout/stderr — в
   `~/Library/Logs/ziz-imessage.log`. Агент стартует при следующем входе и
   перезапускается после обрыва сети.
6. Не давай Mac уснуть, иначе iMessage перестанет отвечать:

   ```sh
   sudo pmset -a sleep 0
   ```

7. После каждого обновления relay не пересобирай/не подписывай `server/bin/ziz`
   вручную. Используй одну команду — стабильная подпись и постоянный путь
   сохраняют Full Disk Access:

   ```sh
   make imessage-relay-update IMESSAGE_RELAY_SIGN_IDENTITY='Ziz iMessage Relay'
   ```

## Проверка руками

1. На Mac: `tail -f ~/Library/Logs/ziz-imessage.log`; на сервере:
   `sudo journalctl -u ziz -f`. После запуска relay не должен жаловаться на
   Full Disk Access или сеть.
2. С iPhone напиши отдельному Apple ID Ziz обычный текст. Он должен попасть
   на botest, пройти allow-list и прийти ответом в Messages.
3. В iMessage попроси создать мини-сайт. QR должен прийти как
   изображение, не URL. Проверить также результат cloud browser: скриншот
   приходит отдельным изображением с результатом в следующем bubble.
4. Останови Wi-Fi/Tailscale на Mac на минуту, потом верни. Relay
   переподключится сам; сообщение, помещённое сервером в очередь, доставится
   после следующего long-poll. При офлайне более двух минут сервер пишет
   предупреждение, но не выбрасывает очередь.
5. Для группы напиши обычную фразу — ответа быть не должно. Напиши `Ziz,
   помоги …` или ответь на bubble Ziz — ответ должен появиться. Тапбеки и
   индикатор набора игнорируются.

## Ограничения

iMessage здесь используется для ответов людям, которые сами написали Ziz, а
не для холодных или массовых рассылок: Apple может ограничить такой аккаунт.
Токен relay можно сменить, повторив настройки на сервере и установочный скрипт
на Mac; пароль Apple ID для этого не нужен.
