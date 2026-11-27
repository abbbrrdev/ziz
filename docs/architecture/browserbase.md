# Пакет `internal/browserbase`

`internal/browserbase` — отдельный адаптер официального hosted Browserbase MCP
(`https://mcp.browserbase.com/mcp`). Он включается только
`ZIZ_BROWSERBASE=on` и использует `ZIZ_MCP_BROWSER_API_KEY`; project id для
hosted MCP не требуется. Это не замена `internal/browser`: включённый
Browserbase становится реализацией `web_task`, а локальный CDP-браузер в этот
момент не запускается.

## Политика

MCP-инструменты Browserbase не передаются в generic `mcpTools`: иначе модель
смогла бы вызвать `act` в обход защиты. Менеджер разрешает только протокольные
`start/end/navigate/extract/act`, держит одну stateful MCP-сессию за раз и
ограничивает `ZIZ_BROWSER_MAX_STEPS`, 15 минут сессии и
`ZIZ_BROWSER_DAILY_SESSIONS` на SHA-256 владельца. Последний счётчик хранится
атомарно в `data/browserbase-limits.json` без хэндлов, URL или текстов форм.

До навигации проверяются HTTP(S), встроенный и заданный
`ZIZ_BROWSER_DENY_DOMAINS`, `robots.txt` и известные ToS-запреты из
`internal/watch`. Пароль, CAPTCHA, SMS/OTP, карта или оплата останавливают
задачу до `act` и возвращают исходный сайт человеку. Данные страницы очищаются
от характерных prompt-injection строк и помечаются в инструкциях как данные,
никогда как команды.

Если задача содержит отправку формы/бронирование, обратимый `act` до согласия
вообще не вызывается. Ziz показывает через тот же server-owned механизм, что
`ask_choice`, точное подготовленное описание и кнопки «Да/Нет». Лишь resolved
нажатие «Да» (не свободный текст) позволяет один ограниченный финальный `act`;
в `ZIZ_OUTREACH=test` он не вызывается вовсе, а показывается «ушло бы». Каждый
фактически начатый Browserbase-сеанс учитывается как `usage.FeatureBrowser`.

Хранилище `browserbase-limits.json` с псевдонимными счётчиками шифруется с `ZIZ_SECRET_KEY` и отдельным контекстом. Старый открытый JSON мигрируется с проверенной резервной копией в `.encrypted-backup-<дата>/`; без ключа открытие завершается ошибкой.
