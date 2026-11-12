# Пакет / раздел: task

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/task`: `LinkWidget` — «chatID:messageID» живого статус-виджета дела (задача 14), не
  больше одного на дело; `app.syncTaskStatusWidget` вызывается из `advanceTask` (туда уже сходятся
  ответы заведений, концы звонков и срабатывания `NextCheck» — единая точка) и либо шлёт виджет и
  запоминает ссылку, либо правит то же сообщение; работает даже когда у продвижения дела нет
  текстового ответа (большинство — молчат). Этапы `Task.Plan` превращаются в ✅ (Done)/⏳ (первый
  не Done)/◻️ (остальные). Утренний брифинг — `Agent.BriefingWidget` (те же факты, что у текстового
  `Agent.Briefing`, но без вызова модели) → `app.sendBriefingWidget`, вызывается из
  `scheduler.Scheduler.OnBriefingSent` сразу после текста.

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
