# Пакет / раздел: httpx

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/httpx` — мост между net/http-стилем регистрации маршрутов
  (`"METHOD /path/{param}"`, тот же синтаксис, что у `http.ServeMux` в Go
  1.22+) и `gin.Engine`. `httpx.NewEngine()` возвращает чистый `*gin.Engine`
  без встроенных middleware — вызывающий код сам оборачивает его так же,
  как раньше оборачивал `*http.ServeMux` (логирование, лимит тела, security
  headers, таймаут): `*gin.Engine` реализует `http.Handler`, так что внешние
  обёртки не меняются.
- `httpx.Handle(engine, pattern, handler)` регистрирует один маршрут.
  Хендлер остаётся обычным `http.HandlerFunc` и продолжает читать параметры
  через `r.PathValue(name)` — `Handle` сам конвертирует `{name}` → `:name`
  для дерева Gin и после матчинга копирует значения обратно в запрос через
  `r.SetPathValue`, так что существующий код не меняется вообще.
- Поддерживается только то, что реально используется в проекте: одиночный
  параметр `{name}`, один хвостовой wildcard `{name...}` (копируется в
  `r.PathValue` без ведущего `/`, как у стандартного `ServeMux`), маркер
  корня `GET /{$}`. Паттерн без метода или с двумя wildcard — `panic` при
  регистрации, а не тихая неправильная маршрутизация.
- Используется всеми четырьмя HTTP-серверами процесса: `internal/web`
  (публичный веб: OAuth-колбэки, sites, mobile API, docs, helpers — все
  регистранты `a.web.Handle(...)` не менялись), `internal/httpapi` (локальная
  панель), `internal/desktop` (Ziz Desktop, Tailscale), `internal/imessage`
  (relay, Tailscale).
- Зависимость: `github.com/gin-gonic/gin`, зафиксирован на v1.10.1, не
  latest — начиная с v1.11 Gin тянет `quic-go` (HTTP/3), с v1.12 — ещё и
  `mongo-driver/bson` (опциональный BSON-биндинг) транзитивно и безусловно;
  Ziz не использует ни то, ни другое, а `go.mod` должен оставаться
  минимальным.
