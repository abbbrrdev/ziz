# internal/mobileapi — API для мобильного приложения (задача 48)

`/v1/mobile/*` на публичном веб-сервере (`internal/web`, тот же `ZIZ_PUBLIC_ADDR`/`ZIZ_PUBLIC_URL`,
что `/privacy` и `/d/<token>`), за флагом `ZIZ_MOBILE=on`. Контракт зафиксирован в
`mobile/src/api/types.ts` и `mobile/src/api/http.ts` — сервер сделан ровно под него.

Код разделён на два слоя:
- `internal/mobileapi` — чистая логика без HTTP/Telegram/модели: коды входа и сессии
  (`AuthStore`), encrypted-журнал сообщений (`Journal`), каталог навыков (`SkillsStore`),
  подписанные временные ссылки на файлы (`FileStore`) и перевод rich-ответов в mobile-типы
  (`Capture`).
- `internal/app/mobile_*.go` — HTTP-хэндлеры, CORS, bearer-токен, резолв handle через
  `onboarding`/`telegram.ResolveUsername`, вызов `agent.Handle`/`photos.Incoming` и перехват
  исходящих сообщений через `router`/`richManager`.

## Вход по коду

`POST /v1/mobile/auth/start {handle}` нормализует handle (`config.NormalizeHandle`) и ищет
среди ЧЕТЫРЁХ источников, которыми реально исчерпывается «кто может говорить с Ziz» — не только
онбординг (`(*app).mobileKnown`, `(*app).findHandleByPrefix` для префиксного поиска WhatsApp):
1. `ZIZ_OPERATORS` (`a.cfg.Operators`);
2. `ZIZ_ALLOWED_HANDLES` (`a.cfg.AllowedHandles`);
3. принятые через онбординг (`onboarding.Store`);
4. кому Ziz реально отвечал — `store.Store.LastActivity`/`HandleByPrefix` (читают без побочных
   эффектов: `store.User` создаёт запись при первом обращении, поэтому для простого поиска
   не годится — засорил бы `state.json` записями на каждую подобранную попытку).

Разбор по форме ввода:
- `tg:<id>`/`wa:<jid>` напрямую, email (iMessage) — точное совпадение по всем четырём источникам;
- `@username` → таблица `mobileapi.UsernameStore` (см. ниже) — **не** `telegram.getChat`: Bot API
  не резолвит username произвольного личного пользователя, только публичные каналы/тех, кто уже
  писал боту и даже тогда не всегда;
- `+7…` → может совпасть сразу с iMessage (сам номер) и с WhatsApp (`findHandleByPrefix("wa:"+digits)`,
  JID начинается с номера, но несёт device-суффикс, который из одного номера не восстановить) —
  тогда код уходит в канал с более свежим диалогом (`store.LastActivity`), именно он возвращается
  в `channel`.

Ответ `{ok:true, channel}` одинаков по форме для известного и неизвестного handle (код во втором
случае никуда не уходит), но `channel` НЕ угадывается по формату ввода — для неизвестного handle
всегда `channel:""`, приложение не должно притворяться, что это точно WhatsApp или Telegram.
Каждая попытка даёт ровно одну строку в лог: `a.log.Info("mobile: auth/start", "result", …)` —
реальный канал, `"not found"`, или `"send failed: <ошибка>"`, если резолв удался, а отправка
кода — нет; сам handle в лог никогда не попадает.

### Telegram username → handle (`mobileapi.UsernameStore`)

`data/mobile/usernames.json.enc` (AES-GCM, тот же `ZIZ_SECRET_KEY`): карта `username → tg:<id>`,
наполняется не живым запросом, а пассивно — на каждом входящем личном сообщении из Telegram
(`(*app).startTelegram`, рядом с тем местом, где уже собирались `identities` для allow-list)
вызывается `UsernameStore.Set(m.Username, handle)`. При смене username старый перестаёт
резолвиться автоматически: `Set` убирает любую другую запись, указывающую на тот же handle.
Код — 6 цифр, живёт `mobileapi.CodeTTL` (10 мин), хранится только хэшем (SHA-256) внутри
общего AES-GCM файла `data/mobile/auth.json.enc` (как `internal/memory`, ключ — `ZIZ_SECRET_KEY`).
5 неверных попыток → блок на `CodeBlockFor` (15 мин). Лимит запросов кода — `RateLimitMax=5` в час,
отдельно на handle, клиентский IP и глобально (`AuthStore.AllowClientIP`); доверенные прокси явно задаются `ZIZ_TRUSTED_PROXIES`.

Токен — 32 случайных байта (`IssueToken`), на сервере хранится хэш в зашифрованном файле.
Сессия истекает через 90 дней после входа или после 30 дней бездействия. Последняя активность
записывается не чаще раза в пять минут; сбой сохранения закрывает запрос. Старые записи
мигрируют с `LastActiveAt = CreatedAt`, чтобы миграция не продлевала idle TTL.

`POST /v1/mobile/auth/rotate` атомарно заменяет bearer и сохраняет первоначальный срок в 90 дней;
старый токен сразу недействителен. Клиент ротирует его после 20 дней активности и сохраняет новый
токен в settings store. Если ответ с новым токеном потерян, нужна повторная авторизация.
`POST /v1/mobile/auth/logout` отзывает конкретный токен; фраза «выйди из приложения» в чате
(`internal/app/incoming.go`) отзывает все сессии человека (`RevokeAllForHandle`).

## Общий чат с мессенджером

Чат `ziz` — не отдельная сущность: `POST /v1/mobile/chats/ziz/messages` вызывает ровно
`agent.Handle(ctx, handle, text)` от имени владельца токена (тот же handle, что в мессенджере —
общая память/история/факты). Фото — тем же путём, что из мессенджеров: `photos.Incoming`,
если `ZIZ_PHOTOS`/`ZIZ_PHOTO_SHOP` включены; иначе фото просто не передаётся модели (как и в
мессенджере без этих флагов), учитывается только текст.

### Перехват исходящего (`mobileapi.Capture`)

`agent.Handle` ничего не отправляет сам — рич-контент (`show_options`/`ask_choice`) и
побочные сообщения инструментов (документ, фото, информационный текст) уходят немедленно через
`router`/`richManager`, используя тот же handle, что и в мессенджере. Чтобы не дублировать это
в реальный Telegram/WhatsApp/iMessage и всё же вернуть структуру в HTTP-ответ, на время одного
запроса в `context.Context` кладётся `mobileapi.Capture{Owner: handle}`
(`mobileapi.WithCapture`/`CaptureFrom`). Четыре точки перехвата проверяют
`CaptureFrom(ctx)` и `to == cap.Owner` (чужой handle — настоящим outreach-звонкам в заведения
это не мешает) и **не** шлют в канал:
- `richManager.showOptions` (`internal/app/rich.go`) — карточка/кнопки → `Capture.AddOptions`;
- `router.Send` (`internal/app/router.go`) — обычный текст; строка, которая целиком OG-ссылка
  (`/i/<slug>`, `/d/<token>`, `/h/<slug>`, `/oauth/.../start/…` — тот же `previewLinkPattern`,
  что и для мессенджеров) → `Capture.AddLink` вместо текста (`router.captureSend`, используется
  и для прямого `Send`, и для финального ответа `agent.Handle` — иначе ссылка в последней
  реплике модели не превращалась бы в карточку);
- `router.SendPhoto`/`SendDocument` — байты грузятся в `mobileapi.FileStore` (`captureFile`),
  получившийся URL `https://.../v1/mobile/files/<token>` кладётся в `Capture.AddImage/AddDocument`;
- `router.SendAudio`/`Typing` — подавляются (TTS по этому пути не идёт; индикатор «печатает» в
  реальный мессенджер не нужен, пока человек ждёт HTTP-ответ).

`Capture.Messages()` превращает накопленное в `[]mobileapi.Message` в исходном порядке:
`choices` (опции без одиночной ссылки), `link` (единственный пункт с URL — билет/приглашение/
документ, cover собирается из фиксированных шаблонов по префиксу пути, т.к. настоящий title
живёт в другом хранилище, не в самом URL), `image`, `text`. Это ровно перевод из п.4 задачи:
кнопки → choices; ссылки-карточки → link с cover; фото/стикеры → image; файлы → link.
Нажатие на `choices` в приложении — обычный следующий текст (заголовок варианта), ровно как
набор текста в Telegram; серверный `action.Store`/id для мобильного пути не используется вовсе.

### Журнал (`mobileapi.Journal`)

`GET /v1/mobile/chats/ziz/messages` читает `data/mobile/journal/<sha256(handle)>.json.enc` —
encrypted (как `internal/memory`), последние `mobileapi.JournalMax=500` сообщений, `{role,
channel, text, at}`. Пишется с двух сторон:
- мобильный запрос сам журналирует свой текст/ответы (`internal/app/mobile_chat.go`,
  `channel:"app"`);
- для мессенджера — `dispatcher.worker` (после `agent.Handle` и после каждого `Send`) и
  `richManager.showOptions` (когда карточка ушла по-настоящему, plain-text снимок через
  `options.Text()`), `channel:"messenger"`. Так приложение видит историю из Telegram и
  наоборот — без дублирования в любую сторону.

История в журнале хранит только текстовый снимок (для старых карточек — без кнопок), не
полную типизацию `Capture` — это осознанное упрощение: только *живой* ответ одного запроса
нуждается в точной типизации, прошлое прекрасно читается простым текстом.

## Переслали сообщение (задача 49)

У приложения нет своего признака «это пересланное», как у Telegram/WhatsApp — человек сам пишет
«Fwd: …» / «Переслано: …» перед вставленным текстом (`internal/app.explicitForwardText`,
см. `app.md`). `handleMobileSendMessage` (mobile_chat.go) перед вызовом `agent.Handle` заменяет
`agentText` на `agent.ForwardedNote(content)`, но в журнал (и в `sent` ответа) пишет исходный текст
как есть — приложение показывает то, что человек реально напечатал, модель же видит обёрнутую
пометку с запретом действовать без отдельного подтверждения.

## Навыки

`GET /v1/mobile/skills` — реальный список (`(*app).mobileSkillDefs`, не заглушка): каждый
пункт привязан к ZIZ_*-флагу (`outreach`→брони/звонки, `ZIZ_SITES`→приглашения, Google→почта/
календарь с подключённым email, `ZIZ_HELPERS`→трекер питания, `ZIZ_PHOTO_SHOP`→найти по фото,
`ZIZ_GOV`→eGov, `ZIZ_STATEMENTS`→разбор выписки, `ZIZ_FLIGHTS`→авиабилеты, курс тенге всегда
доступен, `ZIZ_PHOTO_EDIT`/`ZIZ_STICKERS`/`ZIZ_DOC_TEMPLATES`). Персональный выбор человека —
`data/mobile/skills.json` (не шифруется — хранит только id навыка и вкл/выкл, не содержимое).
`PATCH /v1/mobile/skills/{id}` включает/выключает лично для человека; включить навык,
выключенный глобально, нельзя — `409 {"error":"Этот навык пока недоступен"}`
(`mobileapi.ErrSkillUnavailable`).

Личное выключение навыка теперь действительно блокирует агента централизовано — но только для
навыков, у которых есть соответствие в `internal/agent/persona.go` (`agentModuleSkillID` в
`mobile_skills.go`: `google`, `flights`, `platonus`, `calls` → модули `bookings_outreach`+`calls`,
`food` → `helpers`). `(*app).skillGate` реализует `agent.SkillGate` и подключается через
`ag.SetSkillGate` в `(*app).openMobileStores`; агент сам проверяет его и в тексте промпта
(`staticPrompt`), и в списке инструментов, которые уходят модели (`toolsFor`) — см. `agent.md`.
**Остаётся пробелом**: навыки без модуля в persona.go (`invites`/eGov/разбор выписки/поиск по
фото/редактирование фото/стикеры/документы по образцу) переключатель в приложении честно
сохраняет, но инструмент централизовано не блокируется — для них это всё ещё была бы отдельная
правка (у этих функций либо нет промпт-модуля, либо инструмент живёт вне `internal/agent` целиком).

## Push-уведомления (задача 50, `ZIZ_PUSH=on`)

Когда у человека установлено приложение, всё, что Ziz шлёт ему по своей инициативе
(напоминания, брифинг, ответы заведений, итоги звонков, слежение за ценой, дедлайны,
пересланные с других устройств ответы), дублируется push-уведомлением через Expo Push API
— мессенджер получает сообщение как раньше, push только дополняет.

- `POST /v1/mobile/push/register {token, platform}` / `DELETE /v1/mobile/push/register {token}`
  (`mobile_push.go`) — токен привязывается к handle владельца (из bearer-токена), несколько
  устройств на владельца разрешены. `DELETE` удаляет только свой токен (приложение зовёт его
  при явном выходе); `platform` — `ios` или `android`.
- `internal/mobileapi.PushStore` (`push.go`) хранит токены и часовой лимит отправок в одном
  AES-GCM файле `data/mobile/push.json.enc` — тот же паттерн, что `AuthStore`. Токен, который
  регистрируется под новым владельцем (вышел и зашёл другим человеком на том же устройстве),
  автоматически перестаёт быть виден старому.
- Одна точка реальной отправки — `router.go`: `Send`/`SendPhoto`/`SendDocument`/`SendAudio`
  зовут `pushHook.notify` (вынесено в `router_push.go` только из-за лимита в 500 строк) сразу
  после успешной доставки в настоящий канал — захваченный `Capture`-запрос приложения
  возвращается раньше и push не получает вовсе, это и есть «не слать push на ответ, который
  человек сам запросил из приложения». Другие пакеты (scheduler, outreach, voice, watch, task…)
  ничего о push не знают — все их сообщения и так идут через `router.Send`.
- Заголовок push всегда «Ziz»; тело — текст сообщения, если он умещается в ~120 символов,
  иначе «Новое сообщение от Ziz» (`internal/i18n`, ключ `push.fallback_body`) — без частичного
  текста на экране блокировки. Фото/документы/голосовые всегда используют этот общий фолбэк.
- `mobileapi.PushManager.NotifyOutgoing` дедуплицирует одинаковый (handle, текст) в короткое
  окно (10 с, только в памяти — не переживает рестарт, это и не нужно для разовой защиты от
  повторной отправки), проверяет часовой лимит (`ZIZ_PUSH_PER_HOUR`, по умолчанию 20) и после
  ответа Expo удаляет токен с ошибкой `DeviceNotRegistered` (`PushStore.RemoveToken`).
- Удаление: «выйди из приложения» (`internal/app/incoming.go`, рядом с `RevokeAllForHandle`) и
  «удали все мои данные» (`mydata.go`) стирают все push-токены человека через
  `PushStore.DeleteOwner`; одиночный выход на одном устройстве полагается на то, что приложение
  само зовёт `DELETE /v1/mobile/push/register` со своим токеном.
- `internal/mobileapi.ExpoClient` — настоящий HTTP-клиент Expo Push API; `PushSender` —
  интерфейс для тестов (`push_test.go`, `mobile_push_test.go`).

## Герои

Реализованы за `ZIZ_HEROES=on`: CRUD, отдельные чаты и модерация, голосовые и инициатива. Подробности и ограничения — `docs/architecture/heroes.md`.

## Общее

- `maxBody` на `internal/web` поднят с 1 МиБ до 10 МиБ (фото из приложения), таймаут запроса —
  с 20 с до 60 с (ответ модели может идти до минуты, как и просит задача).
- CORS — только для `ZIZ_MOBILE_ORIGINS` (веб-превью Expo), нативное приложение Origin не шлёт.
- «Удали все мои данные» (`internal/app/mydata.go`) удаляет токены, журнал, персональные
  навыки приложения и его записи в таблице username → handle вместе с остальными данными человека.
- Файлы (`mobileapi.FileStore`) — в памяти, TTL час (`mobileapi.FileTTL`), не на диске: при
  рестарте теряются, это осознанно (их всегда можно попросить у Ziz заново).
