# Пакет / раздел: boardgames

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/boardgames` (задача 50, «собрать друзей на настолки») — только данные и чистая
  логика, атомарный `data/boardgames.json` (тот же приём, что sites/group): `Meetup{Options
  []Option{ID,Label,DateISO,Time}, Notes, GroupID, PollID, SiteSlug, ChosenID, ExpiresAt}`.
  Не импортирует `internal/sites`/`internal/group` — обе стороны передают уже готовые данные
  (`[]int` голосов опроса + `[]GuestAnswer` со страницы) в `Merge`, который сводит их в
  `Summary{Totals []OptionTally, Respondents, HostOffers}`. `Store.Create` валидирует 1–8
  вариантов (непустой `Label`, `DateISO` строго `YYYY-MM-DD`, необязательный `Time` `HH:MM`) и
  сам считает `ExpiresAt` = конец дня самого позднего варианта (в `cfg.Location`) + сутки —
  именно это значение затем идёт в `sites.Service.SetExpiry` для страницы-ссылки.
- Два канала голосов, одна сводка: `boardgame_meetup_create` (`internal/agent/boardgames.go`)
  сам решает, что создать. Есть `group.Message` (вызов из группы) — опрос через `a.groups.
  CreatePoll` (тот же механизм, что у обычного `create_poll`, `multiple=true`), `PollID`
  привязывается к `Meetup`. Нет группы или организатор попросил ссылку (`want_link=true`) —
  страница `Kind=meetup` через `sites.Service.CreateDirect` (контент строится в коде, без
  Qwen/Filler — см. `sites.md`), `SiteSlug` привязывается. `boardgame_meetup_summary` читает
  `group.Store.Result(pollID)` (анонимные голоса по индексу — порядок вариантов в опросе и
  `Meetup.Options` совпадают, их задаёт сам `app/boardgames.go` при создании) и `sites.
  RSVPs(slug)` (именные, плюс предложения дома — только у страницы, опрос такого поля не
  несёт), и сводит через `Merge`. `boardgame_meetup_choose` фиксирует `ChosenID`, закрывает
  опрос (`groupManager.ClosePoll`, только если вызов идёт из той же группы — иначе у закрытия
  нет канала, см. «известные упрощения» в `docs/tasks/50-boardgames.md`) и переводит страницу
  в режим «итог» (`RSVP=false` + `Note{"Итог", ...}` через `UpdateDirect`).
- `internal/app/boardgames.go` — склейка (как `app/rfq.go` у задачи 16): `boardgameManager`
  реализует `agent.BoardgameActions`, держит только `*boardgames.Store` и `*groupManager`;
  всё остальное (`a.sites`, `a.groups`) берёт прямо у `*app`. `resolveMeetupOption` принимает
  id, точное название (без учёта регистра) или номер по порядку — организатор обычно называет
  вариант словами, не id, который вернул инструмент.
- Этап 2 (поиск места с отдельной/VIP-комнатой, бронь) не добавляет кода вовсе: `find_places` +
  `request_quotes`/`rfq_choose` (задача 16) переиспользованы как есть, только промт
  (`internal/agent/prompts/boardgames.md` + абзац в `bookings_outreach.md`) просит включать в
  `Brief.Wishes` вопрос про комнату/свои игры/депозит/время и никогда не соглашаться на
  предложенные заведением изменения без решения человека.
- Включение: `ZIZ_BOARDGAMES=on` (по умолчанию `off`). Ссылка нужна `ZIZ_SITES=on` +
  `ZIZ_PUBLIC_URL`; без них вне группы `boardgame_meetup_create` отвечает понятной ошибкой,
  внутри группы просто не предлагает ссылку. Поиск места — `ZIZ_RFQ=on`, как и раньше.
