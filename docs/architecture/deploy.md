# Пакет / раздел: deploy

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `deploy/` — systemd-сервис и deploy-server.sh (Ubuntu-сервер),
  launchd plist (Mac), скрипты для отдельного macOS-пользователя.
- Выгрузка заведений OpenStreetMap на прод-сервере (один раз; дальше сама раз в неделю):
  `scp deploy/update-places.sh botest@100.95.143.21: && ssh -t botest@100.95.143.21 bash update-places.sh --install`.

## Прод-сервер

- Ziz работает на заводском сервере botest (Ubuntu 26.04, x86_64), systemd-сервис `ziz`
  в /opt/ziz под пользователем ziz. Доступ: `ssh botest@100.95.143.21` (Tailscale),
  в локальной сети 192.168.1.85.
- Деплой только с Mac: `make test && make wa-server && deploy/deploy-server.sh botest@100.95.143.21`.
  Скрипт сам берёт бинарник с WhatsApp, раскрывает ключи из Keychain, переносит
  state.json и whatsapp.db только при первой установке.
- Логи: `ssh -t botest@100.95.143.21 sudo journalctl -u ziz -f`.
- Сессия WhatsApp живёт на сервере — не запускать `bin/ziz-wa` на Mac с той же
  папкой data/ (и вообще одну копию бота на один токен/номер).
