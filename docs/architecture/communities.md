# Пакет / раздел: communities

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/communities` (задача 53, «сообщества по интересам») — только данные и чистая
  логика, атомарный `data/communities.json` (тот же приём, что sites/group/boardgames):
  `Community{ID, Topic, City, Title, Description, Rules, OwnerHandle, GroupID, InviteLink,
  Public, Age18Required, ReportedBy []string, Hidden, CreatedAt}`. Тема — только из
  настраиваемого списка (`ZIZ_COMMUNITY_TOPICS`, дефолт: футбол/падел-теннис/настолки/бег).
  `Store.Report(id, complainant)` дедуплицирует жалобщика (один человек не накручивает счётчик
  повтором) и выставляет `Hidden=true` по достижении `ZIZ_COMMUNITY_REPORT_THRESHOLD` (по
  умолчанию 3) — запись не удаляется, только прячется из `Find` до ручной проверки. `Find(topic,
  city)` возвращает только `Public && !Hidden`. Не импортирует `internal/memory` — рекомендации
  строятся только из явного запроса, личная память людей сюда не попадает вовсе.
- **Telegram-группа и ссылка.** Bot API не умеет создавать группы — человек создаёт её сам и
  добавляет бота (`my_chat_member` → `groupManager.Joined`, уже существующий путь). Регистрация
  сообщества идёт из сообщения внутри этой группы: `community_create` берёт `tc.group.GroupID`
  как `Community.GroupID`, `tc.handle` (автор сообщения) как `OwnerHandle`. Ссылку
  (`InviteLink`) добывает `internal/app/communities.go` через новый `Client.CreateChatInviteLink`
  (`internal/telegram`, настоящий метод `createChatInviteLink` Bot API) — требует, чтобы бот был
  админом группы с правом `can_invite_users`; при отказе Bot API возвращается понятная ошибка
  (не выдуманная ссылка), и промт просит либо сделать бота админом, либо прислать ссылку из
  настроек группы самому (этот путь админства не требует — ссылка сохраняется как есть после
  простой проверки формата `https://t.me/...`).
- **Два инструмента на поиск/создание, один на жалобу** (`internal/agent/communities.go`):
  `community_create` (в группе — только из неё; требует `age_18_confirmed:true` в том же
  вызове), `community_find` (каталог по теме+городу, карточка `show_options` со ссылкой; тоже
  требует `age_18_confirmed:true`), `community_report` (жалоба → `a.tickets.Create`, без
  возрастной проверки). `community_find` недоступен в группах (`groupToolAllowed`) — свою группу
  участник не ищет в каталоге; `community_create`/`community_report` разрешены и в группах, и
  в личке.
- **18+** — самоподтверждение, не документальная проверка: модель обязана спросить явно и
  передать `age_18_confirmed:true` только после ответа человека; инструмент отказывает без этого
  поля. Правило также прописывается в `Community.Rules`, которую видит каждый, кто получает
  карточку из `community_find`.
- **Жалобы** — `internal/app/communities.go`'s `Report` зовёт `a.tickets.Create` с темой и
  причиной, без телефона/аккаунта участников (только то, что видно в самой группе — её
  название/тема/ссылка). Счётчик и скрытие — в `internal/communities`, не в `ticket` (тикеты —
  общая очередь оператору, не про конкретное сообщество).
- **Сбор игры внутри сообщества** — не новый код: опрос (`internal/group.CreatePoll`, как у
  `create_poll`/`boardgame_meetup_create`), поиск/бронь площадки (`find_places` →
  `request_quotes`, задача 16, за серверным гейтом подтверждений — см.
  `internal/agent/confirm.go`), напоминания (`set_reminder`), `split_bill`. Промт лишь объясняет
  модели, что эти уже существующие инструменты уместны внутри зарегистрированного сообщества.
- **Отказ в подборе 1-на-1** — только текст в `prompts/communities.md`, без инструмента: на
  просьбу «познакомь с …» Ziz вежливо отказывает и предлагает `community_find`.
- Включение: `ZIZ_COMMUNITIES=on` (по умолчанию `off`). Регистрация сообщества из группы требует
  `ZIZ_GROUPS` включённым (иначе у `tc.group` просто не будет повода появиться); ссылка-
  приглашение — реальный результат Bot API, может быть недоступна без прав админа у бота.

Очередь обращений `data/tickets.json` целиком шифруется с `ZIZ_SECRET_KEY`; прежний открытый файл мигрируется с резервной копией.
