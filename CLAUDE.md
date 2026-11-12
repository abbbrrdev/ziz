# Ziz — ИИ-друг в мессенджерах

Ziz — персональный ИИ-помощник в стиле folk.com, но для Казахстана. Живёт в
Telegram / WhatsApp / iMessage, помнит человека, пишет первым (напоминания,
чек-ины) и делает дела «до кнопки оплаты»: человек только подтверждает и платит
сам. Автор — Рауан (Астана). Общение с автором — на русском, коротко и по делу.

## Структура репозитория
- `server/` — Go-сервер (модуль github.com/rauan/ziz): cmd/, internal/, whatsapp/ (свой
  go.mod), deploy/, Makefile, .env, data/, bin/. Все пути ниже вида `internal/…` —
  внутри server/. Скрипты считают пути от server/ (`cd "$(dirname "$0")/.."`).
- `macos/` — Ziz для Mac (Swift). Проект Xcode генерируется XcodeGen из macos/project.yml
  (`make macos` / `macos/build.sh` → Ziz.xcodeproj, не в git → ⌘R в Xcode; адрес сервера
  из server/.env ZIZ_DESKTOP_URL → $(ZIZ_SERVER) в Info.plist; Team ID — из сертификата
  Apple Development). `macos/build.sh app` — сборка из терминала (XProtect её блокирует,
  нотаризации нет — не обходить). Package.swift оставлен для `swift build`.
  Без окна: иконка ✦ в меню-баре. Как Clicky (github.com/dabit3/clicky):
  удерживать ⌃⌥ (PushToTalk.swift, глобальный монитор flagsChanged; <0.3 с или ⌃⌥+клавиша —
  отмена) → «пилюля» у курсора с иконкой приложения впереди, волной и живым текстом
  (Apple Speech ru-RU на устройстве, Listener.swift; без NSSpeechRecognitionUsageDescription
  или разрешения — WAV → /desktop/transcribe). Отпустил → скриншот (Screen.captureShot,
  JPEG ≤1280, окна Ziz исключены) + текст + имя приложения → POST /desktop/ask. Ответ —
  Job «answer»: text (вслух), point (стрелка летит по дуге к элементу с подписью,
  Overlay.point) или paste (TextInserter: буфер + ⌘V в запомненное приложение, старый
  буфер возвращается). ⌥Space — остров у выреза (Island.swift): сказать или напечатать
  то же самое, тоже через /desktop/ask. Токен — в Связке ключей; сам регистрируется,
  меню «Связать с Telegram/WhatsApp…» показывает код. Исполнение задач: CGEvent
  (Input.swift), ScreenCaptureKit, кольцо кликов (Overlay.mark), Esc — стоп.
  voiceAvailable/speechAvailable: без ключей в Info.plist (голый бинарник из Xcode/SwiftPM)
  к микрофону/Speech не обращаемся — иначе macOS убивает приложение.
- `windows/` — Ziz для Windows (Go, свой go.mod, только syscall): иконка в трее с меню,
  Ctrl+Alt+Space — панель сверху с полем ввода (EDIT) + шар у курсора + запись winmm с
  авто-стопом; SendInput, GDI BitBlt, PowerShell System.Speech; окна исключены из
  скриншотов (WDA_EXCLUDEFROMCAPTURE). Опционально большая кнопка «Помоги» (F9).
  `make windows` → windows/bin/Ziz.exe (адрес сервера вшит через -X main.defaultServer),
  сам регистрируется и ставит автозапуск (HKCU\…\Run).
- Корневой Makefile: `make test | server | deploy | macos | windows`.

## Продукт
- Цель: убрать рутину у людей в Казахстане (кино, брони, напоминания, курс,
  погода, позже — рестораны через звонки Broni, Kaspi-сценарии).
- Принцип оплаты: агент доводит заказ до оплаты, деньги и данные карт НИКОГДА
  не проходят через Ziz; человек платит сам (ссылка / Apple Pay / Kaspi).
- Сейчас закрытый тест: отвечает только контактам из ZIZ_ALLOWED_HANDLES.

## Стек и принципы кода
- Go 1.24+, ядро — ТОЛЬКО стандартная библиотека (ноль внешних зависимостей).
- Внешние зависимости допускаются только в отдельных модулях-плагинах
  (сейчас `whatsapp/`, go 1.26, whatsmeow + modernc sqlite).
- Модель: OpenAI Responses API (gpt-6-luna) или Anthropic Messages API —
  выбирается ZIZ_PROVIDER; агенту всё равно (общие типы в internal/claude).
- Хранилище: data/state.json (атомарная запись), data/groups.json (опросы и счётчики групп,
  без обычной переписки), WhatsApp-сессия: data/whatsapp.db.
- Логи: log/slog. Тексты для пользователя — на русском, без markdown.

## Структура
- `cmd/ziz` — бинарник без WhatsApp (`app.Main()`).
- `whatsapp/` — отдельный Go-модуль: `app.Main(&channel{})` + whatsmeow.
- `internal/app` — запуск: каналы, роутер отправки по префиксу хэндла,
  диспетчер (воркер на контакт, склейка сообщений подряд, «печатает…»),
  общий groupManager (лимиты, test-mode, reply/опросы), команды serve | chat |
  doctor | send | version. Интерфейс плагина — channel.go. Разложен по файлам
  (бывший единый app.go вырос до 2266 строк): main.go (Main, setup, newLLM/
  cloudLLM, connectMCPServers, enabledPlugins), router.go (router, host),
  incoming.go (incoming/incomingLocation/incomingVoice/incomingPollVote,
  allowed), serve.go (serve → startHTTP/registerRoutes/startWatchers/
  startTelegram/startIMessage), tasks.go (advanceTask, watch/tickTasks,
  followup*), outreach.go, google.go (ICS, Google OAuth, почта), cloudbrowser.go
  (startWebBrowser), desktop.go (startDesktop, computers), calls.go,
  dispatcher.go, cli.go (chat | doctor | send). Новую функциональность — в
  свой файл, не дописывать в существующий: `internal/lint` проваливает тесты,
  если не-тестовый .go-файл в server/ вырастет за 500 строк (кроме короткого
  allowlist для файлов, которые были такими ещё до этого правила).
- `internal/agent` — мозг: persona.go (характер Ziz), tools.go (инструменты),
  agent.go (цикл tool-use, история, разбивка ответа на пузыри через `---`).
- `internal/claude`, `internal/openai` — клиенты моделей.
- `internal/kino` — внутренний tRPC kino.kz: sessions.findMovies,
  sessions.getSessions; город — cookie `city` = id города kino.kz;
  buy_url = /ru/movie/{id}/tickets/{session_id}?cinemaId=&cityId=.
  `cities.go` — все 77 городов kino.kz (id, координаты), FindCity (по
  названию/склонению), NearestCity (по геолокации).
  `categories.go` + events.findEvents/events.getSessions — всё остальное,
  что продаёт kino.kz (концерты, театр, стендап, спорт, туры, детям,
  искусство, развлечения). См. «Афиша (не кино)» ниже.
- `internal/telegram` — Bot API, long polling. Inline-кнопки карточек: `SendCard`/`SendCardPhoto`
  (клавиатура `InlineButton{Text, URL|Data}`), `AnswerCallback`/`AnswerCallbackAlert` (блокирующий
  алерт — для чужого нажатия чужой карточки). `Poll` отдаёт `callback_query` и из личных чатов
  (раньше — только при `IncludeGroups`, для операторской/групповой переписки).
  Живые виджеты (Bot API 10.4, задача 14, поля сверены с core.telegram.org/bots/widgets):
  `SendWidget`/`EditWidgetData`/`AnswerWidgetQuery`, `Poll` отдаёт `widget_query` (`WidgetQueryID`/
  `WidgetData`/`WidgetMessageID` в `Message`); `shared_widget_query` не обрабатывается — Ziz никогда
  не шлёт `is_shared`-виджеты.
- `internal/render` — Markdown (жирный/курсив/ссылки/списки/заголовки), который пишет модель, в
  безопасную разметку канала: `Telegram` → HTML (`<b>`, `<i>`, `<a href>`, экранирование,
  `TelegramChunks` — разбиение на сообщения ≤4096 без разрыва тегов), `WhatsApp` → `*жирный*`/
  `_курсив_`, ссылки видимым текстом, `Plain` — для iMessage/голоса/подписей к кнопкам. Невалидная
  разметка остаётся текстом, а не ломает сообщение. Используется везде, где уходит текст человеку
  (router.Send, группы, брифинг, напоминания, итоги дел).
- `internal/action` — короткоживущие opaque id для кнопки/опроса/нумерованного ответа
  (`data/actions.json`, атомарная запись, TTL 24ч): `Store.CreateBatch` создаёт пачку action-id под
  варианты карточки (owner/group/author — чужое нажатие в группе не проходит), `Resolve` — по
  callback, `ResolveNumber` — по чистому «1»–«8» в тексте, `ResolveNativePoll` — по SHA-256 хэшам
  вариантов WhatsApp-опроса (тот же приём хэширования, что у групповых опросов). Payload — точная
  фраза, которую агент должен получить как будто её напечатал человек (не обёртка), поэтому выбор
  «✅ Да» на карточке подтверждения проходит через тот же `explicitYes`, что и обычное «да».
  Для задачи 14 `Batch` ещё хранит `WidgetChatID`/`WidgetMessageID`/`WidgetKind`/`WidgetData`:
  `BindWidget`/`ResolveWidget` (виджет резолвится по owner + ровно тому chat+message, что
  `BindWidget` запомнил — угаданный/старый id для того же owner не пройдёт), `Batch`/
  `UpdateWidgetData` — прочитать/перезаписать последний chat_data (editMessageWidgetData заменяет
  его целиком, поэтому следующий тап должен дособрать его из предыдущего, а не угадывать поля).
- `internal/rich` — канало-нейтральная модель карточки: `Options{Title, Items, Note}` (валидация —
  2–8 вариантов, https-ссылки) и её текстовый рендер (`Text()`), который `internal/render` потом
  превращает в HTML/WhatsApp-разметку. Инструмент агента `show_options` (internal/agent/rich.go)
  вызывается вместо длинного списка сеансов/мест или вопроса да/нет. Доставка по каналу —
  `internal/app/rich.go` (`richManager`, реализует `agent.RichActions`): Telegram — кнопки
  «Выбрать N» + «🎟 Билеты» (url), фото по URL если у одного варианта есть `image_url`; WhatsApp —
  нумерованный текст (+ ссылка отдельной строкой, если render её бы не показал) и в личных чатах
  ещё нативный опрос (`channel.SendPoll` в whatsapp/whatsapp.go, обнаруживается интерфейсом
  `pollSender`, как `GroupChannel()`); WhatsApp-группа — только нумерованный текст (без опроса,
  осознанное упрощение). Нажатие/ответ цифрой/голос в опросе резолвится в `app.incoming` /
  `groupManager.Incoming` / `app.handleTelegramOption` раньше обычного потока сообщений.
  `ZIZ_TG_WIDGETS=on` (по умолчанию off): в личном Telegram-чате `richManager.showTelegram`
  сначала пробует живой виджет (internal/widget) и только при любой ошибке (слишком много
  вариантов, data не влезает, sendWidget вернул ошибку) падает на карточку с кнопками выше; у
  варианта с `image_url` виджет не пробуется совсем — в виджете нет сети, только `data:`/inline
  SVG, а карточка с фото уже умеет показать картинку по URL. 2 варианта с choice «да»/«нет» —
  отдельный шаблон confirm, не options. Тап редактирует то же сообщение (`editMessageWidgetData`)
  через `app.updateWidgetAfterTap`, а не просто отвечает на запрос.
- `internal/widget` — 4 самодостаточных HTML-шаблона Telegram-виджета (options/confirm/status/
  briefing; go:embed, вручную минифицированы, без сети/input/alert, тема через `--tg-theme-*`):
  виджет не может измениться после отправки, поэтому шаблон ничего не знает о содержимом — он
  только читает `TelegramWidget.chatData` (короткие JSON-ключи) и перерисовывается по
  `chatDataChanged`; тап по строке/кнопке — `TelegramWidget.request(<id>)`, где `<id>` — тот же
  короткий id из `internal/action`. `CheckHTML` проверяет оба лимита Telegram (32768 байт и 4096
  после zlib(9) — у всех четырёх шаблонов с большим запасом, ≤1.8 КБ / ≤830 Б). `OptionsData`/
  `ConfirmData`/`StatusData`/`BriefingData.Marshal()` держат chat_data ≤1024 байт и возвращают
  ошибку, если не влезло (вызывающий код падает на обычную карточку, не обрезает втихую).
- `internal/task`: `LinkWidget` — «chatID:messageID» живого статус-виджета дела (задача 14), не
  больше одного на дело; `app.syncTaskStatusWidget` вызывается из `advanceTask` (туда уже сходятся
  ответы заведений, концы звонков и срабатывания `NextCheck» — единая точка) и либо шлёт виджет и
  запоминает ссылку, либо правит то же сообщение; работает даже когда у продвижения дела нет
  текстового ответа (большинство — молчат). Этапы `Task.Plan` превращаются в ✅ (Done)/⏳ (первый
  не Done)/◻️ (остальные). Утренний брифинг — `Agent.BriefingWidget` (те же факты, что у текстового
  `Agent.Briefing`, но без вызова модели) → `app.sendBriefingWidget`, вызывается из
  `scheduler.Scheduler.OnBriefingSent` сразу после текста.
- `internal/imessage` — macOS: читает ~/Library/Messages/chat.db через sqlite3,
  отправляет через osascript. Работает только на Mac с Full Disk Access.
- `internal/group` — нейтральные типы групп и атомарный data/groups.json: нативные и
  текстовые опросы, последний голос участника, дневной счётчик. Обычная переписка группы
  туда не записывается.
- `internal/weather` — Open-Meteo (без ключа): Forecast (мин/макс температура,
  осадки, ветер, api.open-meteo.com/v1/forecast) и AirQuality (PM2.5,
  european_aqi, air-quality-api.open-meteo.com/v1/air-quality) по координатам.
- `internal/rates` — курсы НБ РК из nationalbank.kz/rss/rates_all.xml (USD,
  EUR, RUB); фид уже содержит изменение к прошлому рабочему дню (`change`),
  второй запрос не нужен.
- `internal/speech` — расшифровка голосовых через OpenAI
  POST /v1/audio/transcriptions (multipart), модель ZIZ_STT_MODEL (по
  умолчанию gpt-4o-mini-transcribe). Ключ — OPENAI_API_KEY независимо от
  ZIZ_PROVIDER (Config.OpenAIKey хранится отдельно от Config.APIKey). Язык
  не передаём — модель определяет сама (ru/kk/en). `speech.New("", …)`
  возвращает nil, и Transcribe на nil-клиенте отдаёт ErrUnsupported — так
  вызывающему коду не нужен отдельный nil-чек.
- `internal/mcp` — минимальный клиент Model Context Protocol поверх
  Streamable HTTP (JSON-RPC 2.0): Initialize → notifications/initialized →
  ListTools → CallTool. Ответ сервера может прийти и как обычный JSON, и как
  одно SSE-событие (text/event-stream) — клиент понимает оба варианта;
  Mcp-Session-Id из ответа запоминается и уходит в следующие запросы.
  `Connect(ctx, name, url, token)` — хендшейк + список инструментов одним вызовом.
- `internal/twogis` — 2GIS Catalog API (catalog.api.2gis.com/3.0/items, ключ ZIZ_2GIS_KEY, необязателен):
  поиск заведений с адресом, рейтингом, часами на сегодня, телефонами и WhatsApp.
- `internal/osm` — бесплатный поиск заведений в OpenStreetMap, когда нет ZIZ_2GIS_KEY.
  Основной источник — локальная выгрузка data/places-kz.geojsonseq (osm.Local, поиск в
  памяти, файл перечитывается при изменении). Её делает deploy/update-places.sh на сервере
  (Geofabrik kazakhstan-latest.osm.pbf → osmium tags-filter → export geojsonseq), раз в
  неделю через /etc/cron.weekly/ziz-places. Публичные Overpass-серверы (osm.Client) —
  только запасной вариант: они часто отвечают 502/504. Запрос → категория («ресторан»,
  «барбер», «мойка»…) + кухня («грузинский») + остальные слова как имя/улица. Телефонов
  в OSM мало — недостающий номер агент ищет веб-поиском. Парсить сайт 2gis.kz нельзя
  (правила 2GIS, их внутренний платный API). Общий тип — `internal/places`.
- `internal/voice` — звонки, только stdlib: SIP по UDP (dialer.go: INVITE с digest-auth
  401/407, CANCEL, ACK, BYE, registerAttempt — REGISTER/REGISTER-refresh/unREGISTER, одна
  функция и для `ziz doctor`, и для входящих), STUN для NAT завода, RTP G.711 μ-law/A-law
  с пейсингом по 20 мс и тишиной (rtp.go), минимальный WebSocket-клиент (ws.go), сессия
  OpenAI Realtime (realtime.go: audio/pcmu напрямую, без перекодирования; server_vad,
  500мс тишины — быстрее и предсказуемее semantic_vad на телефонной линии; транскрипция).
  call.go — Service: тест-режим (исходящие на ZIZ_OUTREACH_TEST_TO), не больше 2 звонков
  сразу, 45 с на дозвон, `ZIZ_CALL_MAX` на разговор (по умолчанию 5м), баланс Zadarma
  (ZIZ_ZADARMA_KEY/SECRET) проверяется перед звонком — пустой баланс звонок не начинает.
  Звонок заведению (call_business) — инструмент finish_call (confirmed/declined/
  needs_decision/no_answer); звонок самому человеку (call_me) и входящие на номер Ziz —
  инструменты ask_ziz (передать то, что сказал человек, настоящему Ziz через
  Service.Assistant → agent.Handle, и озвучить ответ) и end_call. converse() — общий
  цикл разговора для обеих ролей (UAC исходящего звонка и UAS входящего), с заменяемым
  набором инструментов (toolHandler) и источником SIP-сообщений (`in`, своим на звонок).
  Итог исходящего звонка приходит в разговор владельца заметкой «[Звонок в … завершён …]»
  через app.callNote; звонок себе (call_me) — через тот же task.Store/Agent.Advance, что
  долгие дела (ниже). Ручной тест на сервере: `sudo -u ziz ./bin/ziz call +7… "что узнать"`.
  `incoming.go` — Service.Listen: REGISTER у провайдера (держит регистрацию свежей,
  обновляет за полпериода до Expires — Zadarma должен знать текущий адрес Ziz, чтобы
  присылать входящие), один общий сокет на все звонки (callRegistry маршрутизирует
  ACK/BYE живого звонка по Call-ID, остальное — новый входящий INVITE или keepalive
  OPTIONS/200). handleIncoming — Ziz отвечает 180/200 с SDP, ждёт ACK (с повторной
  отправкой 200, если INVITE повторился), определяет звонящего по P-Asserted-Identity/
  From (callerNumber) через Service.Identify (телефон → handle, заполняется set_my_phone);
  известному — ask_ziz/end_call и тёплый тон; незнакомому — только end_call и вежливое
  «пишите в Telegram/WhatsApp», без доступа к инструментам дел. Zadarma: АТС 560107,
  внутренний 100 (логин 560107-100, pbx.zadarma.com), CallerID +77273123599.
  «Повиси на линии» (задача 15, hold.go): Service.StartHold звонит в колл-центр,
  Realtime-модель слушает меню и нажимает цифры (press → rtpSession.SendDigits,
  dtmf.go: RFC 4733 telephone-event из SDP-ответа, иначе inband-двухтональник;
  g711.go — кодеры/транскод µ-law↔A-law), очередь пережидается за holdGate
  (detect.go: 8с непрерывного звука после 30с грейса → модель отключена, будится
  на тишине 600мс/скачке громкости/раз в 25с — токены на музыку не тратятся).
  ИИН/карту/кодовое слово модель НЕ вводит (human_answered → дальше человек).
  Оператор ответил → вторая нога к человеку (dialPerson, свой SIP-сокет, 30с)
  → bridgeAudio (bridge.go, RTP-мост на сервере с транскодом; REFER Zadarma
  сознательно не используется) → модель выключается, разговор не слушается и
  не пишется. Лимиты: ZIZ_HOLD_MAX (60м на весь звонок), баланс раз в 10 мин,
  ZIZ_HOLD_PER_DAY (3) на человека (store.AllowHoldToday); тест-режим — только
  ZIZ_OUTREACH_TEST_TO и номера из ZIZ_HOLD_ALLOW. Инструмент hold_for_me
  (internal/agent/hold.go) создаёт Task kind="hold" (виден в активных делах,
  план этапов = статус-виджет); события двигают план без модели
  (app.onHoldEvent, internal/app/hold.go), «оператор ответил» пингуется в чат
  сразу, итог — через Agent.Advance. Номера известных колл-центров —
  data/callcenters.json (ручной список, формат deploy/callcenters.example.json;
  без номера hold_for_me ищет организацию по имени/алиасам, короткие номера
  типа 9999 через SIP-транк не работают — нужны городские).
- `internal/desktop` — Ziz управляет компьютерами людей настоящими мышью и клавиатурой:
  чинит зависший сайт/программу у пожилых, делает задачи. Несколько компьютеров:
  реестр data/devices.json (registry.go; токен у каждого свой, хранится sha256; helpers —
  handle'ы, кто может давать задачи из чата и получает отчёты). CLI на сервере:
  `ziz device add <имя> [tg:…] [--url=http://адрес:8788]` → код подключения `URL#токен`,
  `ziz device list|helper|remove`. Hub слушает ZIZ_DESKTOP_ADDR, а локальная панель
  127.0.0.1:8787 требует `ZIZ_HTTP_TOKEN`: POST /desktop/poll (long-poll Job
  step|screenshot|confirm|say|done; ?os=mac|windows), /desktop/result (скриншот PNG
  base64), /desktop/task (текстом), /desktop/voice (WAV → speech → задача), /desktop/stop.
  OpenAIRunner — Responses API с tool {"type":"computer"} (ZIZ_COMPUTER_MODEL), подсказки
  под Mac/Windows, режим «помощь старшему поколению», safety checks → «Продолжить?».
  Задача от помощника (computer_task) → «say» человеку за компьютером «меня попросили
  помочь» → итог заметкой в разговор помощника. Голосовая просьба за компьютером → итог
  вслух + сообщение помощникам «🖥 Мама попросил(а)…». ZIZ_DESKTOP_TOKEN в .env —
  устаревший вариант одного компьютера «Мой компьютер».
  Самостоятельная регистрация: свежеустановленное приложение шлёт POST /desktop/register
  (ZIZ_DESKTOP_REGISTER=open, по умолчанию) и получает свой токен. Без привязки —
  только управление компьютером. Привязка: приложение берёт код (/desktop/link-code,
  10 мин), человек пишет боту «связать 123456» (это мой компьютер → Owner) или
  «помогать 123456» (помогаю человеку за ним → Helpers); ловится в app.incoming до LLM.
  Запрос со связанного компьютера (/desktop/task, /desktop/voice) идёт в агента от имени
  Owner (hub.Assistant → agent.Handle с пометкой «[С компьютера «X»…]») — весь Ziz:
  память, кино, напоминания и computer_task; ответ уходит на экран (Job «answer»).
  desktop.WithDevice/DeviceFrom в ctx: computer_task с этого компьютера идёт на него
  же и итог показывается там, а не в чате.
  Быстрый путь /desktop/ask (ask.go): {text, screenshot, app, width, height} → Asker.Decide
  (ZIZ_VISION_MODEL, по умолчанию основная модель) выбирает одно: ответ словами,
  point_at{target, explanation} → Asker.Locate (ZIZ_COMPUTER_MODEL «наведи курсор на…»,
  координаты move = ответ, в пикселях скриншота) → Job{answer, text, point}; write_text →
  Job{answer, text, paste}; do_on_computer → обычная задача Runner'а; ask_ziz (только
  связанный компьютер) → hub.Assistant. /desktop/transcribe — WAV → {text}.
- `internal/browser` — headless Google Chrome на сервере через общий `internal/ws` и CDP,
  без Playwright/chromedp. По одной persistent-профиль-сессии на владельца; Chromium держит
  отдельный user-data-dir, профиль сохраняется между задачами, после закрытия сериализуется
  и шифруется AES-GCM через `ZIZ_SECRET_KEY` (во время работы каталог доступен только
  пользователю ziz). Язык ru-KZ, часовой пояс Asia/Almaty, окно 1280×800. Лимит параллельных
  профилей `ZIZ_BROWSER_MAX` (2), простой 10 минут. Перед стартом Chrome получает свой HOME и
  XDG config/cache/data в `<ZIZ_DATA_DIR>/browser/home` (0700), запускается напрямую из
  `/opt/google/chrome/chrome`, если он установлен, и с отключёнными crash reporter/breakpad.
  Старт сессии и Runner происходят в фоне (не задерживают `web_task`); старт Chrome ограничен 20 с,
  его ранний выход сразу виден в результате и Advance, а отфильтрованный хвост stderr логируется.
  У одного владельца одновременно может идти только один `web_task`: повторный вызов возвращает модели
  ID уже работающей сессии и не отменяет её; остановить её можно только через `web_task_stop`, без
  сообщения человеку о штатном `context canceled`. Перед снимком после `Navigate` и клика включены
  `Page`/`Network` и ожидаются `loadEventFired` с сетевой тишиной 500 мс (не более 15 с). User-Agent
  маскирует `HeadlessChrome` той же версией обычного Chrome, Accept-Language — `ru-KZ,ru;q=0.9`.
  Прокси предпочитает IPv4, кратко пробует следующие адреса и логирует только hostname/port запрещённых
  или неудачных соединений — никогда URL path или query.
  `web_task.site` открывается через CDP до первого снимка для модели (не через несуществующую в headless
  адресную строку). Упоминание CAPTCHA/кода в скрипте страницы не является стоп-сигналом: передаём
  человеку только реальный виджет CAPTCHA, поле пароля или кода. Только в этом browser-адаптере Responses API получает рядом с `computer` функции
  `open_url`, `go_back`, `reload`: URL принимает лишь HTTP(S), переход проверяет оплату до и после
  загрузки, а следующий шаг получает свежий снимок. Для Mac/Windows этих функций нет. Пустая после
  15 секунд страница (нет текста и изображений) заканчивает задачу «сайт не загрузился». Фоновые
  компоненты Chrome отключены (sync, component update, pings, OptimizationHints/MediaRouter/Translate/
  AutofillServerCommunication).
  `desktop.OpenAIRunner` управляет им через адаптер `browser.Runner`; отдельного цикла модели нет.
  После `open_url`/`go_back`/`reload` новый снимок возвращается Responses API как `input_image` внутри
  `message`, а не отдельным item — текущий API отклоняет последнее.
  На временный сетевой тайм-аут Responses API есть одна повторная попытка через секунду; HTTP-ожидание
  одного ответа — до 4 минут, но общий лимит browser-задачи остаётся 15 минут.
  CDP-прокрутка всегда передаёт оба `deltaX`/`deltaY`, включая нулевое горизонтальное смещение: Chrome
  отклоняет `mouseWheel`, если хотя бы одного поля нет.
  После `open_url`/`go_back`/`reload` API computer не позволяет прикрепить новый `input_image` к
  `previous_response_id`, поэтому Ziz начинает короткий новый ответ с тем же заданием, статусом
  навигации и свежим снимком; после обычных кликов цепочка остаётся прежней через `computer_call_output`.
  Перед каждым действием CDP проверяются
  URL, поля карты и iframe шлюзов; платёжный экран блокирует действия Ziz. При такой остановке
  сохраняется HTTPS URL главного фрейма либо платёжного iframe: шлюз можно открыть только у себя
  по короткой ссылке живого вида, не в браузере Ziz. Если человек уже подключил Gmail, браузер сам
  заполняет его адрес только в пустом видимом поле e-mail на исходном сайте или его поддомене; сам адрес
  не попадает в промпт модели и не уходит на другие домены. CAPTCHA, пароли, SMS и одноразовые коды
  вводит человек в живом виде. Кнопка брони/записи блокируется до явного «да» в чате: принимается начало сообщения
  «да, бронируй…»/«подтверждаю…», но не «да нет» или «не надо»; подтверждение одноразовое и действует
  15 минут. Но клик самого человека в живом виде — его подтверждение и не блокируется как
  необратимый (защита оплаты остаётся). `web_task` и `web_task_stop` доступны из чата;
  `LinkBrowser` привязывает web_task и computer_task к долгому делу, результат передаётся в
  `Agent.Advance`. Telegram получает итоговый скриншот через sendPhoto. Установка Chrome на
  Ubuntu: `sudo ./deploy/setup-browser.sh`.
- `internal/outreach` — переписка Ziz с заведениями в WhatsApp от имени человека
  (треды в data/outreach.json). `StartRFQ` добавляет в test-режиме шапку
  `[Место N: …]`: ответ тестового администратора с `N:` в начале попадает ровно
  в этот из параллельных тредов, а не в последний открытый. См. «Брони через
  WhatsApp» ниже.
- `internal/rfq` — параллельный запрос предложений в `data/rfq.json` (задача 16):
  `RFQ{Brief, Venues, Quotes, Deadline, TaskID}` и нормализованный
  `Quote{Available, PricePerPerson, Total, Deposit, Conditions…}`. Чистый слой
  сам валидирует 2–8 мест и максимум два активных RFQ на владельца, хранит
  привязки дочерних WhatsApp-тредов/звонков и ранжирует «лучшее по цене»/
  «лучшее по условиям». `app/rfq.go` создаёт родительское `Task.Kind="rfq"`,
  параллельно отправляет единый запрос, собирает структурированное извлечение
  модели (с консервативным локальным фолбэком), задаёт не более одного уточнения
  месту, в дедлайн показывает rich-карточку/опрос и при выборе бронирует одно
  место, а остальные вежливо закрывает. Включение: `ZIZ_RFQ=on`; дедлайн —
  `ZIZ_RFQ_TIMEOUT` (по умолчанию 3h). Звонок без явно распознанных рабочих часов
  не делается.
- `internal/web` — публичный HTTP-сервер (`ZIZ_PUBLIC_ADDR`, по умолчанию
  127.0.0.1:8790; снаружи виден через reverse proxy на `ZIZ_PUBLIC_URL`) — отдельно
  от локальной панели `ZIZ_HTTP_ADDR`: `/v1/chat` и `/v1/send` требуют Bearer-токен
  `ZIZ_HTTP_TOKEN`, а без него выключены. `web.New` сразу
  поднимает `/`, `/privacy` (нужна для Google OAuth) и `/healthz`; другие пакеты
  регистрируют свои маршруты через `web.Handle` (например `/oauth/google/callback`
  в `app.serve`). Миддлвары: лимит тела 1 МиБ, таймаут 20с, заголовки безопасности,
  логирование без query-параметров и с редактированием токенов из `/s/…`.
  `web.OneTimeLink` подписывает токены HMAC-SHA256 с ключом `ZIZ_SECRET_KEY`, TTL и
  однократным погашением. Живой вид `/s/<token>` — 15 минут; GET-предпросмотр не погашает
  ссылку, браузер владельца погашает её отдельным POST. После погашения выдаётся HttpOnly,
  Secure cookie; `/s/view/<id>` передаёт снимки и действия человека только его браузеру.
  Страница явно запрещает вводить данные карты, а доступный HTTPS-адрес оплаты можно открыть
  у себя, не вводя данные через Ziz. Одноразовые ссылки задачи 0 теперь реализованы;
  `deploy/setup-tunnel.sh` (Cloudflare Tunnel) ещё не сделан.
- `internal/crypt` — AES-256-GCM для секретов на диске (сейчас — токены Google),
  ключ `ZIZ_SECRET_KEY` (32 байта, base64; `openssl rand -base64 32`), также шифрует
  сохранённые профили облачного браузера после закрытия Chrome.
- `internal/google` — OAuth 2.0 (authorization code + PKCE) на чистом net/http для
  одного человека за раз: `Connect(handle, scopes)` → ссылка на вход Google (её
  модель отдаёт человеку как есть), `Callback` обменивает код на токен,
  `Token(ctx, handle)` отдаёт живой access-токен (сам обновляет по refresh-токену).
  Скоупы запрашиваются инкрементально (`include_granted_scopes=true`) — задача 2
  (календарь) добавит свои без потери доступа к почте. Токены — в
  `data/google.json`, зашифрованы `internal/crypt`. `prompt=consent` ставится
  только при первом подключении или расширении скоупов — иначе Google не всегда
  выдаёт refresh-токен повторно.
- `internal/mail` — Gmail REST API (`Client`: Search/Get/CreateDraft/SendDraft/
  History/Profile) и дешёвые правила важности письма (`Candidate`, пропуск
  рассылок по лейблам Gmail) + состояние опроса на человека в data/mail.json
  (`Watch`: history id, дневной лимит уведомлений). `Get` отдаёт текст без HTML
  и вложений, обрезанный до ~4000 символов. Заготовка под `mail.Provider` для
  IMAP (mail.ru/Yandex, пароль приложения через одноразовую веб-форму, не в
  чат) — пока не сделана, но формы `Message`/`Full`/`Draft` этому не мешают.
  Инструменты агента (internal/agent/mail.go): `connect_email`, `email_search`,
  `email_read`, `email_draft_reply` (только готовит черновик), `email_send_draft`
  (ТОЛЬКО после явного «да» в чате — это в описании инструмента и в persona.go),
  `email_disconnect`, `set_mail_notify`. Тестовый режим (`ZIZ_OUTREACH=test`):
  ответ незнакомому адресату реально уходит на `ZIZ_MAIL_TEST_TO`, в тексте и
  превью — пометка, человеку это не показывается.
  Фоновый опрос (`app.watchMail`, раз в `ZIZ_MAIL_POLL`, по умолчанию 5м): по
  history id, дешёвые правила → для кандидатов один короткий вызов модели
  (`agent.JudgeEmail`) → в чат идёт `[Пришло письмо от … Ответить?]`, как
  обычная системная пометка (аналог ответа заведения). Лимит уведомлений в день
  — `ZIZ_MAIL_NOTIFY_LIMIT`, тихие часы 22:00–09:00 зашиты (`mail.QuietHours`).
  `agent.Agent.Briefing` добавляет туда же 1–3 важных письма за ночь той же
  логикой. Включается у человека автоматически при подключении почты,
  выключается/включается фразой (`set_mail_notify`).
- `internal/calendar` — календарь Ziz: интерфейс `Provider` (List/FreeBusy/Get/
  Create/Update/Delete) с двумя реализациями за `calendar.Service.Provider(handle)`
  (решает сам, какую отдать):
  - Google Calendar (`GoogleClient`, REST v3 на calendars/primary) — доступен,
    когда у handle уже есть скоуп `google.ScopeCalendarEvents` (тот же OAuth-клиент,
    что почта в задаче 1, инкрементальный скоуп — свой ZIZ_GOOGLE_CLIENT_ID не нужен);
  - встроенный календарь Ziz (`Store`, data/calendar.json, атомарная запись) — всегда
    доступен, даже без Google. У каждого handle свой секретный ICS-токен
    (`Store.Token`); подписка `ZIZ_PUBLIC_URL/cal/<token>.ics` отдаётся `app.handleICSFeed`
    через `internal/web`, рендерит `calendar.BuildICS` (RFC 5545: VTIMEZONE на реальном
    смещении `loc` — у Asia/Almaty нет перехода на лето с объединения часовых зон
    Казахстана в 2024-м, поэтому один STANDARD-блок без RRULE; VALARM за `LeaveLead`
    (30 мин) до начала; экранирование и перенос строк по 75 октетов, не разрывая UTF-8).
  Заготовка под IMAP (mail.Provider-подобный интерфейс) не делалась — Provider уже
  достаточно абстрактен для будущего третьего источника.
  Инструменты агента (internal/agent/calendar.go): `connect_calendar` (отдаёт обе
  ссылки — `ics_url` всегда, `google_connect_url` если Google настроен на сервере),
  `calendar_list`, `calendar_free_slots` (окна дня без учёта пробок), `calendar_add_event`
  (при пересечении с другим событием НЕ создаёт, возвращает `conflict` — модель должна
  переспросить человека и повторить с `force:true`), `calendar_update_event`,
  `calendar_delete_event` (ТОЛЬКО после подтверждения — как `email_send_draft`).
  `Agent.ScheduleEvent` — общая точка для автодобавления: создаёт событие в активном
  провайдере и, если есть адрес, напоминание «пора выезжать» за `calendar.LeaveLead`
  тем же механизмом, что `set_reminder` (отдельного планировщика не потребовалось).
  Вызывается из `close_business_chat` (internal/agent/business.go, поля `starts_at`/
  `address`/`duration_minutes`/`people` — структурированный итог брони) и из
  `app.scheduleCallEvent` после звонка (`voice.Result.StartsAt/Address/People`,
  заполняет голосовая модель через расширенный `finish_call`). `agent.Agent.Briefing`
  добавляет события дня той же логикой, что почта.
- `internal/task` — долгие дела, которые живут между сообщениями, днями и перезапусками
  сервера («найди барбера на субботу и запиши», «следи за билетами и купи, когда появятся»).
  Чистый слой данных: `Task{ID, Owner, Goal, Status, Plan []Step, Notes, Waiting, Links,
  NextCheck, Deadline, DeadlineNotified}` в data/tasks.json (атомарная запись, как
  outreach/calendar); `Store.Due`/`Overdue` — для тика планировщика, `FindByLink` — чтобы
  ответ заведения/конец звонка нашёл своё дело, `Locker` — мьютекс на ID дела (события по
  одному делу не продвигаются параллельно; `Advance` блокируется на нём, а не ставит
  события в отдельную очередь — для редких событий дела разница не важна).
  Двигатель — `agent.Agent.Advance(ctx, taskID, event)` (internal/agent/task.go): внутренний
  прогон через тот же цикл инструментов, что `Handle` (вынесен в `runConversation`, общий для
  обоих), но, в отличие от `Handle`, пустой ответ модели остаётся пустым и НИЧЕГО не
  отправляется (без фолбэка на «👍») — большинство продвижений молча обновляют план. Пометка
  (`advanceNote`) зависит от `Task.Kind`: для дел — «[Дело #ID: цель. Событие: …]» (обнови
  план через task_update); для followups (ниже) — мягче, «[Проверка: …] Реши, стоит ли сейчас
  написать» — это и есть «Wake» из задачи 3, без отдельного метода. `app.advanceTask` шлёт
  непустой ответ в чат напрямую через роутер (Send), минуя Handle/dispatch — Advance уже сам
  всё решил и досказал; возвращает, было ли что отправлено — это нужно followups ниже.
  Инструменты: `task_create` (дальше в том же сообщении обычные инструменты с их
  необязательным `task_id` — find_places→contact_business/call_business/set_reminder сами
  привяжутся через `AddLink`), `task_update`, `task_list`, `task_get`, `task_cancel`
  (вежливо закрывает связанные переписки и отменяет связанные напоминания), `task_done`.
  `toolCtx.taskID` — то же самое привязывание происходит само, без явного `task_id`, когда
  инструмент вызван изнутри `Advance` (продолжение дела). Блок «Активные дела» в системном
  промте — `Agent.tasksLine`, до 5 дел, компактно; подробности — `task_get`.
  Хуки на события (app.go): ответ заведения в WhatsApp — `app.incoming` сначала проверяет
  `FindByLink(LinkOutreach, …)`, и если тред привязан к делу, идёт в `Advance` вместо обычной
  пометки в скобках; конец звонка — то же через `voice.Request.Ref` (устанавливается из
  `CallRequest.TaskID`, round-trip без отдельного реестра звонков); `app.watchTasks`
  (тик раз в минуту, `app.tickTasks` — тело тика, вынесено для тестов) — `Due` (наступило
  `next_check`, который дело само поставило через `task_update`) и `Overdue` (дедлайн
  прошёл без результата, бьёт только один раз — `DeadlineNotified`). `web_task` сохраняет
  `LinkBrowser` по id сессии и отправляет её итог в `Agent.Advance`; `computer_task` сохраняет
  тот же вид ссылки по id устройства и тоже продвигает дело через `Advance`. `LinkTicket`
  зарезервирован под задачу 11.
  Напоминания себе (задача 3, docs/tasks/03-proactive.md) — поверх этого же `Task`/`Advance`,
  без отдельной модели/файла: `Task.Kind = "followup"` (вместо "" у дел), `Store.CreateFollowup`
  (what→Goal, why→первая заметка, checkAt→NextCheck), `Store.Active`/`List` фильтруют их
  молча — followup никогда не попадает в «Активные дела» и не упоминается человеку при
  создании (`track_followup`, persona.go: «тихо заведи, не сообщай»); `ListFollowups` — для
  самоинтроспекции модели (`list_followups`), не для пересказа. `close_followup` (done/dropped) —
  то же самое, что task_done/task_cancel, просто терминология задачи 3. Политика «не
  надоедает» живёт в `app.tickFollowup` (internal/app/app.go), а не в движке: тихие часы
  (переиспользует `mail.QuietHours`, 22:00–09:00, не отдельный конфиг), лимит в день
  (`store.User.ProactiveOff/ProactiveDate/ProactiveCount`, `ZIZ_PROACTIVE_MAX_DAY`,
  `set_proactive`) и опт-аут — ни один не тратит попытку, просто откладывают NextCheck;
  Advance реально вызывается только когда все три пройдены. Сказал что-то → `task.Done`
  (больше не повторяет); промолчал → `Attempts++`, бэкофф `2ч·2^attempts` (капа 24ч) до
  `MaxAttempts` (по умолчанию 2), потом `task.Cancel` («dropped»). Протухший тред в WhatsApp
  (`outreach.Stale`, `app.tickOutreach`) — если уже привязан к делу, идёт в `Advance` как
  обычное событие дела; если это разовая бронь без дела — заводится followup с одной попыткой,
  привязанный к треду через тот же `AddLink`, вместо старого безусловного `d.dispatch` (так
  уведомление о протухшем треде тоже уважает тихие часы и дневной лимит).
  Звонок самому человеку (задача 5, docs/tasks/05-calls.md) — тоже поверх `Task`/`Advance`:
  `Task.Kind = "call_me"` (`Store.CreateCallMe`, цель → Goal, время звонка → NextCheck),
  тоже невидим в «Активные дела» (как followup). Но в отличие от followup и обычного дела,
  `app.tickCallMe` на `Due` не зовёт `Advance` сразу — сначала реально звонит
  (`voice.Service.Start` с `Request.CallMe=true`), `Advance` вызывается только когда звонок
  закончится (событие «звонок тебе завершён: …»), через тот же `req.Ref`-колбэк, что у
  call_business. `set_my_phone`/`call_me` — инструменты агента (internal/agent/calls.go);
  номер — `store.User.Phone` (`Store.SetPhone`/`FindByPhone`, для WhatsApp берётся сам из
  хэндла). Дневной лимит звонков (заведениям и себе вместе) — `ZIZ_CALLS_USER_MAX_DAY`,
  `store.User.CallsDate/CallsCount`, проверяется в одном месте — `app.allowCall`/
  `markCallSent`, общем и для `SetCaller`-колбэка (call_business), и для `tickCallMe`.
  Входящий звонок на номер Ziz — `app.onIncomingCall`: известному номеру (`Known=true`)
  шлётся заметка в его же разговор «[Только что завершился твой звонок …]» (то, что
  обсудили через ask_ziz, уже в истории — `Service.Assistant` зовёт `agent.Handle` прямо
  во время звонка); незнакомому — просто лог, разговора для него нет.
- `internal/store`, `internal/scheduler`, `internal/httpapi`, `internal/config`.
- `deploy/` — systemd-сервис и deploy-server.sh (Ubuntu-сервер),
  launchd plist (Mac), скрипты для отдельного macOS-пользователя.

## Хэндлы (id собеседника)
- Telegram: `tg:<chat_id>`; WhatsApp: `wa:<jid>`; iMessage: `+7…` или email.
- Группы: `tgg:<chat_id>`, `wag:<jid>@g.us`, `img:<chat guid>`; это отдельные
  владельцы истории, дел и напоминаний. Автор группы остаётся личным хэндлом.
- Allow-list принимает также `@username` (TG) и `+7…` для WhatsApp.

## Групповые чаты
- Включение: `ZIZ_GROUPS=off|test|live` (по умолчанию off), `ZIZ_GROUP_ALLOW` —
  запятая из group-хэндлов для test, `ZIZ_GROUP_MAX_DAY` — ответов в группу в день
  (100). В test неразрешённая группа получает одну фразу и Ziz выходит; id есть в
  логе и в `/ziz id`. Операторская `ZIZ_OPERATOR_CHAT` обрабатывается раньше и не
  попадает в этот слой.
- В историю/модель проходят только обращение к Ziz или реплай ему (и голос текстового
  опроса). Личные память, почта, календарь, коннекторы и компьютеры недоступны;
  подтверждение браузерного действия привязано к автору. Живой вид/оплата из группы
  приходят в личку автору, в группе — только краткий статус.
- Telegram: privacy mode BotFather остаётся включён; триггеры — @бот, reply, `/ziz`;
  опросы нативные неанонимные. WhatsApp фильтрует MentionedJID, цитату Ziz или
  начало `Ziz,`/`Зиз:` локально; опросы нативные. iMessage style 43 и текстовые
  опросы готовы, но остаются выключенными до ретранслятора задачи 6:
  `ZIZ_IMESSAGE_GROUPS=on` ставить только после него.

## Город пользователя (не спрашиваем напрямую)
- Хранится в профиле (store.User.City, 0 = неизвестен). Координаты НЕ храним.
- Агент сам вызывает set_city, если город понятен из текста/ориентиров.
- Неизвестен → ответ по ZIZ_DEFAULT_CITY с мягкой оговоркой «если ты в другом городе — напиши».
- Геолокация из Telegram/WhatsApp → NearestCity (≤80 км) → сохраняем город.
- Telegram: при первом контакте с неизвестным городом после ответа Ziz
  показывает кнопку «📍 Отправить мой город» (request_location).

## Как добавлять навык
Новый инструмент — в `internal/agent/tools.go`: описание, JSON-схема, run().
Модель сама решает, когда вызывать. Факты (цены, расписания) — только из
инструментов, не выдумывать.

## Афиша (не кино): концерты, театр, стендап, спорт, туры, детям, искусство
- tRPC-процедуры нашлись в JS-бандлах страниц /ru/concert, /ru/theatre и т.д.
  (как и sessions.findMovies для кино — сайт — Next.js, в чанке конкретной
  страницы ищется `.useSuspenseQuery`/`.useQuery` рядом с именем процедуры).
  `events.findEvents` — листинг (startDate, endDate, eventTypeId, lang);
  `events.getSessions` — сеансы одного события ({id}).
- Категория — `eventTypeId` (не то же самое, что `city`): `kino.Categories` /
  `FindCategory` (internal/kino/categories.go) — concert=3, theatre=4,
  standup=11, sport=5, tours=8, family=9, art=1, entertainment=10, other=6.
- Важная ловушка (нашли живым запросом): поле ответа `event_type_name` —
  это суббренд площадки («Punch Club», «Stand Up Camp»), НЕ категория.
  `kino.Client.Events` берёт Category/CategorySlug из запроса (которую сами
  передали), а не из этого поля — иначе на стендапах название категории
  было бы названием клуба.
- buy_url события: `/ru/event/{categorySlug}/{eventId}/tickets/{sessionId}`
  (отличается от кино: без cinemaId/cityId — у события одна площадка).
- Инструменты агента: `kino_events(category?, query?, days?, city?)` — без
  category сразу пробегает все категории (кап 6 на категорию, 24 всего),
  для «куда сходить на выходных»; `kino_event_sessions(event_id, category, city?)`
  — сеансы одного события, category та же, что вернул kino_events (нужна
  только для buy_url). persona.go просит 2–3 варианта из разных категорий,
  а не список.

## Утренний брифинг
- `store.User.BriefingTime` — локальное "HH:MM", пусто = выключен.
  `BriefingSent` — дата (YYYY-MM-DD) последней отправки, чтобы не слать дважды
  за день. `BriefingOffered` — Ziz уже предлагал, второй раз не предлагает.
- Инструменты агента: `set_briefing` (включить/выключить/изменить время),
  `briefing_offered` (отметить, что уже предложил — вызывается сразу после
  предложения, независимо от ответа), `get_weather`, `get_rates` (факты для
  обычных вопросов «что по погоде», «какой курс»).
- `scheduler.Scheduler.Briefing` (интерфейс `Briefing(ctx, handle) (string, error)`,
  реализует `*agent.Agent`) — раз в тик проверяет `store.DueBriefings`, просит
  агента собрать текст (погода + смог + курс + напоминания на сегодня одним
  промптом без tool-use) и отправляет через тот же `Sender`, что и напоминания.
  Пропущенный более чем на 4 часа брифинг (бот был выключен) — не шлётся,
  но день отмечается обработанным. `Agent.Briefing` группирует факты по секциям
  (`briefingSection`: 🌤 Погода, 💱 Курсы, 📅 Сегодня, ✉️ Почта — только те, где есть
  факты) и просит модель оформить карточкой с жирным заголовком-датой и жирными
  заголовками секций; `internal/render` превращает это в настоящую карточку в
  каждом канале, как и обычные сообщения.
- persona.go сам решает, когда предложить брифинг: один раз, не на первом
  сообщении, не навязчиво — через системный промпт (`systemPrompt` в
  persona.go), а не через отдельный «скрипт».

## Голосовые сообщения
- `app.Host.IncomingVoice(handle, audio []byte, mime string, ids...)` —
  параллель `Incoming`/`IncomingLocation`. Канал скачивает голосовое
  целиком в память (на диск не пишем) и отдаёт байты сюда; `app.incomingVoice`
  (internal/app/app.go) расшифровывает через `internal/speech` и кормит
  агенту текст, обёрнутый в `[Голосовое сообщение, распознано автоматически…]`
  — тот же приём, что у `incomingLocation`, модель сама решает, насколько
  доверять расшифровке, и может переспросить, если она сомнительная.
- `app.MaxVoiceDuration` (3 минуты, internal/app/channel.go) — общий лимит
  для Telegram и WhatsApp. Длиннее лимита — канал НЕ скачивает файл, сразу
  зовёт `Incoming` с текстом-подсказкой «попроси покороче», как телеграмный
  `/start` подставляет свой текст.
- Telegram: `telegram.Client.Poll` разбирает `message.voice` и `message.audio`
  в `Voice{FileID, MIME, Duration}`; `DownloadFile` — getFile → скачивание по
  `/file/bot<token>/<path>`. Обрабатывается прямо в `serve()` (Telegram не
  плагин), не через Host.
- WhatsApp: `e.Message.GetAudioMessage()` → `cli.Download(ctx, audio)`
  (whatsmeow сам расшифровывает медиа) → `Host.IncomingVoice`.
- Нет OPENAI_API_KEY (например ZIZ_PROVIDER=anthropic без него) —
  `app.speech` == nil, голосовые вежливо не поддерживаются, текстом агент
  отвечает как обычно.
- «Печатает…» на время расшифровки — `app.showTyping` (общий хелпер,
  его же использует воркер диспетчера во время ответа модели).

## MCP-серверы (дополнительные инструменты агента)
- `ZIZ_MCP_SERVERS=имя=url,имя2=url2` — список через запятую. Токен сервера
  (если нужен) — `ZIZ_MCP_<ИМЯ>_TOKEN` (имя в верхнем регистре); поддерживает
  `keychain:...` как остальные секреты.
- При старте (`internal/app/app.go:connectMCPServers`) Ziz подключается к
  каждому серверу (`mcp.Connect`, таймаут 15с), берёт его `tools/list` и
  передаёт в `agent.New(..., []agent.MCPServer)`. Сервер недоступен — Ziz
  пишет warning в лог и работает без него, остальное не ломается.
  `ziz doctor` тоже подключается к каждому серверу и печатает число инструментов.
- Инструменты каждого сервера регистрируются в агенте с префиксом
  `<имя_сервера>__<инструмент>` (`internal/agent/tools.go:mcpTools`), чтобы
  разные серверы и встроенные инструменты никогда не пересекались по имени.
  JSON Schema инструмента (`inputSchema`) используется как есть — совпадает
  по форме с `claude.Tool.InputSchema`.
- Вызов идёт через `mcp.Client.CallTool`; если текстовый результат — валидный
  JSON, он передаётся модели как есть (`json.RawMessage`), иначе как строка.
- Первый подключённый сервер — Parallel Search MCP (`mcp.parallel.ai/mcp`),
  бесплатный веб-поиск без ключа (keyless, для личного использования,
  документация — docs.parallel.ai/integrations/mcp). persona.go подсказывает
  агенту искать через `search__web_search`, когда нужен свежий факт (часы
  работы, новости, цены), которого нет в других инструментах.

## Личные MCP-коннекторы и OAuth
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

## Как работать с проектом (важно)
- Меняй код прямо в этой папке. Никаких архивов/tgz и копий проекта.
- После правок: `make test`, затем сборка:
  `make build` (bin/ziz, Mac) или `make wa` (bin/ziz-wa, с WhatsApp).
  Для сервера: `make wa-server` → `deploy/deploy-server.sh user@host`.
- Не перезаписывай бинарники в bin/ на месте копированием — macOS убивает
  такой бинарник (кэш подписи). Только пересборка через go build.
- `.env` содержит ключи — не печатать его содержимое, не коммитить.
- Новая функциональность — отдельный файл, не дописывай в существующий большой (особенно
  `internal/app/app.go`-наследники и `serve()` в internal/app/serve.go — туда тянет дописать
  ещё одну ветку или `wg.Add(1); go func(){...}()`; вместо этого — своя функция `startX` в своём
  файле). Не-тестовый .go-файл в `server/` не должен превышать 500 строк — `internal/lint`
  проваливает тесты, если это случится.

## Запуск
- `./bin/ziz-wa doctor` — проверка ключей, каналов, kino.kz, MCP-серверов.
- `./bin/ziz-wa` — бот (Telegram + WhatsApp). `./bin/ziz-wa chat` — в терминале.

## Каскад моделей (локальная → облачная)
- `internal/router` реализует agent.LLM: сначала локальная модель (Ollama на сервере,
  OpenAI-совместимый Chat Completions — `internal/local`), облачная (ZIZ_MODEL) — когда:
  локальная сама вызвала инструмент `escalate`; ошибка/таймаут (ZIZ_LOCAL_TIMEOUT);
  пустой ответ; неизвестный инструмент или битые аргументы; сообщение длиннее
  ZIZ_LOCAL_MAX_INPUT; больше ZIZ_LOCAL_MAX_STEPS вызовов за одно сообщение.
- Эскалация «липкая» в пределах одного сообщения: `claude.WithTurn(ctx)` в agent.Handle,
  состояние — `claude.TurnFrom(ctx)`. Новое сообщение снова начинается с локальной.
- В логах: `answered … model=local|cloud`, `llm escalated to cloud reason=…`.
- Режимы ZIZ_ROUTER: local-first (по умолчанию, если задан ZIZ_LOCAL_URL+ZIZ_LOCAL_MODEL),
  cloud, local. У qwen3* «размышления» выключены (/no_think), ZIZ_LOCAL_THINK=on — включить.
- Установка Ollama и подбор модели под железо: deploy/setup-local-llm.sh (на сервере).
- `ziz doctor` проверяет обе модели и показывает скорость локальной.

## Брони через WhatsApp (рестораны, барберы, салоны…)
- Поток: find_places (2GIS) → человек выбирает → contact_business пишет администратору
  в WhatsApp с номера Ziz → ответ администратора app.incoming узнаёт через
  `outreach.Incoming` (ДО белого списка — заведений в нём нет) и кладёт в разговор
  владельца заметкой «[Заведение «…» ответило …]» → агент решает: подтвердить человеку
  и close_business_chat / спросить человека (другое время, депозит) / ответить сам
  через business_reply. Открытые переписки с последними сообщениями — в системном промпте.
- Нет ответа ZIZ_OUTREACH_TIMEOUT (15m) — app.watchOutreach говорит человеку. Треды
  старше суток закрываются как expired.
- Режимы ZIZ_OUTREACH: test (по умолчанию) — ВСЕ сообщения заведениям уходят на
  ZIZ_OUTREACH_TEST_TO с шапкой «🧪 ТЕСТ … для «Название» (+7…)», отвечаешь с этого номера
  как администратор; live — пишет в реальный номер заведения; off.
- В тесте: говоришь с Ziz в Telegram, а «администратором» отвечаешь в WhatsApp. Пока у
  треда открыта переписка, сообщения с тестового номера в WhatsApp считаются ответами
  заведения, а не сообщениями тебе.
- Параллельный подбор лучшего места (`ZIZ_RFQ=on`): после одного явного «да» на
  «пишу им?» `request_quotes` создаёт Task kind `rfq` и шлёт 2–8 одинаковых
  запросов: по WhatsApp, а места без WhatsApp — звонком только в известных
  рабочих часах. Ответ разбирается в цену/чек, депозит, доступность и условия;
  один раз можно уточнить недостающие безопасные детали. Когда ответили все или
  наступил `ZIZ_RFQ_TIMEOUT` (3h), приходит карточка сравнения: Telegram —
  виджет/кнопки, WhatsApp — нумерованный список и опрос, группа — опрос топ-3.
  Выбор запускает бронь выбранного места; остальным WhatsApp-тредам уходит
  «Спасибо, выбрали другое место». В test все первые сообщения имеют
  `[Место N: <название>]`; для ответа за место напиши `N: …`.
- Live только через официальный WhatsApp Business API: whatsmeow-номер банят за
  сообщения незнакомым. Следующий шаг — звонок через Zadarma, если не ответили.

## Прод-сервер
- Ziz работает на заводском сервере botest (Ubuntu 26.04, x86_64), systemd-сервис `ziz`
  в /opt/ziz под пользователем ziz. Доступ: `ssh botest@100.95.143.21` (Tailscale),
  в локальной сети 192.168.1.85.
- Деплой только с Mac: `make test && make wa-server && deploy/deploy-server.sh botest@100.95.143.21`.
  Скрипт сам берёт бинарник с WhatsApp, раскрывает ключи из Keychain, переносит
  state.json и whatsapp.db только при первой установке.
- Логи: `ssh -t botest@100.95.143.21 sudo journalctl -u ziz -f`.
- Выгрузка заведений OpenStreetMap: `scp deploy/update-places.sh botest@100.95.143.21: &&
  ssh -t botest@100.95.143.21 bash update-places.sh --install` (один раз; дальше сама раз в неделю).
- Сессия WhatsApp живёт на сервере — не запускать `bin/ziz-wa` на Mac с той же
  папкой data/ (и вообще одну копию бота на один токен/номер).

## Состояние (ноябрь 2026)
- Работает: Telegram (@Act1on1Bot), WhatsApp (номер +77077287356, WhatsApp
  Business, привязан как связанное устройство), kino.kz (кино + афиша —
  концерты/театр/стендап/спорт/туры/детям/искусство/развлечения), память,
  напоминания, погода+смог (Open-Meteo), курс валют (НБ РК), утренний
  брифинг по расписанию, голосовые сообщения в Telegram и WhatsApp
  (расшифровка через OpenAI), MCP-клиент с веб-поиском (Parallel, keyless),
  поиск заведений (OpenStreetMap / 2GIS), брони через переписку в WhatsApp и
  голосовые звонки через Zadarma + OpenAI Realtime (оба в тестовом режиме),
  почта (Gmail): подключение через OAuth, поиск и чтение писем, ответ только
  после подтверждения в чате, фоновые уведомления о важных письмах и их же в
  утреннем брифинге (тестовый режим ответов — на `ZIZ_MAIL_TEST_TO`); календарь —
  Google Calendar (тот же OAuth, доп. скоуп) или встроенный Ziz с .ics-подпиской,
  свободные окна перед тем как предлагать время, подтверждённые брони (WhatsApp и
  звонки) сами попадают в календарь с напоминанием «пора выезжать». Нужен
  публичный HTTPS-адрес (`ZIZ_PUBLIC_URL`) для OAuth-callback и .ics-ссылок —
  минимальный `internal/web` под это сделан, полноценная задача 0 (туннель, generic
  одноразовые ссылки) — нет; долгие дела (task_create/task_update/…) — переживают
  сообщения, дни и перезапуск сервера, сами продвигаются по ответу заведения, концу
  звонка и собственным срокам проверки (пока без computer_task/облачного браузера —
  те к делам не подключены); Ziz сам пишет первым — тихие напоминания себе
  (track_followup) поверх того же механизма, с тихими часами 22:00–09:00, дневным
  лимитом (`ZIZ_PROACTIVE_MAX_DAY`) и опт-аутом (`set_proactive`), протухшие
  переписки в WhatsApp сами становятся таким напоминанием, если не часть дела;
  звонок самому человеку (call_me/set_my_phone) поверх того же `Task`/`Advance` — звонит,
  когда наступает время, а не сразу зовёт Advance; входящие звонки на номер Ziz —
  REGISTER у Zadarma, ask_ziz/end_call голосом для своего человека (определяется по
  номеру через set_my_phone), вежливый отказ незнакомцу (оба в тестовом режиме, как и
  исходящие звонки заведениям); «повиси на линии» (задача 15, hold_for_me) — Ziz сам
  проходит IVR-меню (DTMF), молча ждёт оператора до часа и соединяет его с человеком
  RTP-мостом (код готов и покрыт тестами, живой звонок в реальный колл-центр ещё не
  проверялся); красивые ответы — Markdown рендерится в HTML/WhatsApp-разметку
  без звёздочек и голых ссылок, карточки с выбором (`show_options`) показываются кнопками в
  Telegram и нумерованным текстом/нативным опросом в WhatsApp, нажатие/ответ продолжает диалог
  тем же выбором, брифинг/итог брони/статус дела приходят карточками (Mini App — задача 13,
  шаг 4 — не делали); живые Telegram-виджеты (задача 14, `ZIZ_TG_WIDGETS=off` по умолчанию) —
  те же show_options/брифинг/статус дела в личном чате как живой виджет вместо карточки с
  кнопками, с автоматическим откатом на карточку при любой ошибке — нужна живая проверка после
  деплоя (виджеты — новая часть Bot API, вживую с реальным клиентом ещё не проверялись).
- Параллельный запрос предложений (задача 16) готов в коде, выключен по умолчанию
  (`ZIZ_RFQ=off`): `data/rfq.json`, один явный confirm на 2–8 мест, тестовая
  маршрутизация `N:`, структурированное извлечение ответа, сравнение и выбор с
  отказом остальным. Нужен живой тест из TODO.md после включения `ZIZ_RFQ=on`.
- iMessage: ждёт активации номера на iPhone / отдельного Apple ID. Голосовые
  в iMessage не разбираются (не входили в задачу).
- Группы: Telegram и WhatsApp готовы в `ZIZ_GROUPS=test|live`; общий слой хранит
  только обращения/ответы и опросы. iMessage style 43 подготовлен, но отключён до
  задачи 6 (`ZIZ_IMESSAGE_GROUPS=on` после её деплоя).
- Идеи в очереди: время намаза Aladhan в брифинг, SMS-канал (USB-модем /
  Android-шлюз), бронь kino.kz до экрана оплаты, продакшн-WhatsApp (Business API),
  другие MCP-серверы (например документация/код).
