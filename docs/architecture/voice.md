# Пакет / раздел: voice

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/voice` — звонки, только stdlib: SIP по UDP (dialer.go: INVITE с digest-auth
  401/407, CANCEL, ACK, BYE, registerAttempt — REGISTER/REGISTER-refresh/unREGISTER, одна
  функция и для `ziz doctor`, и для входящих), STUN для NAT завода, RTP G.711 μ-law/A-law
  с пейсингом по 20 мс и тишиной (rtp.go), минимальный WebSocket-клиент (ws.go), сессия
  OpenAI Realtime (realtime.go: audio/pcmu напрямую, без перекодирования; server_vad,
  500мс тишины — быстрее и предсказуемее semantic_vad на телефонной линии; транскрипция).
  call.go — Service: тест-режим (исходящие на ZIZ_OUTREACH_TEST_TO; `ZIZ_OUTREACH=test` принудительно включает его даже при `ZIZ_CALLS=live`), не больше 2 звонков
  сразу, 45 с на дозвон, `ZIZ_CALL_MAX` на разговор (по умолчанию 3м), баланс Zadarma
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
  ZIZ_OUTREACH_TEST_TO (ZIZ_HOLD_ALLOW больше не создаёт исключений). Инструмент hold_for_me
  (internal/agent/hold.go) создаёт Task kind="hold" (виден в активных делах,
  план этапов = статус-виджет); события двигают план без модели
  (app.onHoldEvent, internal/app/hold.go), «оператор ответил» пингуется в чат
  сразу, итог — через Agent.Advance. Номера известных колл-центров —
  data/callcenters.json (ручной список, формат deploy/callcenters.example.json;
  без номера hold_for_me ищет организацию по имени/алиасам, короткие номера
  типа 9999 через SIP-транк не работают — нужны городские).

Тестовая команда `ziz call` сохраняет только `data/last-call.wav`. По умолчанию
запись удаляется через 7 дней: `ZIZ_CALL_RECORDING_RETENTION_DAYS` задаёт
положительное целое число дней. Очистка работает при запуске `serve` и затем
ежечасно; пока сервис остановлен, файл остаётся на диске.

Суточная квота обычных звонков резервируется атомарно до вызова SIP; ошибка записи
останавливает звонок, а попытка, которую не удалось запустить, всё равно расходует квоту.

Задача 56 пока не завершена: `internal/calllog` и Telegram `SendStatus`/`EditStatus`
подготовлены и проверены отдельно, но ещё не подключены к звонкам. Удержание для
согласования условий и строгая проверка номера организации ещё не реализованы;
`ZIZ_LIVE_CALLS` и переключатель навыка пока отсутствуют.
