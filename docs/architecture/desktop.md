# Пакет / раздел: desktop

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/desktop` — Ziz управляет компьютерами людей настоящими мышью и клавиатурой:
  чинит зависший сайт/программу у пожилых, делает задачи. Несколько компьютеров:
  реестр data/devices.json (registry.go; токен у каждого свой, хранится sha256; helpers —
  handle'ы, кто может давать задачи из чата и получает отчёты). CLI на сервере:
  `ziz device add <имя> [tg:…] [--url=http://адрес:8788]` → код подключения `URL#токен`,
  `ziz device list|helper|remove`. Hub слушает ZIZ_DESKTOP_ADDR, а локальная панель
  127.0.0.1:8787 требует `ZIZ_HTTP_TOKEN`: POST /desktop/poll (long-poll Job
  step|screenshot|confirm|say|done|desk; ?os=mac|windows&agent_desktop=<версия>),
  /desktop/result (скриншот PNG base64 или, для desk, конверт agent-desktop как есть),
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
  Быстрый путь /desktop/ask (ask.go): {text, screenshot, app, width, height} → Asker.Decide
  (ZIZ_VISION_MODEL, по умолчанию основная модель) выбирает одно: ответ словами,
  point_at{target, explanation} → сначала Asker.LocateByRef (снимок agent-desktop с
  `--include-bounds`, совпадение по словам имени элемента → центр bounds), при неудаче —
  старый Asker.Locate (ZIZ_COMPUTER_MODEL «наведи курсор на…» по скриншоту) → Job{answer,
  text, point}; write_text → Job{answer, text, paste}; do_on_computer → обычная задача
  Runner'а; ask_ziz (только связанный компьютер) → hub.Assistant. /desktop/transcribe —
  WAV → {text}.

### Движок управления компьютером (задача 44)

- Два движка за `Runner`-интерфейсом, выбирает `DispatchRunner` (`dispatch_runner.go`)
  по `ZIZ_DESKTOP_ENGINE` и тому, сообщил ли клиент версию agent-desktop на последнем
  poll: **legacy** `OpenAIRunner` — Responses API с tool `{"type":"computer"}`
  (`ZIZ_COMPUTER_MODEL`), скриншоты и клики по пикселям, safety checks → «Продолжить?»;
  **agent-desktop** `AgentDesktopRunner` (`agentdesktop.go`) — обычная текстовая
  модель-с-инструментами (тот же `ZIZ_COMPUTER_MODEL`, но через `internal/claude`,
  любой провайдер) ведёт [agent-desktop](https://github.com/vercel-labs/agent-desktop)
  (Apache-2.0) на клиенте по дереву доступности: `snapshot(-i)` → модель вызывает
  snapshot/find/click/type/set_value/select/toggle/scroll/press/launch/focus_window/
  wait/screenshot → клиент запускает подпроцесс `agent-desktop <command> <args>`
  (чувствительный текст type/set_value — только через `--stdin`, не в args) → JSON-конверт
  как есть в `Result.Envelope` → `envelope.go` разбирает `{version,ok,command,data,error}`,
  после обычного действия — новый snapshot. `STALE_REF`/`AMBIGUOUS_TARGET` → сразу новый
  snapshot; тот же вызов повторяется ещё раз только если `error.disposition.retry=="safe"`.
  Пустое дерево (игра, canvas, удалённый стол) → фолбэк на их же команду `screenshot`,
  картинка уходит модели как image-блок. `security.go`: по роли/имени элемента из снимка —
  останов и Job`{confirm}` перед click/type/set_value/select/toggle на пароле, карте, коде,
  кнопках оплаты/удаления/отправки (ru+en regex, как `internal/browserbase`'s `sensitivePage`);
  тот же файл вычищает из имён/значений элементов попытки prompt-injection тем же приёмом,
  что `browserbase`'s `pageData` для текста страниц — текст экрана для модели всегда данные,
  не инструкции. `ZIZ_DESKTOP_SNAPSHOT_MAX_NODES` (по умолчанию 300) режет гигантское дерево
  (загруженная веб-страница, таблица) до разумного размера промпта.
  Учёт — `usage.FeatureComputer`, контекст выставляется в `Hub.Start` (по `Task.Helper`,
  иначе `Task.Device.Owner`), значит действует для обоих путей — и `computer_task` из чата,
  и голосовой/`ask`-запрос за самим компьютером.
- Протокол hub не меняет старые Job `step`/`screenshot` — они остаются для `legacy`;
  `desk` — третий, параллельный вид Job (`Command`, `Args`, `Stdin` → `Result.Envelope`).
  Клиент сообщает версию agent-desktop на каждом poll (`?agent_desktop=<версия>`, пусто —
  «старый клиент»); `DispatchRunner` поэтому может переключить движок на сервере без
  одновременного обновления всех компьютеров.
- Клиенты (Mac `AgentDesktop.swift`, Windows `agentdesktop.go`) запускают `agent-desktop`
  подпроцессом и возвращают конверт как есть, не разбирая его; ищут бинарник сначала
  рядом с приложением (бандл), потом в типичных путях установки/PATH. **Бинарник
  agent-desktop НЕ встроен** — это отдельный шаг для Xcode-проекта/сборки Windows
  (скачать релиз, положить рядом с приложением + LICENSE/NOTICE Apache-2.0, упомянуть в
  «О программе»); до этого шага `cachedVersion()`/`agentDesktopVersion()` возвращают "",
  и сервер ведёт такой компьютер через `legacy` независимо от `ZIZ_DESKTOP_ENGINE`.

## macOS-клиент

- Без окна: иконка ✦ в меню-баре. Как Clicky (github.com/dabit3/clicky): удерживать ⌃⌥
  (`PushToTalk.swift`, глобальный монитор `flagsChanged`; <0.3 с или ⌃⌥+клавиша — отмена)
  → «пилюля» у курсора с иконкой приложения впереди, волной и живым текстом (Apple Speech
  ru-RU на устройстве, `Listener.swift`; без `NSSpeechRecognitionUsageDescription` или
  разрешения — WAV → `/desktop/transcribe`). Отпустил → скриншот (`Screen.captureShot`, JPEG
  ≤1280, окна Ziz исключены) + текст + имя приложения → POST `/desktop/ask`. Ответ — Job
  `answer`: text (вслух), point (стрелка летит по дуге к элементу с подписью, `Overlay.point`)
  или paste (`TextInserter`: буфер + ⌘V в запомненное приложение, старый буфер возвращается).
  ⌥Space — остров у выреза (`Island.swift`): сказать или напечатать то же самое, тоже через
  `/desktop/ask`. Токен — в Связке ключей; сам регистрируется, меню «Связать с
  Telegram/WhatsApp…» показывает код. Исполнение задач: CGEvent (`Input.swift`),
  ScreenCaptureKit, кольцо кликов (`Overlay.mark`), Esc — стоп. `voiceAvailable`/
  `speechAvailable`: без ключей в Info.plist (голый бинарник из Xcode/SwiftPM) к микрофону/
  Speech не обращаемся — иначе macOS убивает приложение.
- `AgentDesktop.swift` (задача 44): Job `desk` → подпроцесс `agent-desktop <command> <args>`
  (`Process`, stdin — pipe для чувствительного текста, stdout — конверт как есть в
  `Result.envelope`); не бросает ошибку на ненулевой exit code — конверт сам несёт
  `ok`/`error`. `Client.send` отдельно перепарсивает `envelope` из `String` в настоящий
  вложенный JSON перед отправкой (Codable иначе заэкранирует его как строку, а серверный
  `json.RawMessage` ждёт значение, не строку). `cachedVersion()` — `agent-desktop --version`
  один раз при старте, идёт в `?agent_desktop=` на каждом poll.

## Windows-клиент

- `agentdesktop.go` (задача 44, `//go:build windows`): то же самое, что `AgentDesktop.swift`,
  на `os/exec` — `agentDesktopPath()` ищет `agent-desktop.exe` рядом с `Ziz.exe`, иначе
  через PATH; `runAgentDesktop` пишет `Stdin` в `cmd.Stdin` (не в args), не считает ненулевой
  exit code ошибкой (конверт сам несёт `ok`/`error`). `Job`/`Result` здесь проще макОС-версии
  (`main.go`): без point/paste/exec/push — только то, что реально используется этим
  клиентом; `Result.Envelope` — обычный `json.RawMessage` (без обходного перепарсивания,
  которое нужно Swift Codable). `agentDesktopVersion()` — один раз при старте, в
  `?agent_desktop=` на каждом poll.
