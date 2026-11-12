# Пакет / раздел: google

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/google` — OAuth 2.0 (authorization code + PKCE) на чистом net/http для
  одного человека за раз: `Connect(handle, scopes)` → ссылка на вход Google (её
  модель отдаёт человеку как есть), `Callback` обменивает код на токен,
  `Token(ctx, handle)` отдаёт живой access-токен (сам обновляет по refresh-токену).
  Скоупы запрашиваются инкрементально (`include_granted_scopes=true`) — задача 2
  (календарь) добавит свои без потери доступа к почте. Токены — в
  `data/google.json`, зашифрованы `internal/crypt`. `prompt=consent` ставится
  только при первом подключении или расширении скоупов — иначе Google не всегда
  выдаёт refresh-токен повторно.
