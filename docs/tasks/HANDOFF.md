# HANDOFF — с чего начать новую сессию (Codex или Claude Code)

Человек открывает новый чат и пишет:
«Прочитай docs/tasks/HANDOFF.md и продолжим».
Агент: прочитай этот файл, затем AGENTS.md, CLAUDE.md, docs/tasks/README.md, docs/tasks/TODO.md,
`git log --oneline -15`, `git status`. Коротко скажи человеку, где мы и что дальше,
и жди его сообщения. Держи этот файл актуальным: в конце каждой сессии обнови «Состояние» и «Дальше».

## Состояние (на 2026-11-18)

| Задача | Статус |
|---|---|
| 0 публичный адрес | минимум: internal/web, Tailscale Funnel https://botest.tail40d67e.ts.net → 127.0.0.1:8790; одноразовые ссылки web.OneTimeLink есть |
| 1 почта (Gmail) | готово, проверено вживую |
| 2 календарь (Google + ICS) | готово, проверено |
| 10 долгие дела (Task/Advance) | готово, проверено |
| 3 пишет первым (followup поверх Task) | готово, проверено |
| 5 звонки (call_me, входящие Zadarma) | готово, SIP регистрируется; живой звонок — проверить (TODO.md) |
| 4 облачный браузер | код готов + 9 фиксов после ревью; ИДЁТ ЖИВОЙ ТЕСТ на kino.kz (см. ниже) |
| 7 рецепты | код готов, нужна живая проверка Telegram/публичной ссылки |
| 9 операторы | код готов, review-fix скрывает внутренние ID; нужна настройка Telegram-группы и живой тест |
| 8 коннекторы | Notion OAuth проверен вживую; GitHub OAuth и security review-fix готовы, нужна живая проверка после деплоя |
| 12 групповые чаты | код готов: Telegram и WhatsApp включаются через `ZIZ_GROUPS=test|live`; iMessage style 43 подготовлен, но выключен до задачи 6 |
| 13 красивые ответы | шаги 1–3 готовы (render, show_options с кнопками/опросом, брифинг/брони/дела карточками); шаг 4 (Mini App) не делали — см. TODO.md; нужна живая проверка после деплоя |
| 14 Telegram Widgets | код готов (методы Bot API, 4 шаблона, resolve+answer widget_query, options/confirm/status/briefing); выключено по умолчанию (`ZIZ_TG_WIDGETS=off`); живой тест нашёл 6 багов (дубли карточек/брифинга, координаты и т.п.) — все 6 исправлены с тестами (этот сеанс, см. ниже), нужен повторный живой тест перед включением всем |
| 16 лучший вариант | код готов: `data/rfq.json`, 2–8 параллельных WhatsApp/звонков, `N:`-маршрутизация test-ответов, JSON-схема Quote с фолбэком, карточка сравнения/опрос, выбор с бронью и отказом остальным; выключено до `ZIZ_RFQ=on`, нужен живой тест из TODO.md |
| 20 фото → действие | код готов: Telegram/WhatsApp/iMessage принимают изображения в память, `ZIZ_PHOTOS=on` включает одну cloud-классификацию и карточку подтверждённых действий; в группах только чеки/афиши, позиции чека делятся после выбора; нужен живой тест из `todo/task-20.md` |
| 21 дни рождения, подарки, цветы | код готов: приватный `data/people.json`, одноразовый consent-import Google, напоминания за 7/1 день через тихие часы и лимит, подтверждённый заказ цветов; включить `ZIZ_BIRTHDAYS=on` и пройти `todo/task-21.md` |
| 22 каталог рецептов | код готов: `ZIZ_RECIPE_GALLERY=on`, `/recipes`, 12 стартовых рецептов, безопасная очередь и inline-модерация операторов, Telegram/WhatsApp deep links; нужен живой тест из `todo/task-22.md` |
| 23 мини-сайты | код готов: JSON-хранилище `data/sites.json`, публичные `/i/<slug>`, RSVP с honeypot/rate limit/уведомлением владельцу, cloud-first JSON, agent tools, QR SVG; личные фото держатся 24 ч. (до 30), а «добавь фото» прикрепляет все за последние 30 мин в порядке отправки, до 15 и с числом добавленных; QR/скриншоты уходят также в WhatsApp; включить `ZIZ_SITES=on` и пройти `todo/task-23.md` |
| 6 iMessage | код готов: Mac relay → botest по Tailscale, очередь/повторы, фото/QR, launchd; нужен живой тест `todo/task-06.md` |
| 42 оповещения relay | код готов: Telegram-операторам сообщаются offline, FDA и восстановление без спама; после деплоя обновить бинарник relay на Mac (`make imessage-relay-update`) и пройти живую проверку |
| 17 наблюдатели | код готов: общий RSS/Atom-адаптер и официальный RSS НБ РК для порогов курсов («курс доллара выше 520» — один alert на переход, повтор после обратного); krisha.kz, kolesa.kz, kaspi.kz, olx.kz, ticketon.kz не разрешают автоматический доступ (ToS/анти-бот, см. `docs/architecture/watch.md`); включить `ZIZ_WATCHERS=on` и пройти `todo/task-17.md` |
| 18 госуслуги и авто | код готов: `ZIZ_GOV=on`, `data/gov.json` содержит только тип/срок и безопасный профиль авто; 30/7/1 напоминания через обычные тихие часы и лимит, `doc_add/doc_list/doc_remove/gov_guide`, гайды ru/kk в данных. Нет проверки штрафов, входа eGov/Kaspi/банка или хранения ИИН/номеров/ЭЦП/СМС; включить флаг и пройти `todo/task-18.md` |
| 19 режим для старших | код готов: `internal/elder` (data/elders.json, три отдельных согласия ConsentHelp/Alerts/Digest — все по умолчанию «нет», тихие часы 22:00–08:00 жёстко в Due и AddReminder, авто-пауза напоминания после 3 недозвонов подряд + elder_schedule_resume, детерминированные ScamSignal/AlarmSignal с тестами на реальные формулировки мошенников ru/kk); в агенте — короткая персона, суженный allowlist инструментов, elder_revoke (сама(сам) старший(ая) выключает одну из трёх областей словами), elder_reports_off/elder_recheck_consent (помощник выключает дайджест, включить обратно — только повторным звонком-согласием); в voice — медленная двуязычная персона и трёхвопросный звонок согласия (`set_consent_answer`×3 + `end_consent_call`); в app — `ZIZ_ELDER_CALLS_MAX_DAY` (по умолчанию 4, отдельно от `ZIZ_CALLS_USER_MAX_DAY`) ограничивает исходящие звонки одному старшему, эскалация помощникам после 2 недозвонов и при паузе после 3-го, дневной дайджест в 21:00 и алерты мошенничества/тревоги — только через `tellElderHelpers`, и алерты — только при ConsentAlerts (факт+время, без текста разговора); включить `ZIZ_ELDER=on` (нужны `ZIZ_CALLS`+SIP) и пройти `todo/task-19.md` |
| 24 мини-помощники | код готов: `internal/helpers` (data/helpers.json, один файл на всех владельцев — журнал текстовый, не фото; три стартовых шаблона meal/gym/focus + свой с валидацией как у мини-сайтов; `Streak` — для зала только явное «сходил», для остальных любая запись; тихие часы + `ZIZ_HELPERS_MAX_DAY`, лимит `ZIZ_HELPERS_PER_USER`); фото тарелки — отдельная одноразовая vision-классификация (`MealClassifier`, независимая от `internal/photo`/`ZIZ_PHOTOS`/`ZIZ_PHOTO_SHOP`, хук из `photo_ingress.go` до общего классификатора), никогда не на диск; `ConcernSignal`/`SupportReply` — мягкий ответ без цифр при сигналах расстройства пищевого поведения, запись не сохраняется; страница прогресса `/h/<slug>` (SVG-график, без JS); агентские инструменты `helper_create/list/pause/delete/log`, карточка действий через существующий `show_options`; включить `ZIZ_HELPERS=on` (нужен `ZIZ_PUBLIC_URL`) и пройти `todo/task-24.md` |
| 30 документы (Excel/Word/PowerPoint) | код готов: `internal/docgen` (excelize для xlsx, свой минимальный OOXML-генератор для docx/pptx — stdlib, никаких платных/копилефт-библиотек), `internal/docstore` (TTL 30 дней, токен скачивания отдельный от id, лимит на владельца), `doc_create/doc_update/doc_get/doc_find/doc_list/doc_delete/doc_photos` (включая xlsx-патчи задачи 30, доработка), `/d/<token>`, `SendDocument` у Telegram/WhatsApp/iMessage (и relay); включить `ZIZ_DOCS=on` (нужен `ZIZ_PUBLIC_URL`) и пройти `todo/task-30.md` |
| 31/30b doc_generate (содержание пишет Qwen/облако) | код готов: `internal/docgenai` (план→наполнение→`docgen.Spec`, повтор на 1 ошибку, температура ниже для фактических тем — только у локальной модели, у облачной reasoning-модели `gpt-6-luna` температура ломает запрос, проверено вживую), `internal/wikimedia` (Commons, только PD/CC0/CC BY), `doc_generate` инструмент, факт-чек через уже подключённый `search` MCP напрямую (без основной модели), `ProgressNotify` («Делаю презентацию…»); отдельный `*router.Router` на генерацию (`ZIZ_DOCS_GEN_MODEL=local\|cloud\|auto`, по умолчанию `auto`, свой `ZIZ_DOCS_GEN_TIMEOUT`=60с) — локальная `qwen3:30b-a3b` на botest (CPU) на этом деплое не укладывается в разумный таймаут (не подавляет «размышление» никаким проверенным способом), поэтому `auto` сейчас почти всегда уходит в облако — ожидаемо, не баг; включить `ZIZ_DOCS_FACTCHECK=on`/`ZIZ_DOCS_IMAGES=on` по желанию и пройти `todo/task-31.md` |
| 34 глубокое исследование | код готов: `internal/research` (план из 4-8 подвопросов → параллельно до 3 одновременно: поиск+чтение 2-4 страниц+ответ с `[N]`-ссылками → общий итог с собственным коротким таймаутом, не зависящим от общего — частичный отчёт при истечении `ZIZ_RESEARCH_TIMEOUT`); чтение страниц — свой простой HTML→текст (regexp+`html.UnescapeString`, без внешних библиотек) + уже существующий `internal/watch.CheckAccess`/`Blocked` для robots.txt/ToS (задача 17); `research_start` инструмент, фон через `go m.run(...)` с отдельным `context.Background()` (не ctx вызова — тот умирает с сообщением), один активный research на владельца; MCP-поиск напрямую (`research_search.go`, тот же приём, что `photo_shop_mcp.go`/`docFactSearcher`), доставка отчёта через `doc_create` (задача 30, требует `ZIZ_DOCS=on`), модель — переиспользован `docs_generate.go`'s `newGenModels` задачи 30b как есть (`.factual`, та же `ZIZ_DOCS_GEN_MODEL`/`TIMEOUT`); живой прогон «рынок кофеен в Астане»: 35с, 8 вызовов модели, 42 436 токенов, 25 страниц (упёрся в лимит), отчёт — реальные цифры с честными пробелами и десятки реальных ссылок (подробности — отчёт в чате сессии); включить `ZIZ_RESEARCH=on` и пройти `todo/task-34.md` |
| 41 «Мои данные» | код готов: server-owned команды/инструмент для сводки, ZIP+временная ссылка 24 ч без токенов, одноразовое подтверждение полного удаления, owner-scoped очистка state/memory/docs/sites/Google/групп/usage/Browserbase/browser profile и остальных хранилищ; `go vet ./... && go test ./...` зелёные; нужен ручной тест в Telegram после деплоя |
| 37 стикерпаки | код готов: `internal/imagegen` (провайдер-интерфейс, OpenAI gpt-image-1-mini — выбран после сравнения с fal.ai/Replicate/Google, таблица в `37-stickers.md`), `internal/sticker` (эмоции/промпт/дневной лимит/эвристический отказ на бренды-знаменитости), `create_stickers`, доставка — настоящий Telegram-стикерсет (`upload/create/addStickerToSet`) или PNG-файлы в остальных каналах (webp не получилось без новой зависимости — см. `stickers.md`); `go vet ./... && go test ./...` зелёные; не включено (`ZIZ_STICKERS=off`), не задеплоено, нужен `todo/task-37.md` |
| 44 agent-desktop | код готов: `DispatchRunner` выбирает `legacy` (старый OpenAI `computer` tool) или `AgentDesktopRunner` (дерево доступности github.com/vercel-labs/agent-desktop, обычная tool-calling модель через internal/claude) по `ZIZ_DESKTOP_ENGINE` и версии agent-desktop, которую клиент сообщает на poll; новый Job-вид `desk` (Command/Args/Stdin → Result.Envelope); STALE_REF/AMBIGUOUS_TARGET → resnapshot, повтор только при disposition.retry=safe; security.go — стоп-подтверждение на пароль/карту/код/оплату/удаление/отправку по роли-имени элемента + вычистка prompt-injection из текста элементов (как internal/browserbase); пустое дерево → screenshot-фолбэк; point_at (ask.go) — координаты из bounds снимка (LocateByRef), а не из vision-модели, с фолбэком на старую Locate; usage.FeatureComputer. Клиенты: `AgentDesktop.swift`/`agentdesktop.go` запускают agent-desktop подпроцессом, бинарник НЕ встроен (нужно вручную поставить npm/brew или добавить в сборку — см. `todo/task-44.md`); `swift build` и `GOOS=windows go build` оба чисто собираются. `go vet ./... && go test ./...` зелёные. Не задеплоено; живой тест, встраивание бинарника и замеры старый/новый — `todo/task-44.md` |
| 11 оплата | отложена до возвращения к Claude |

### Задача 4 — история багов (чтобы не наступать снова)
- Chrome падал: HOME=/opt/ziz не пишется → свой HOME/XDG в data/browser/home (d2f9299).
- web_task висел 25 с → запуск в фоне (d2f9299).
- Дубли web_task отменяли друг друга → повторный вызов возвращает текущую сессию (13498f3).
- Белый экран: headless без адресной строки, Navigate не вызывался → open_url/go_back/reload (b2014ec).
- Ложный запрос «CAPTCHA или код»: сканировался весь HTML, включая загруженный скрипт → стоп только на
  реальном поле пароля/кода или CAPTCHA-виджете; известный Gmail e-mail заполняется на исходном домене без
  передачи модели (этот сеанс).
- Ошибка `Invalid value: input_image`: после `open_url` снимок был верхнеуровневым item Responses API →
  обёрнут в пользовательский `message` (этот сеанс).
- Тайм-аут Responses API после навигации: HTTP-клиент ждал заголовков только 3 минуты и обрывал задачу →
  4 минуты + один повтор временной сетевой ошибки (этот сеанс).
- Ошибка CDP `deltaX/deltaY are expected`: `omitempty` убирал нулевой `deltaX` у прокрутки → оба поля
  передаются всегда (этот сеанс).
- Ошибка `Computer tool only allows input image without previous response`: после навигации новый снимок
  нельзя цеплять к `previous_response_id` → новый короткий Responses-ответ с заданием и снимком (этот сеанс).
- Безопасность: браузер ходит только через browser/proxy.go (запрет loopback/LAN/Tailscale);
  панель 8787 требует ZIZ_HTTP_TOKEN; платёжные страницы блокируются, оплату человек открывает у себя.

### Срочные фиксы 2026-11-17 (после задачи 37/43)
- Утечка токена в логи: сетевая ошибка/таймаут HTTP-клиента содержит полный URL (Telegram `/bot<TOKEN>/...`,
  2GIS `?key=...`) через `*url.Error`. Добавлен `internal/redact.Secret(err, ...secrets)`, применён во всех
  клиентах с секретом в URL/заголовке (telegram, twogis, mcp, codeagent, openai, imagegen, speech, claude,
  local, memory/embed, mail, calendar, gtasks, classroom, zadarma, imessage relay). `internal/desktop` (ghapi-
  аналоги `ask.go`/`runner.go`) НЕ трогал — задача 44 у Codex; та же правка туда нужна отдельно.
- Агент падал на каждом сообщении («unexpected end of JSON input» при Marshal): у `my_data` (задача 41) в
  `internal/agent/mydata.go` InputSchema-литерал был без закрывающей `}` — `json.RawMessage` не валидирует
  при записи, падало при каждой отправке запроса модели (т.к. tools-список общий для всех). Починено +
  `internal/claude.Request.Sanitize()` (вызывается в начале `claude.go`/`openai.go`/`local.go` Create):
  любой невалидный/пустой `RawMessage` в Tools[].InputSchema или tool_use.Input → `{}`, без мутации
  исходного кэшированного слайса. Тест `TestEveryToolInputSchemaIsValidJSON` в internal/agent проверяет
  JSON-валидность схемы каждого инструмента — поймал бы этот баг сразу. Персистентных данных (история,
  рецепты) с битым RawMessage не нашлось — миграция не нужна.
- `/privacy` отдавал заглушку из двух абзацев вместо черновика политики. Теперь рендерит настоящий
  текст (перенесён из `docs/privacy.md` в `internal/web/privacy.md` — `go:embed` не видит файлы вне
  модуля, а деплой разворачивает только бинарник) через свой минимальный Markdown→HTML (`markdown.go`:
  заголовки/абзацы/списки/таблицы, таблицы в скроллящейся обёртке для телефона). `ZIZ_PRIVACY_URL` без
  значения теперь по умолчанию `ZIZ_PUBLIC_URL + "/privacy"`, а не голый `/privacy` — Telegram раньше
  показывал его в приветствии онбординга как команду бота, а не ссылку.

## Дальше (обновлено 2026-11-17)
Задачи 0–5, 7–10, 12–16, 18–24 выполнены (15, 16, 18–24 — код готов, живой тест по TODO.md). Файлы выполненных
задач удалены (есть в git). Следующие задачи 17 и 22 — в docs/tasks/ (таблица и порядок — README.md).
Открыта также 11 (оплата). По задаче 6 пройти живой тест из `todo/task-06.md`:
на botest включить `ZIZ_IMESSAGE=on`, отдельный Tailscale listener и relay token;
на Mac установить agent под пользователем `ziz` и выдать TCC-разрешения.
Для задачи 42 новые настройки необязательны (5m/2h по умолчанию): задай
`ZIZ_IMESSAGE_RELAY_ALERT_AFTER` и `ZIZ_IMESSAGE_RELAY_ALERT_REPEAT` только
для иных порогов; в `ZIZ_OPERATORS` должны быть Telegram handle `tg:<id>`.
После деплоя сервера на Mac обязательно запусти `make imessage-relay-update`,
иначе relay не сможет сообщить серверу о потере Full Disk Access.
Перед включением задачи 41 после деплоя в личном Telegram-чате проверить: «мои данные», «выгрузи мои данные»
(файл и HTTPS-ссылка должны открываться 24 часа, ZIP без Google/API-токенов), «удали мои документы/сайты» и
«удали все мои данные» (только кнопка, затем повторный вход — чистый). Не пересылать ZIP оператору.
Фикс дублей карточек/виджетов (выше) сделан — задеплоить и повторить живой тест задач 13–14 из
TODO.md («После фикса дублей карточек/виджетов») перед тем, как включать `ZIZ_TG_WIDGETS=on` всем.
Перед живым тестом задачи 16 на сервере включить `ZIZ_RFQ=on` при `ZIZ_OUTREACH=test` и пройти
раздел TODO.md «После задачи 16» с тремя префиксами `N:`.
Перед живым тестом задачи 20 включить `ZIZ_PHOTOS=on` (при необходимости выбрать vision-модель через
`ZIZ_PHOTO_MODEL`) и пройти `docs/tasks/todo/task-20.md`; фото отправляется настроенному cloud-провайдеру.
Перед живым тестом задачи 21 включить `ZIZ_BIRTHDAYS=on`; импорт дат из Google — только после явного
согласия в личном чате и один раз, а цветы при `ZIZ_OUTREACH=test` придут на тестовый номер.
Перед живым тестом задачи 22 включить `ZIZ_RECIPE_GALLERY=on`, `ZIZ_PUBLIC_URL`, операторскую Telegram-группу
и `ZIZ_OPERATORS`; пройти `docs/tasks/todo/task-22.md`. До одобрения рецепт не публикуется, а
фильтр и модельная проверка не заменяют ручную модерацию.
Перед живым тестом задачи 23 включить `ZIZ_SITES=on` и убедиться, что `ZIZ_PUBLIC_URL` ведёт на HTTPS
reverse proxy; пройти `docs/tasks/todo/task-23.md`, включая: отправить личное фото без подписи, затем
«добавь фото в приглашение» после рестарта; проверить QR и скриншот облачного браузера в WhatsApp.
RSVP и фото/пожелания не логировать. Сайты и QR доступны только по случайному slug, но это не замена
приватному приглашению.
Перед живым тестом задачи 17 включить `ZIZ_WATCHERS=on` и пройти `docs/tasks/todo/task-17.md`: сначала
проверь порог USD по официальному RSS НБ РК; для общего фида нужен настоящий публичный RSS/Atom. krisha.kz,
kolesa.kz, kaspi.kz, olx.kz и ticketon.kz намеренно не поддержаны (см. `docs/architecture/watch.md`).
Перед живым тестом задачи 18 включить `ZIZ_GOV=on` и пройти `docs/tasks/todo/task-18.md`. Проверки штрафов,
страховки и истории авто не автоматизировать: они требуют входа или персональных реквизитов. Сверь вручную
на официальных страницах суммы МРП/госпошлин, стоимость и сроки до того, как произносить их пользователю.
Перед живым тестом задачи 19 включить `ZIZ_ELDER=on` (нужны уже настроенные `ZIZ_CALLS`/SIP из задачи 5) и
пройти `docs/tasks/todo/task-19.md`: голосовой звонок согласия задаёт три отдельных вопроса (помогать /
предупреждать о подозрительных звонках и тревоге / вечерний итог дня) — без «да» на первый Ziz не звонит
и не отвечает ей как старшей вообще; на второй и третий можно ответить по-разному. `ZIZ_ELDER_CALLS_MAX_DAY`
(по умолчанию 4) и тихие часы 22:00–08:00 ограничивают звонки одному старшему независимо от обычного
`ZIZ_CALLS_USER_MAX_DAY`.

Полный `cd server && go vet ./... && go test ./...` проходит целиком, включая `internal/lint` (файлы задачи 19
разложены на elder.go/schedule.go, оба < 500 строк).
Перед живым тестом задачи 24 включить `ZIZ_HELPERS=on` и пройти `docs/tasks/todo/task-24.md`. Задача 24
делалась параллельно с задачей 25 (поиск вещи по фото) в одной рабочей копии — специально не трогала
`internal/photo`, `internal/agent/photo.go`, `internal/app/photo.go`/`photo_actions.go` и не добавляла
свой `Kind` в закрытый словарь `internal/photo`: у трекера питания полностью отдельная одноразовая
vision-классификация. Общие файлы (`config.go`, `.env.example`, `main.go`, `serve.go`, `photo_ingress.go`,
`persona.go`) правились только добавлением новых блоков, без изменения соседних строк задачи 25.
`go test ./...` на момент завершения задачи 24 зелёный, кроме двух тестов наблюдателей
(`TestTickDeliversMatchAndDedupsOnNextTick`, `TestTickRespectsDailyNotificationBudget`) — они flaky
(иногда падают и на чистом HEAD без всех сегодняшних правок, видимо из-за самоподписанного TLS в
тестовом HTTPS-сервере); не связаны с задачами 19/24/25, почти всегда проходят при повторном запуске.

Перед живым тестом задачи 30 включить `ZIZ_DOCS=on` и пройти `docs/tasks/todo/task-30.md`. Открытое:
опциональное предложение «открыть в Google Таблицах/Документах» для подключивших Google не делали —
основной путь (файл + ссылка) и так закрывает задачу; `go.mod` корня теперь требует `go1.24` и несёт
одну внешнюю зависимость (`github.com/xuri/excelize/v2`, пин `v2.10.1` из-за требования `go1.26` у
более новых версий) — `whatsapp/go.mod` подхватил её транзитивно через `replace`, там тоже сделан
`go mod tidy`. Демо-файлы для глаз — `server/internal/docgen/testdata/out/` (не в git, см. отчёт
в чате сессии).

Перед живым тестом задачи 31/30b пройти `docs/tasks/todo/task-31.md`. `ZIZ_DOCS_GEN_MODEL`/
`ZIZ_DOCS_GEN_TIMEOUT`/`ZIZ_DOCS_FACTCHECK`/`ZIZ_DOCS_IMAGES` — все новые, безопасные дефолты
(генерация работает без них). Открытое, не в рамках этой задачи: локальная `qwen3:30b-a3b` на
botest не подавляет «размышление» ни одним из проверенных способов (детали — «Открытые вопросы» в
`docs/tasks/30b-doc-generate.md`) — пока это не починено (другая модель/тег в Ollama), `auto`-режим
почти всегда уходит в облако по таймауту; это не баг задачи 31, но стоит иметь в виду при оценке
реальной экономии токенов. Демо-файлы для глаз — `server/internal/docgenai/testdata/out/` (не в
git, см. отчёт в чате сессии).

Перед живым тестом задачи 34 включить `ZIZ_RESEARCH=on` (нужен `ZIZ_DOCS=on` и настроенный `search`
MCP) и пройти `docs/tasks/todo/task-34.md`. При разработке параллельно шла задача 33 (Codex) —
сделано без изменений в `internal/telegram`/`serve.go` (только одна строка — регистрация маршрута) и
без правок чужих файлов; main.go попутно вынесена наружу `connectMCPServers` (в `mcp_connect.go`),
иначе файл вышел за 500 строк (`internal/lint`) из-за параллельных правок обеих задач. Найдена и
НЕ правилась: предсуществующая гонка (`go test -race`) в `dispatcher.go`/`rich_test.go`
(`TestConfirmTapExecutesPendingActionWithoutSecondCard`) — не связана ни с задачей 34, ни с 33,
проект обычный `go test ./...` без `-race` не ловит её; и тест `TestGroupHistoryNeedsExplicitConsentAndForgetDeletesIt`
(задача 33, не закоммичено Codex на момент этой сессии) — падает, но это их незаконченная работа,
не трогал. Демо-файл для глаз — `server/internal/app/testdata/out/astana-coffee-market.docx` (не в
git, см. отчёт в чате сессии).

## Разбор живого теста 18.11, раунд 2 (7 фиксов, эта сессия)

Не коммитил и не деплоил (попросили). 7 пунктов из разбора живого теста (desktop ux): do/ask-классификатор
для явных глаголов действия и искажений речи («Google Dogs»); короткая память диалога на устройство (6
реплик/10 минут, history.go) — подаётся классификатору (ask.go) и дублируется в instruction do_on_computer;
промт computer_task/persona.go теперь требует собрать факты и написать готовый текст САМОЙ перед вызовом
(у исполнителя на компьютере нет инструментов погоды/курса/поиска — иначе выдумает нейтральщину); новый Job
`paste` (буфер обмена, Mac+Windows) вместо печати длинного текста по символам; новый инструмент `open_url`
для AgentDesktopRunner + правила промта (focus_window перед press, click+type вместо set_value, другой
способ после ошибки); на Mac клик вне острова больше не отменяет занятую задачу (только Esc/кнопка/голосовое
«стоп»/меню/хоткей — с тегом источника), на Windows того же бага не было (добавлен только тег источника);
лог «desktop: task done» — поля `steps`/`reason`. Подробности и что проверить руками — `docs/architecture/
desktop.md` (раздел «Живой тест 18.11, раунд 2») и `docs/tasks/todo/task-45.md` (раздел «Раунд 2»).
`go vet ./... && go test ./...` (server, включая internal/lint — desktop.go вырос на ~40 строк сверх
легаси-лимита, новый код истории вынесен в отдельный history.go), `swift build && swift test` (macOS),
`GOOS=windows go build ./... && go vet ./...` (Windows, включая новый `clientnativejobs.go` — копирование
в/из буфера через `RtlMoveMemory`, а не прямой `unsafe.Pointer` от адреса `GlobalLock`, иначе vet ругается
на чужую память) — всё зелёное. Живьём на Mac/Windows не проверял.

## Разбор живого теста, раунд 3 (эта сессия)

Не коммитил и не деплоил (попросили). 4 пункта: контент до действия перенесён из промпта в код — новый
`plan.go` (`planTask`, одноразовый `tool_use`-запрос {action, needs_content, content_request}) перед
запуском `AgentDesktopRunner.Run`, готовый текст готовит `desktopContentPreparer`
(`internal/app/desktop_agentdesktop.go`) через обычный `*agent.Agent.Handle` (те же инструменты, что в
мессенджерах — `internal/desktop` не может импортировать `internal/agent`, поэтому интерфейс
`ContentPreparer` в desktop, реализация в app); системные разрешения («Разрешить»/«Allow») теперь в том же
списке `dangerousTarget`, что пароли/оплата — подтверждение только на granting, отказ проходит без
вопроса; stuck-детекция (два одинаковых снимка подряд после действия → подсказка модели, лог
`desktop: stuck`, три подряд → завершение с понятной причиной); логи Mac-клиента (`Log.agent`) подняты с
`.info` на `.notice`, видны в `log stream` без флагов (раньше были невидимы без `--level`). Подробности —
`docs/architecture/desktop.md` (раздел «Живой тест, раунд 3»), живая проверка — `docs/tasks/todo/task-45.md`
(раздел «Раунд 3»). `go vet ./... && go test ./...` (весь server, включая internal/agent/internal/app) и
`swift build && swift test` — зелёные; живьём не проверял (нужен реальный `ZIZ_COMPUTER_MODEL`, не fakeLLM).

## Как работаем (кратко; подробно — docs/workflow.md)
- Одна задача за сессию, коммиты маленькие по шагам. Тесты — только изменённых пакетов, весь
  `go test ./...` (server и server/whatsapp) — один раз перед финальным коммитом.
- Деплой делает человек: на Mac `make server && make deploy`, на сервере (`ssh botest@100.95.143.21`)
  `sudo systemctl restart ziz`. systemctl/sudo — только на сервере.
- Отладка: `sudo journalctl -u ziz --since '10 min ago' --no-pager | grep -iE '<что ищем>' | tail -40`.
- Баг: сначала найти причину в коде и объяснить её в 1–2 фразах, потом чинить с тестом.
- `make server` обновляет server/whatsapp/go.mod/go.sum — коммитить отдельно «whatsapp: bump deps».
- Никогда: печатать/коммитить .env и токены; вводить данные карт; обходить капчу; --no-sandbox;
  писать заведениям/звонить не в тестовом режиме (ZIZ_OUTREACH=test).
- Модель Ziz не перепечатывает длинные URL — только короткие ссылки (/oauth/google/start, /s/…, /l/…).
- Документация: CLAUDE.md ≤15 КБ (индекс), подробности — docs/architecture/, история — docs/history.md,
  проверки руками — docs/tasks/todo/.
