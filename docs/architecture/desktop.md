# Пакет / раздел: desktop

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/desktop` — Ziz управляет компьютерами людей настоящими мышью и клавиатурой:
  чинит зависший сайт/программу у пожилых, делает задачи. Несколько компьютеров:
  реестр data/devices.json (registry.go; токен у каждого свой, хранится sha256; helpers —
  handle'ы, кто может давать задачи из чата и получает отчёты). CLI на сервере:
  `ziz device add <имя> [tg:…] [--url=http://адрес:8788]` → код подключения `URL#токен`,
  `ziz device list|helper|remove`. Hub слушает ZIZ_DESKTOP_ADDR, а локальная панель
  127.0.0.1:8787 требует `ZIZ_HTTP_TOKEN`: POST /desktop/poll (long-poll Job
  confirm|say|answer|linked|done|desk; ?os=mac|windows&agent_desktop=<версия>),
  /desktop/result (для desk — конверт agent-desktop как есть),
  /desktop/task (текстом), /desktop/voice (WAV → speech → задача), /desktop/stop.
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
  Быстрый путь /desktop/ask (ask.go): {text, screenshot, app, width, height, screen_width,
  screen_height} → Asker.Decide (ZIZ_VISION_MODEL, по умолчанию основная модель) выбирает
  одно: ответ словами, point_at{target, explanation} → сначала Asker.LocateByRef (снимок
  agent-desktop с `--include-bounds`, совпадение по словам имени элемента → центр bounds,
  масштабированный к пикселям присланного скриншота через screen_width/screen_height —
  задача 45, иначе стрелка улетала не туда на экране шире 1280 точек, например с вырезом),
  при неудаче — старый Asker.Locate (ZIZ_COMPUTER_MODEL «наведи курсор на…» по скриншоту) →
  Job{answer, text, point}; write_text → Job{answer, text, paste}; do_on_computer → обычная
  задача Runner'а; ask_ziz (только связанный компьютер) → hub.Assistant. /desktop/transcribe —
  WAV → {text}.

### Движок управления компьютером (задача 44/45)

- Один движок за `Runner`-интерфейсом: `AgentDesktopRunner` (`agentdesktop.go`) — обычная
  текстовая модель-с-инструментами (`ZIZ_COMPUTER_MODEL`, через `internal/claude`, любой
  провайдер) ведёт [agent-desktop](https://github.com/vercel-labs/agent-desktop) (Apache-2.0)
  на клиенте по дереву доступности: `snapshot(-i)` → модель вызывает
  snapshot/find/click/type/set_value/select/toggle/scroll/press/launch/focus_window/
  wait/screenshot → клиент запускает подпроцесс `agent-desktop <command> <args>`
  (чувствительный текст type/set_value — только через `--stdin`, не в args) → JSON-конверт
  как есть в `Result.Envelope` → `envelope.go` разбирает `{version,ok,command,data,error}`,
  после обычного действия — новый snapshot. `STALE_REF`/`AMBIGUOUS_TARGET` → сразу новый
  snapshot; тот же вызов повторяется ещё раз только если `error.disposition.retry=="safe"`.
  Пустое дерево (игра, canvas, удалённый стол) → фолбэк на их же команду `screenshot`,
  картинка уходит модели как image-блок. Системный промт прямо говорит открывать/переключать
  приложения инструментом `launch`/`focus_window`, а не горячими клавишами Spotlight/Пуск
  (задача 45 — живой тест показал, что без этого модель лезла в Spotlight по клавишам).
  `security.go`: по роли/имени элемента из снимка — останов и Job`{confirm}` перед
  click/type/set_value/select/toggle на пароле, карте, коде, кнопках оплаты/удаления/отправки
  (ru+en regex, как `internal/browserbase`'s `sensitivePage`); тот же файл вычищает из
  имён/значений элементов попытки prompt-injection тем же приёмом, что `browserbase`'s
  `pageData` для текста страниц — текст экрана для модели всегда данные, не инструкции.
  `ZIZ_DESKTOP_SNAPSHOT_MAX_NODES` (по умолчанию 300) режет гигантское дерево (загруженная
  веб-страница, таблица) до разумного размера промпта.
  Учёт — `usage.FeatureComputer`, контекст выставляется в `Hub.Start` (по `Task.Helper`,
  иначе `Task.Device.Owner`), значит действует для обоих путей — и `computer_task` из чата,
  и голосовой/`ask`-запрос за самим компьютером.
- **Задача 45 убрала старый движок (скриншоты + OpenAI `computer` tool, клики по пикселям)
  без фолбэка** — `DispatchRunner` (`dispatch_runner.go`) больше не выбирает между двумя
  движками, он только решает, разрешено ли вообще управлять этим компьютером: клиент,
  который ни разу не сообщил версию agent-desktop на poll, получает текстом «Обновите Ziz
  для Mac/Windows…» и до реального запуска Runner'а не доходит. `OpenAIRunner` (`runner.go`)
  как Go-тип остался — его по-прежнему использует только облачный браузер
  (`internal/app/cloudbrowser.go`, Linux, одна вкладка без вырезов и agent-desktop), к
  Mac/Windows он больше не имеет отношения. `ZIZ_DESKTOP_ENGINE` убран из конфига — выбора
  движков больше нет.
- Job `desk` (`Command`, `Args`, `Stdin` → `Result.Envelope`) — единственный вид задачи,
  который реально доходит до Mac/Windows-клиента; `step`/`screenshot` остались в протоколе
  только для облачного браузера (другая `Hands`-реализация, не настоящий компьютер). Клиент
  сообщает версию agent-desktop на каждом poll (`?agent_desktop=<версия>`, пусто — «нет
  agent-desktop» → `DispatchRunner` отвечает, не пытаясь управлять).
- Клиенты (Mac `AgentDesktop.swift`, Windows `agentdesktop.go`) запускают `agent-desktop`
  подпроцессом и возвращают конверт как есть, не разбирая его; ищут бинарник сначала
  встроенным в приложение, затем в типичных путях установки (`/opt/homebrew/bin`,
  `/usr/local/bin`, PATH) — для разработки или если встроенный бинарник не поставился.
  `fetch-agent-desktop.sh` (закреплён на v1.3.1, вызывается из `make macos`/`make windows`)
  скачивает и кладёт бинарник на **стадию перед сборкой** — `macos/Resources/agent-desktop`
  / `windows/bin/agent-desktop.exe`; релизы agent-desktop — архивы `.tar.gz`, sha256
  проверяется на архиве (это и есть опубликованный хэш релиза), затем `tar` + поиск файла
  `agent-desktop`/`agent-desktop.exe` внутри (раскладка архива не фиксирована) → `chmod +x`
  → `dest`; «уже на месте» проверяется файлом-маркером `<dest>.version`, не хэшем бинарника
  (у бинарника своего устойчивого хэша здесь нет — хэш был у архива). LICENSE/NOTICE
  agent-desktop (Apache-2.0) берутся из архива, если там есть, иначе — raw.githubusercontent;
  на Mac `macos/build.sh` (не Xcode-путь — там это не подключено) переносит бинарник из
  стадии в **`Contents/Helpers/agent-desktop`** внутри `.app` (не `Contents/Resources` —
  там место для данных, не исполняемых файлов) и подписывает его тем же сертификатом, что
  и всё приложение, `--timestamp=none`, **до** подписи `.app` целиком, затем проверяет
  итог `codesign --verify --deep --strict` (падает со внятной ошибкой, если подпись
  разошлась) — так `AgentDesktop.swift` ищет бинарник в `Contents/Helpers`, не в
  `Contents/Resources`. Identity для подписи — `ZIZ_SIGN_IDENTITY`, если задан, иначе первый
  валидный `Apple Development` из `security find-identity`, пропуская строки с
  `REVOKED`/`EXPIRED` (задача 45, второй проход — отозванный сертификат один раз реально
  подписал .app, и macOS убрала его в Корзину как вредоносное).
  кладутся рядом с бинарником и упомянуты в пункте меню «О программе…» (версия agent-desktop
  там же).

## macOS-клиент

- Без окна: иконка ✦ в меню-баре. Как Clicky (github.com/dabit3/clicky): удерживать ⌃⌥
  (`PushToTalk.swift`, глобальный монитор `flagsChanged`; <0.3 с или ⌃⌥+клавиша — отмена)
  → «пилюля» у курсора (`PillView` в `Island.swift`): только три анимированные точки
  (`ThreeDots`) и короткий текст рядом — распознанная речь (Apple Speech ru-RU на устройстве,
  `Listener.swift`; без `NSSpeechRecognitionUsageDescription` или разрешения — WAV →
  `/desktop/transcribe`), затем статус шага; **никаких иконок** — ни приложения, ни Ziz
  (задача 45). Отпустил → скриншот (`Screen.captureShot`, JPEG ≤1280, окна Ziz исключены) +
  текст + имя приложения → POST `/desktop/ask`. Ответ — Job `answer`: text, point (стрелка
  летит по дуге к элементу с подписью, `Overlay.point`) или paste (`TextInserter`: буфер +
  ⌘V в запомненное приложение, старый буфер возвращается) — **без озвучки** (задача 45 убрала
  `Speaker`/`AVSpeechSynthesizer` целиком; голосовой ввод и распознавание остались).
  ⌥Space — остров у выреза (`Island.swift`, `IslandWindows`): сказать или напечатать то же
  самое, тоже через `/desktop/ask`. Токен — в Связке ключей; сам регистрируется, меню
  «Связать с Telegram/WhatsApp…» показывает код. Esc или клик вне острова — стоп/свернуть.
  `voiceAvailable`/`speechAvailable`: без ключей в Info.plist (голый бинарник из Xcode/SwiftPM)
  к микрофону/Speech не обращаемся — иначе macOS убивает приложение.
- **Остров (задача 45)** — `NotchIslandShape` (чёрная форма, флеш с верхом экрана, скруглены
  только нижние углы, с вырезанной «дырой» под вырез — even-odd fill двух подпутей) и
  `IslandGeometry` (чистые функции без AppKit, `Tests/ZizTests/IslandGeometryTests.swift`):
  `notch(screenWidth:safeAreaTop:auxLeft:auxRight:)` читает `NSScreen.safeAreaInsets.top` +
  `auxiliaryTopLeftArea`/`auxiliaryTopRightArea` (nil/0 на внешнем мониторе → `exists=false`,
  форма рисуется без дыры, тот же код); `compact`/`expandedWidth` — размеры «уха» у выреза и
  раскрытой ширины. `IslandWindows.place()` пересчитывает размер под режим (`.input` без
  текста/подсказки — компакт: только точки, без текста — чтобы ничего не попало под сам
  вырез; как только есть что сказать — ширина/высота растут) и двигает окно
  `NSAnimationContext`'ом с «пружинящей» кривой — вниз из выреза. Контент получает верхний
  паддинг ≥ глубины выреза, поэтому текст и кнопки физически не могут оказаться под дырой.
  Состояния: слушаю/думаю — `.input` (точки, без текста), «делаю шаг» — `.working` (подпись),
  подтверждение — новый `.confirm` (текст + кнопки Продолжить/Стоп прямо в острове, не
  системный `NSAlert`; `IslandWindows.confirm(_:) async -> Bool` — continuation, которую
  разрешает тап по кнопке или Esc/клик вне), готово/ошибка — `.answer` (плавно прячется через
  `seconds`). Отдельного «орба» у курсора для ⌥Space больше нет — компакт-состояние острова
  сам играет эту роль; у курсора всего одна «пилюля», общая для ⌃⌥ и ⌥Space-слушания.
- `AgentDesktop.swift` (задача 44/45): Job `desk` → подпроцесс `agent-desktop <command> <args>`
  (`Process`, stdin — pipe для чувствительного текста, stdout — конверт как есть в
  `Result.envelope`); не бросает ошибку на ненулевой exit code — конверт сам несёт
  `ok`/`error`. `Client.send` отдельно перепарсивает `envelope` из `String` в настоящий
  вложенный JSON перед отправкой (Codable иначе заэкранирует его как строку, а серверный
  `json.RawMessage` ждёт значение, не строку). `cachedVersion()` — `agent-desktop --version`
  один раз при старте, идёт в `?agent_desktop=` на каждом poll. Поиск бинарника —
  `pickBinaryPath` (чистая функция, `Tests/ZizTests/AgentDesktopBinaryPathTests.swift`):
  встроенный в бандл (`Bundle.main`) → `/opt/homebrew/bin` → `/usr/local/bin` →
  `~/.npm-global/bin` → PATH (свой парсинг `$PATH`, без сабпроцесса `which`).
  `permissionsReport()` — вызывает `agent-desktop permissions` для меню «Разрешения macOS…».
  Разрешения: `Permissions.missingItems` (Accessibility, Screen Recording) с прямой ссылкой
  на нужный раздел Настроек (`x-apple.systempreferences:…`); при первом запуске —
  `promptMissingPermissionsOnce()` показывает это один раз автоматически, кнопка в меню —
  всегда.
- Legacy убран без следа (задача 45): `Input.swift` (CGEvent-клики по координатам модели),
  `Screen.capturePNG` (полноразмерный скриншот для старого Job `step`/`screenshot`),
  `Overlay.mark` (кольцо на месте клика) — удалены, Job `step`/`screenshot` больше не
  обрабатываются клиентом (сервер их больше не присылает настоящему компьютеру, см. выше).

## Windows-клиент

- Без окна: иконка в трее с меню. Ctrl+Alt+Space открывает панель сверху с полем ввода
  (`EDIT`) + шар у курсора; запись голоса — `winmm` с авто-стопом (`voice.go`). Окна
  исключены из скриншотов (`WDA_EXCLUDEFROMCAPTURE`). Опционально большая кнопка «Помоги»
  (F9). `make windows` → `windows/bin/Ziz.exe` (адрес сервера вшит через
  `-X main.defaultServer`), сам регистрируется и ставит автозапуск (`HKCU\…\Run`).
- `agentdesktop.go` (задача 44/45, `//go:build windows`): то же самое, что `AgentDesktop.swift`,
  на `os/exec` — `agentDesktopPath()` ищет `agent-desktop.exe` рядом с `Ziz.exe`
  (`windows/bin/agent-desktop.exe`, кладёт `fetch-agent-desktop.sh`), иначе через PATH;
  `runAgentDesktop` пишет `Stdin` в `cmd.Stdin` (не в args), не считает ненулевой exit code
  ошибкой (конверт сам несёт `ok`/`error`). `Job`/`Result` здесь проще макОС-версии
  (`main.go`): без point/paste/exec/push — только то, что реально используется этим
  клиентом; `Result.Envelope` — обычный `json.RawMessage` (без обходного перепарсивания,
  которое нужно Swift Codable). `agentDesktopVersion()` — один раз при старте, в
  `?agent_desktop=` на каждом poll.
- Задача 45 убрала на Windows ровно то же, что на Mac: `input.go` (SendInput-клики по
  координатам модели + GDI BitBlt-скриншот для Job `step`/`screenshot`) целиком удалён,
  `screenSize()` переехал в `win32.go` (его отдельно использует позиционирование панели);
  `say()`/`speak()` (PowerShell `System.Speech`) и пункт меню «Озвучивать ответы» убраны —
  голосовой вывод исчез полностью, голосовой ввод (`voice.go`, winmm) остался. Кольцо
  клика (`ui.go`: `showMark`/`hideMark`/окно `ui.mark`) больше никто не включает — живо, но
  неактивно; не тронуто отдельно, чтобы не рисковать недоступной для проверки Windows-UI-
  вёрсткой. Меню «О программе…» (`menuAbout`) показывает версию agent-desktop и
  Apache-2.0-атрибуцию тем же `MessageBoxW`, что и диалог подтверждения.

## Логи «что думает и делает» (задача 46)

- Сервер: `AgentDesktopRunner.Log` (`*slog.Logger`, задаётся в `newDesktopRunner`) пишет
  Info-строку на каждый шаг — номер, `thought` модели (одна фраза перед вызовом инструмента,
  добавлена в системный промт `agentdesktop.go`), команду и аргументы, `ok`/код ошибки,
  сколько элементов в снимке. `thought` и команда едут клиенту и в новом поле `Job.Thought`
  (JSON `thought`, опциональное — старые клиенты просто игнорируют). Текст ввода (`stdin`
  type/set-value, или что угодно на цели, которую `security.go` считает чувствительной) в
  лог не попадает — только `[скрыто, N симв.]`; дерево снимка целиком никогда не логируется.
- Mac: `Log.swift` — `os.Logger(subsystem: "kz.ziz.mac", category: …)`, три категории:
  `agent` (задача, 🧠-мысль и ▶︎-команда перед каждым desk-Job, ✓/✗ результат с кодом и
  временем, подтверждения, финальный ответ), `net` (подключение/регистрация/переподключение,
  смена адреса сервера), `ui` (состояния острова/пилюли, статусы разрешений). Текст — всегда
  `privacy: .public` (это наш отладочный инструмент, не чужой краш-лог); `stdin`/`paste` —
  только длина через `redactedLength(_:)`, тот же принцип, что на сервере.
- Смотреть логи:
  - **Xcode**: консоль внизу при `⌘R` — там же видно `print`/крэши.
  - **Терминал (Mac)**: `log stream --level debug --style compact --predicate 'subsystem == "kz.ziz.mac"'`
    (задача "desktop ux round 3" п.4: задача/шаг/результат/подтверждение в категории `agent` — уровень
    `.notice`, видны даже без `--level`; `--level debug` нужен только на будущее, для мелочей)
    (добавить `&& category == "agent"` и т.п., чтобы сузить).
  - **Сервер**: `ssh botest@100.95.143.21 "journalctl -u ziz -f | grep desk"`.

## Живой тест 18.11, раунд 2 (7 фиксов)

- **do/ask классификатор** (`Asker.Decide`, ask.go): `askInstructions` явно требует do_on_computer для
  любой просьбы с глаголом действия («открой/запусти/создай/перейди/нажми»), даже если в конце она тоже
  про текст («…и напиши отчёт» — это ОДНА задача do_on_computer, не write_text), и явно просит не путаться
  в искажённых распознаванием речи именах приложений («Google Dogs» → «Google Docs»).
- **Память диалога** (`history.go`): `Hub.remember`/`recentContext` держат до 6 последних реплик за 10 минут
  на устройство (`conn.history`), подаются в `Asker.Decide` и прикладываются к instruction do_on_computer —
  короткий ответ на собственный недавний вопрос Ziz («Город Астана» после «какой город?») продолжает
  исходную просьбу, а не обрабатывается как новая.
- **Контент перед действием**: никакой перезаписи на сервере нет и не нужно было — весь путь к
  computer_task идёт через основную модель (persona.go, business.go), которая уже умеет вызывать свои
  инструменты (погода, курс, поиск). Промт теперь явно требует: собрать факты и написать готовый текст
  САМОЙ до вызова computer_task (у исполнителя на компьютере этих инструментов нет), передать его в
  instruction целиком с просьбой вставить как есть; не хватает данных — спросить один раз, не выдумывать.
- **Вставка через буфер обмена** — новый инструмент `paste` в `agentDesktopTools()`/`runClientNativeJob`
  (agentdesktop.go/agentdesktop_tools.go): клиентский Job `Kind:"paste"` (не agent-desktop-команда) — Mac
  (`ClientNativeJobs.swift`: NSPasteboard + CGEvent ⌘V) и Windows (`clientnativejobs.go`: `OpenClipboard`/
  `GlobalAlloc`/`SendInput`, запись/чтение через `RtlMoveMemory`, чтобы не ловить `go vet`'s unsafeptr на
  чужом OS-адресе из `GlobalLock`) сохраняют старый буфер и возвращают его после вставки. Промт просит
  сначала кликнуть в поле/область документа, затем paste — обязателен для canvas-редакторов (Google Docs).
- **open_url** — тот же механизм (`Kind:"open_url"`, Job.URL): Mac `NSWorkspace.shared.open`, Windows
  `ShellExecuteW`, оба — системный браузер по умолчанию. Промт требует открывать адрес только через
  open_url (не set_value/type в адресную строку), что автоматически решает и «открой браузер без названия».
  Остальные новые правила промта: focus_window перед press с конкретным приложением; click+type (не
  set_value) для полей, где дальше Enter; при ACTION_FAILED — другой способ на следующем шаге, не повтор
  того же вызова, сдаваться не раньше трёх попыток.
- **Ложный стоп** (Mac, main.swift): клик вне острова (переключение приложений/вкладок) больше не шлёт
  `/desktop/stop` — только сворачивает НЕзанятую «пилюлю»/остров (`dismissIfIdle`); занятую задачу
  останавливают только явно — кнопка в острове, Esc, слово «стоп/хватит/отмена» (услышанное через ⌃⌥, даже
  во время задачи — `voiceFinished`'s busy-ветка), меню «Стоп», повторный хоткей. Источник остановки
  (`cancel(source:)`) едет в `/desktop/stop {"source":"esc"|"остров"|"голос"|"меню"|"хоткей"}` и в лог
  `Log.agent`. Windows не имел этого бага (Esc уже скопирован на фокус поля ввода, кликов вне окна нет) —
  там просто добавлена передача source (`stopTask(source string)`) для той же серверной строки лога.
- **Логи `desktop: task done`** (`Hub.Start`, desktop.go + `WithStepCounter`, history.go): новые поля
  `steps` (инкрементируется `AgentDesktopRunner.Run`'s циклом через контекст, без изменения интерфейса
  `Runner`) и `reason` (`done`/`stopped:<источник>`/`error`/`max_steps`, источник берётся из
  `conn.stopSource`, выставленного `Hub.Stop`).

## Живой тест, раунд 3 (контент в коде, разрешения, stuck, логи)

- **Контент до действия — теперь в коде** (`plan.go`): раунд 2 решал это только промптом — живой тест
  показал, что исполнитель всё равно сам пошёл на yandex.kz/pogoda. Теперь перед запуском основного цикла
  `AgentDesktopRunner.Run` вызывает `planTask` — одноразовый `tool_use`-запрос той же модели/LLM,
  возвращающий `{action, needs_content, content_request}` (не вызов, если `ContentPrep == nil` — старое
  поведение без нового поля). Если `needs_content` — `ContentPreparer.Prepare(ctx, info, content_request)`
  готовит текст; реализация (`desktopContentPreparer`, `internal/app/desktop_agentdesktop.go`) — обычный
  `*agent.Agent.Handle` с синтетической заметкой «подготовь текст своими инструментами, не придумывай
  факты», т.е. тот же агент и те же инструменты (погода/курс/поиск/документы), что и в мессенджерах;
  `internal/desktop` не может импортировать `internal/agent` (обратная зависимость через `computer_task`),
  поэтому интерфейс `ContentPreparer` объявлен в desktop, а реализация — в app. Готовый текст уходит
  исполнителю первым сообщением задачи (`taskMessage`) с явным «текст уже готов, вставь как есть через
  paste, не ищи сам»; постоянное правило в `agentDesktopSystem` запрещает открывать сторонние сайты за
  фактами, если сам сайт не является целью задачи. Лог `desktop: content` — `request`/`tools` (из
  `agent.WithToolLog`, новый контекстный хук в `runTool`)/`text_len`/`err`.
- **Системные разрешения** (`security.go`): кнопка «Разрешить»/«Allow» (геолокация, камера, микрофон,
  уведомления, «allow … to control») теперь считается `dangerousTarget` наравне с паролем/картой/оплатой —
  исполнитель её нажимает только после `Job{confirm}` и явного «да» человека; кнопка отказа («Не
  разрешать»/«Blocked»/крестик) не матчится и проходит без подтверждения — это и есть ожидаемое поведение
  по умолчанию (промт прямо просит закрывать запрос и продолжать, а не виснуть на нём).
- **Stuck-детекция** (`AgentDesktopRunner.Run`): после каждого шага с реальным действием (не
  snapshot/find/screenshot) сравнивается текст нового снимка с текстом снимка после предыдущего действия;
  совпадение — лог `desktop: stuck` и подсказка модели в tool_result сменить способ; три совпадения подряд —
  задача завершается текстом «застряла», не дожидаясь `MaxSteps`.
- **Логи клиента** (Log.swift, main.swift): все строки категории `agent` (задача/🧠-мысль/▶︎-команда/✓✗-
  результат/подтверждение/стоп/paste/open_url) — теперь `.notice`, а не `.info`: `log stream` без флагов
  их не показывал (macOS по умолчанию скрывает `.info`/`.debug`). Команда в cheat sheet обновлена на
  `--level debug` — для будущих действительно мелких строк, которых пока нет.

## Живой тест, раунд 4 (контент без владельца, изоляция, отказ без текста)

- **Непривязанный компьютер готовит контент** (`internal/agent/isolated.go`): раунд 3 ошибочно требовал
  `info.Owner != ""` — погода/курс/поиск не нуждаются в личности, только личные интеграции (почта,
  календарь, my_data) нуждаются. `desktopContentPreparer.Prepare` больше не падает на пустом `Owner`.
- **Изолированная сессия, не чат** (`Agent.IsolatedAnswer`, новый публичный метод): не грузит
  `historyMessages` в промт и не вызывает `AppendHistory`/`indexMemory` после — служебная просьба и
  «погода в Астане» не всплывают в истории/памяти владельца. Переиспользует `runConversation` (сам цикл
  tool_use — без изменений) через новое поле `toolCtx.toolsOverride`: с `Owner` — весь набор инструментов
  минус `computer_task` (чтобы content-prep не мог рекурсивно запустить ещё одну задачу на компьютере);
  без `Owner` — только `genericToolAllowed` (`get_weather`, `get_rates`, `search__*`).
- **Нет текста — нет исполнителя** (`prepareContent`, plan.go): раунд 3 при ошибке/пустом тексте тихо
  откатывался на обычный `instruction` без текста — живой тест показал, что тогда исполнитель сам создаёт
  документ и просит «пришлите текст». Теперь `needs_content=true` без реального текста (ошибка
  `ContentPreparer`, пустой ответ, или сам планировщик не сказал, что готовить) — это `error` из
  `prepareContent`, `Run` возвращает его немедленно, до первого `a.observe` (ни один Job на устройство не
  уходит).
- **Планировщик строже про «напиши/составь»** (planSystem, plan.go): явно требует needs_content=true для
  любой просьбы «напиши/составь/сделай отчёт/письмо/текст/заметку/список о …», даже на простую тему —
  раньше формулировка допускала false для «несложных» тем.
- **Логи**: `desktop: plan` пишется при каждом вызове планировщика (не только когда needs_content=true);
  `desktop: content` получил поле `owner_present`.

Реестр `data/devices.json` шифруется с контекстом `desktop/registry` и при
первом открытии мигрирует прежний JSON с резервной копией.
