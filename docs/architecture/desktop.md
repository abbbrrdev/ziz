# Пакет / раздел: desktop

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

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
