# Личные MCP-коннекторы и OAuth

- Личные подключения хранятся в `data/connectors.json` через `internal/connector`: access и refresh
  токены шифруются AES-GCM, данные изолированы по owner. `list_connectors` никогда не выдаёт токены.
- Любой пользовательский URL обязан быть HTTPS. `internal/netguard` блокирует loopback, LAN, link-local,
  multicast и CGNAT/Tailscale `100.64.0.0/10` до DNS-проверки и непосредственно перед TCP connect;
  OAuth redirect проверяются заново, а token exchange не следует redirect.
- `use_connector` без подтверждения разрешает только MCP `annotations.readOnlyHint=true` или имена с
  префиксом `get_`, `list_`, `search_`, `read_`, `fetch_`, `query_`. Для остальных сервер хранит хэш
  owner+connector+tool+arguments и исполняет только идентичный повтор после следующего `explicitYes`.
  Кэш инициализированной личной MCP-сессии — 10 минут.
- OAuth access-токен обновляется за минуту до `expires_at` и один раз после 401; ротация refresh-токена
  сохраняется зашифрованно. Ошибка refresh означает предложить человеку переподключить сервис.
- OAuth-ссылки (и `/oauth/google/start/{state}`) ведут не прямо к провайдеру, а на превью-страницу Ziz
  (`internal/web.Preview`/`WritePreview`): у неё свои `og:title`/`og:image`/`og:image:width/height`,
  чтобы чат (iMessage/Telegram/WhatsApp) строил карточку ссылки из Ziz, а не из Google/GitHub. Картинки —
  `/og/{name}.png` (`internal/ogimage`, см. ниже). `GET /oauth/<provider>/start/{state}` — это чистое
  чтение (`StartAuthorization`/`ResolveStart` не тратят pending state), поэтому сколько раз чат ни
  повторит этот GET ради превью, подключение не ломается — тратит state только `Callback`. Видимая
  кнопка и `<meta http-equiv="refresh">` на этой странице ведут дальше:
  - Google: сразу на `authURL` (`ResolveStart` не удаляет pending state, второй отдельный переход не
    нужен).
  - MCP/GitHub: на `/oauth/<provider>/go/{state}` — только этот шаг реально ставит короткую
    HttpOnly/Secure/SameSite=Lax binding cookie и 302-ит на `authorizationURL`. `Callback` без этой
    cookie отклоняется. `GET /go` тоже можно безопасно повторить (двойной тап, reload, prefetch) —
    `StartAuthorization` сам не тратит pending state, только `Callback` после реального кода от
    провайдера. Pending state очищаются через 10 минут, не более трёх на owner.
- Классификация Google OAuth-скоупов, которые сейчас запрашивает Ziz (console.cloud.google.com →
  OAuth consent screen → Data Access показывает это для каждого скоупа): `gmail.readonly`,
  `gmail.compose` и `gmail.send` — **restricted** (нужна ежегодная верификация + CASA security
  assessment при публикации для пользователей вне списка тестировщиков); `calendar.events`,
  `tasks` (Google Задачи, задача 26) и `classroom.courses.readonly`/`classroom.coursework.me.readonly`
  (Classroom, задача 26) — **sensitive** (нужна верификация Google, но без CASA). Любой
  restricted/sensitive скоуп в режиме Testing работает без верификации для до 100 явно
  добавленных тестовых пользователей (тот же список, что `ZIZ_ALLOWED_HANDLES` на практике) —
  поэтому закрытый тест Ziz не требует верификации вообще. Публикация для >100 пользователей
  (режим In production) требует пройти верификацию Google по всем restricted/sensitive скоупам
  сразу — отдельной верификации на каждый новый скоуп (Tasks/Classroom добавились к уже
  restricted почте) не предусмотрено, но она переоценивает полный список скоупов проекта.
- GitHub OAuth использует только официальные authorize/token endpoints и scope `repo read:org`;
  `ZIZ_GITHUB_OAUTH_CLIENT_ID`/`ZIZ_GITHUB_OAUTH_CLIENT_SECRET` нужны только на сервере. В OAuth App
  callback должен быть `https://<ZIZ_PUBLIC_URL>/oauth/github/callback`.
- Картинки превью — `internal/ogimage`: 4 PNG (`google`, `github`, `mcp`, `bank`), 1200×630, светлый
  фон + крупная иконка (фирменный цвет бренда для Google/GitHub, цвет `--ink` для generic-иконок MCP и
  банка) + знак Ziz (`PixelMark` из `frontend/`) и подпись «Ziz» в углу. Сами PNG лежат в
  `internal/ogimage/assets` и вшиты через `go:embed` — Go-код больше ничего не рисует. Исходники —
  `internal/ogimage/src/*.svg` (Simple Icons для Google/GitHub, Lucide `link`/`landmark` для остальных,
  лицензии — `internal/ogimage/src/LICENSES.md`) и HTML-шаблон в `internal/ogimage/gen` (Node +
  Playwright, отдельно от Go-сборки). Перегенерировать после правки SVG или шаблона:
  `cd server/internal/ogimage/gen && npm install && npm run generate`, затем проверить
  `go test ./internal/ogimage/...` (есть бюджет на размер каждого PNG).
