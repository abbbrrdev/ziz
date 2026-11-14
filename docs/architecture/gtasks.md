# Пакет / раздел: gtasks

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/gtasks` — Google Tasks REST API (`Client`: List/Add/Complete) на дефолтном
  списке задач (`@default`). Due передаётся Google как дата без времени (Google Tasks
  всё равно игнорирует время суток). OAuth — через `internal/google` (задача 26),
  скоуп `google.ScopeTasks` (`https://www.googleapis.com/auth/tasks`, Google считает
  sensitive, не restricted). Инструменты агента (`internal/agent/gtasks.go`):
  `connect_tasks`, `tasks_list` (открытые задачи, без выполненных), `tasks_add`,
  `tasks_done`. Регистрируются только при `ZIZ_GTASKS=on` (как `internal/gov` —
  `Agent.SetGTasks`, `gtasksToolsRegistered`), поэтому без флага модель их вообще
  не видит. `ZIZ_CLASSROOM=on` включает и этот флаг автоматически — см.
  `docs/architecture/classroom.md` и `internal/config`.
