# Пакет / раздел: classroom

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/classroom` — Google Classroom REST API, только чтение: `Client.ListCourses`
  (активные курсы) и `Client.ListCourseWork` (задания курса, дедлайн собирается из
  `dueDate`+`dueTime`, таймзона — `cfg.Location`; без `dueTime` Classroom по умолчанию
  считает концом дня). Никогда не трогает оценки, сдачи или список класса. OAuth —
  через `internal/google` (задача 26), скоупы `google.ScopeClassroomCourses` и
  `google.ScopeClassroomCourseWorkMe` (`classroom.courses.readonly` +
  `classroom.coursework.me.readonly`, оба sensitive у Google, не restricted).
  `internal/classroom/watch.go` — дедуп отдельных напоминаний о дедлайне в
  data/classroom.json (та же схема, что `internal/gov`: assignment id → дата дедлайна,
  на которую уже напомнили; если дедлайн сдвинулся — напомнит снова).
  Инструменты агента (`internal/agent/classroom.go`): `connect_classroom`,
  `classroom_assignments` (без `course` — все активные курсы; `course` — часть
  названия или id; `days` — ограничить сроком, например 7 для «на неделю»;
  просроченные задания никогда не возвращаются). Регистрируются только при
  `ZIZ_CLASSROOM=on` (`Agent.SetClassroom`, как `internal/gov`) — личные инструменты,
  в группах недоступны (`groupToolAllowed` — allow-list, новый инструмент приватен по
  умолчанию).
  Фоновый опрос (`app.watchClassroom`, раз в час — `internal/app/classroom.go`): по
  каждому подключённому Classroom-аккаунту собирает курсы и задания, и для каждого
  дедлайна (кроме уже прошедших) заводит обычное напоминание через
  `store.AddReminder` на «дедлайн минус день» (если это уже в прошлом — на
  «через пару минут», чтобы не потерять свежеобнаруженный срочный дедлайн).
  Доставляет напоминание уже существующий `scheduler.Scheduler` — отдельного кода
  доставки здесь нет, только дедуп через `classroom.Watch`.

Состояние наблюдения `data/classroom.json` шифруется с контекстом
`classroom/watch`; прежний JSON мигрируется при открытии с резервной копией.
