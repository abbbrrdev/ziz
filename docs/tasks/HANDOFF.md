# HANDOFF — с чего начать новую сессию (Codex или Claude Code)

Человек открывает новый чат и пишет:
«Прочитай docs/tasks/HANDOFF.md и продолжим».
Агент: прочитай этот файл, затем AGENTS.md, CLAUDE.md, docs/tasks/README.md, docs/tasks/TODO.md,
`git log --oneline -15`, `git status`. Коротко скажи человеку, где мы и что дальше,
и жди его сообщения. Держи этот файл актуальным: в конце каждой сессии обнови «Состояние» и «Дальше».

## Состояние (на 2026-11-11)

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
| 14 Telegram Widgets | код готов (методы Bot API, 4 шаблона, resolve+answer widget_query, options/confirm/status/briefing); выключено по умолчанию (`ZIZ_TG_WIDGETS=off`), живой проверки с реальным Telegram-клиентом ещё не было — см. TODO.md |
| 11 оплата, 6 iMessage | отложены до возвращения к Claude |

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

## Дальше
1. Деплоить задачу 13 (если ещё не деплоена) и пройти проверку из TODO.md («После задачи 13»):
   карточка кино с кнопками в Telegram, нумерованный текст/опрос в WhatsApp, подтверждение да/нет
   кнопкой, брифинг/итог брони/статус дела карточками.
2. Задеплоить задачу 14, затем ТОЛЬКО СЕБЕ включить `ZIZ_TG_WIDGETS=on` и пройти проверку из
   TODO.md («После задачи 14») — это первая живая проверка реального Bot API 10.4 Widgets;
   если что-то не сходится с кодом (поля методов, лимиты), сверяться с
   core.telegram.org/bots/widgets и core.telegram.org/bots/api, не угадывать. Включать всем
   только после того как личная проверка пройдёт целиком, откат на карточку задачи 13 всегда
   доступен через `ZIZ_TG_WIDGETS=off`.
3. Сначала деплоить задачу 12 в `ZIZ_GROUPS=test`, настроить test allow-list и пройти
   проверку Telegram/WhatsApp из TODO.md («После задачи 12»). Privacy mode Telegram
   оставить включённым; iMessage-группы не включать до задачи 6.
4. Человек деплоит текущий коммит и проверяет kino.kz по шагам из TODO.md («После задачи 4»):
   известный Gmail e-mail сам появляется в обычном поле входа, но пароль/CAPTCHA/код остаются в живом виде;
   скриншот показывает сайт → доходит до схемы зала → ссылка «живой вид» → оплата блокируется,
   кнопка «Открыть оплату у себя» → «стоп» останавливает без ошибки.
5. Задеплоить review-fix коннекторов и проверить GitHub/MCP OAuth по TODO.md, затем настроить и проверить операторскую Telegram-группу (см. задача 9 ниже).

### Задача 13 — красивые ответы
- Шаг 1 (сделано ранее, dd4317b): `internal/render` — Markdown → Telegram HTML / WhatsApp / Plain,
  разбиение на сообщения, фолбэк на plain text при ошибке парсинга Telegram.
- Шаг 2: `internal/action` — хранилище коротких opaque action-id (`data/actions.json`, TTL 24ч,
  owner/group/author, батч для опроса/нумерованного списка). `internal/rich` — канало-нейтральная
  модель карточки (`Options`/`Option`, валидация, текстовый рендер). Инструмент агента `show_options`
  (`internal/agent/rich.go`) — модель вызывает его вместо длинного списка или вопроса да/нет
  (choice: «да»/«нет» — проходит через тот же `explicitYes`, что и остальные подтверждения, потому
  что выбранный вариант отдаётся агенту как сырой текст, без обёртки).
  Доставка (`internal/app/rich.go`, `richManager`): Telegram — inline-кнопки «Выбрать N» (callback,
  маршрутизируется в `app.handleTelegramOption` по префиксу `opt:`) + «🎟 Билеты» (url), фото по URL
  через `telegram.SendCardPhoto`, если у одного варианта есть image_url; в группе выбрать может
  только автор запроса (`action.ErrForbidden` → `answerCallbackQuery` с `show_alert`). WhatsApp —
  чистый нумерованный текст (ссылка добавляется отдельной строкой, рендер не теряет её) + нативный
  опрос в личных чатах (`channel.SendPoll`, новый метод в `whatsapp/whatsapp.go`, обнаруживается
  интерфейсом `pollSender`; голос в опросе декодируется в `onMessage` и уходит через новый
  `Host.IncomingPollVote`); в WhatsApp-группе — только нумерованный текст (без нативного опроса,
  осознанное упрощение). Ответ цифрой "1"–"8" в личке и в группе резолвится через
  `action.Store.ResolveNumber` до того, как сообщение попадёт в обычный поток (`app.incoming`,
  `groupManager.Incoming`). `telegram.go`: callback_query теперь доходит и из личных чатов (раньше
  шёл только при `IncludeGroups`), добавлены `AnswerCallbackAlert`, `SendCard`, `SendCardPhoto`.
- Шаг 3: `Agent.Briefing` группирует факты по секциям (🌤 Погода/💱 Курсы/📅 Сегодня/✉️ Почта) и просит
  модель оформить карточкой с жирными заголовками вместо сплошного текста (рендерится тем же
  render-пайплайном, что и обычные сообщения). persona.go: итог подтверждённой брони — карточкой
  (место/время/адрес жирным) с опциональной отменой через show_options; `task_get` — карточкой с
  шагами (✅/⏳/◻️).
- Шаг 4 (Telegram Mini App) не делали — не блокирует остальное, см. TODO.md.
- Осознанно не сделано (см. TODO.md «После задачи 13» для деталей): кнопка «📍 На карте» в итоге
  брони (нет протянутой ссылки места от find_places до close_business_chat); загрузка картинок в
  WhatsApp (только Telegram показывает image_url из show_options).

### Задача 14 — Telegram Widgets
- Поля всех методов и update-полей сверены с core.telegram.org/bots/widgets (прямой доступ к
  core.telegram.org/bots/api обрывался — слишком большая страница для разового fetch; сама
  страница /bots/widgets дала точные имена полей дважды, независимо). Живой проверки с реальным
  Telegram-клиентом ещё не было — см. TODO.md «После задачи 14», это первый шаг.
- Коммит 1 (`internal/telegram`): `SendWidget`/`EditWidgetData`/`AnswerWidgetQuery`, `Poll` отдаёт
  `widget_query` (`WidgetQueryID`/`WidgetData`/`WidgetMessageID`). `ZIZ_TG_WIDGETS=off|on`
  (`config.Config.TGWidgets`), по умолчанию off — ничего не меняется без явного включения.
- Коммит 2 (`internal/widget`): 4 шаблона (options/confirm/status/briefing) — самодостаточный
  HTML+CSS+JS, go:embed, вручную минифицированы (без тулчейна под JS в проекте), ≤1.8 КБ raw /
  ≤830 Б после zlib(9) — Telegram разрешает до 32768/4096. Каждый читает `TelegramWidget.chatData`
  и перерисовывается на `chatDataChanged`; тап — `TelegramWidget.request(<id>)`, где `<id>` —
  короткий id из `internal/action`, никогда текст человека или URL. Go-типы `OptionsData`/
  `ConfirmData`/`StatusData`/`BriefingData.Marshal()` держат chat_data ≤1024 байт.
- Коммит 3 (`internal/action` + `internal/app`): `Batch` хранит `WidgetChatID`/`WidgetMessageID`/
  `WidgetKind`/`WidgetData`; `ResolveWidget` — owner + ровно то сообщение, `BindWidget`/
  `UpdateWidgetData` их устанавливают/обновляют. `app.handleTelegramWidgetQuery` всегда отвечает
  `answerWidgetQuery` (ok/expired/forbidden/error) в пределах 15с и на успехе отдаёт агенту тот же
  payload, что и кнопка/цифра в задаче 13.
- Коммит 4 (использование): `richManager.showTelegram` — в личном чате при `ZIZ_TG_WIDGETS=on` и
  без `image_url` сначала живой виджет, при любой ошибке — фолбэк на карточку задачи 13 (лог
  `widget: falling back to button card`). 2 варианта с choice «да»/«нет» → confirm-виджет, иначе
  (≤6 вариантов) → options-виджет. Тап редактирует то же сообщение (`app.updateWidgetAfterTap`):
  options — помечает выбранную строку (`sel`), confirm — заменяет кнопки на итог (`d:"yes"/"no"`).
  Статус дела: `app.syncTaskStatusWidget` вызывается из `advanceTask` (туда уже сходятся ответы
  заведений/концы звонков/срабатывания `NextCheck`) — первый раз шлёт виджет и запоминает
  `task.LinkWidget` («chatID:messageID»), дальше правит то же сообщение; работает и когда у
  продвижения нет текстового ответа (большинство — молчат). Брифинг — `Agent.BriefingWidget`
  (те же факты, что у текстового брифинга, без вызова модели) → `app.sendBriefingWidget` из
  `scheduler.Scheduler.OnBriefingSent`.
- Осознанно не сделано: виджеты в группах и WhatsApp (Telegram Widgets в проде работают только в
  личном чате — ограничение самого Telegram, не наше); картинки внутри виджета (нет сети, только
  data:/inline SVG — у `image_url` остаётся карточка-фолбэк из задачи 13); Telegram Mini App
  (задача 13, шаг 4) — отдельная, более крупная вещь, не трогали.

### Задача 8 — коннекторы
- Реализовано ядро личных MCP: `data/connectors.json`, AES-GCM для access/refresh-токенов, лимит 5 и owner-изоляция. Общий `internal/netguard` запрещает loopback/LAN/CGNAT/Tailscale и повторно проверяет адрес при dial; OAuth redirect допускаются только на HTTPS, token endpoint не следует redirect.
- `connect_mcp` отдаёт одноразовую форму `/connectors/add/<token>`; токен не проходит через чат. `use_connector` исполняет без подтверждения только read-only tool (MCP `readOnlyHint` либо безопасный префикс); запись требует точно сохранённый вызов и следующее явное «да». Сессия личного MCP кэшируется 10 минут.
- Реализованы MCP Authorization discovery, DCR и PKCE. OAuth start всегда проходит через страницу Ziz с маской владельца и HttpOnly/Secure/SameSite cookie; callback без неё отклоняется. Pending-state живут 10 минут, максимум три на человека.
- GitHub использует стабильный endpoint `https://api.githubcopilot.com/mcp/`, фиксированные GitHub OAuth endpoints и scope `repo read:org`; на странице start объясняется доступ к приватным/организационным репозиториям. Refresh заранее выполняется перед истечением и один раз после HTTP 401; при неудаче человеку предлагают переподключить сервис.

### Задача 7 — рецепты
- `internal/recipe` хранит `data/recipes.json`, умеет базовые расписания «каждый день 08:00», «пт 18:00», «каждые 2 часа», лимит `ZIZ_RECIPES_MAX` (10), коды шаринга и импорт без автора/истории.
- Agent получил create/list/update/toggle/delete/share/import. Создание и импорт выключены по умолчанию; включение — только отдельным явным «да».
- `app.watchRecipes` вызывает `Agent.Wake`: пустой ответ молчит; после трёх ошибок рецепт отключается. Для запуска рецепта кодом заблокированы внешние/необратимые инструменты (письма, звонки, брони, web-task, календарные изменения).
- Публичная страница: `GET /r/{code}`; при включённом Telegram кнопка ведёт на `?start=recipe_<code>` реального bot username.

### Задача 9 — живые операторы
- `internal/ticket` хранит приватные заявки в `data/tickets.json`; операторская группа получает только согласованные summary/context, а не память и историю.
- Настройка: `ZIZ_OPERATOR_CHAT=tg:-100…`, `ZIZ_OPERATORS=tg:<личный-id>=Аня,tg:<id-коллеги>=Рауан`. Handle остаётся whitelist-ключом, но человеку показывается только имя. В группе новая заявка получает кнопку «Взять» и команды `/take #id`, `/done #id итог`, `/cancel #id`, `/note #id текст`, `/ask #id`; обычный ответ реплаем на сообщение заявки передаётся человеку.
- Невзятая заявка напоминает группе через 10 минут. Человек пишет оператору через «оператору: …»; после закрытия бот просит `/rate <id> 1..5`.

## Как работаем (важно)
- Одна задача/баг за сессию. Коммиты маленькие, по шагам. `cd server && go vet ./... && go test ./...` зелёные.
- Деплой делает человек: на Mac `make server && make deploy`; на сервере (`ssh botest@100.95.143.21`)
  `sudo systemctl restart ziz`. systemctl и sudo-пароль — только на сервере, не на Mac.
- Логи для отладки (на сервере):
  `sudo journalctl -u ziz --since '10 min ago' --no-pager | grep -iE '<что ищем>' | tail -40`
- Баг от человека приходит как: что написал в Telegram → что ответил бот → логи. Сначала найди причину
  в коде (grep), объясни её одной-двумя фразами, потом чини с тестом.
- `make server` каждый раз обновляет server/whatsapp/go.mod/go.sum — это нормально, коммить отдельно
  «whatsapp: bump deps».
- Никогда: печатать/коммитить .env и токены; вводить данные карт; обходить капчу; --no-sandbox;
  писать заведениям/звонить не в тестовом режиме (ZIZ_OUTREACH=test → всё на номер человека).
- Модель Ziz не должна перепечатывать длинные URL — только короткие ссылки (/oauth/google/start, /s/…).


## Дальше (обновлено 2026-11-12)
Задачи 0–5, 7–10, 12–14 выполнены, их файлы удалены (есть в git). Новые задачи 15–22 — в docs/tasks/
(таблица и порядок — README.md). Открыты также 11 (оплата) и 6 (iMessage).
Перед новыми задачами: дождаться фикса дублей карточек/виджетов (живой тест задач 13–14).
