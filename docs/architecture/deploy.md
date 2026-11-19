# Пакет / раздел: deploy

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `deploy/` — systemd-сервис и deploy-server.sh (Ubuntu-сервер),
  launchd plist (Mac), скрипты для отдельного macOS-пользователя.
- Выгрузка заведений OpenStreetMap на прод-сервере (один раз; дальше сама раз в неделю):
  `scp deploy/update-places.sh botest@100.95.143.21: && ssh -t botest@100.95.143.21 bash update-places.sh --install`.
