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
- OAuth ссылки открывают промежуточную страницу Ziz (`/oauth/mcp/start/{state}` или
  `/oauth/github/start/{state}`): она показывает маску owner и по POST ставит короткую HttpOnly/Secure/
  SameSite=Lax binding cookie. Callback без cookie отклоняется. Pending state очищаются через 10 минут,
  не более трёх на owner.
- GitHub OAuth использует только официальные authorize/token endpoints и scope `repo read:org`;
  `ZIZ_GITHUB_OAUTH_CLIENT_ID`/`ZIZ_GITHUB_OAUTH_CLIENT_SECRET` нужны только на сервере. В OAuth App
  callback должен быть `https://<ZIZ_PUBLIC_URL>/oauth/github/callback`.
