# Задача 26: Google Задачи и Google Classroom

Прочитай CLAUDE.md и docs/tasks/README.md (общие правила), docs/architecture/topics/connectors-oauth.md
и пакет internal/google.

## Что нужно
«Что задали?», «какие дедлайны на неделе?», «добавь задачу купить подарок» — через Google, к которому
человек уже подключился.

## Как сделать
1. Через существующий Google OAuth, отдельные согласия (incremental scopes):
   - Tasks: чтение и создание задач;
   - Classroom: только чтение (курсы, задания, сроки).
   В отчёте перечисли, какие scopes Google считает sensitive/restricted и что для >100 пользователей
   нужна верификация приложения.
2. Инструменты: `tasks_list`, `tasks_add`, `tasks_done`, `classroom_assignments` (по курсу / на неделю).
3. Дедлайны Classroom → напоминание за день (существующие напоминания), без дублей.
4. Ссылки подключения — через превью-страницы (`/oauth/google/start/…`, OG-картинки как у Gmail).
   Если уже подключено — не слать ссылку повторно.
5. В persona список «что можно подключить»: Gmail, Календарь, Задачи, Classroom, GitHub; банк — «пришли выписку».
6. Флаг `ZIZ_CLASSROOM=on` (Tasks — вместе с ним или отдельным `ZIZ_GTASKS=on`).

## Готово, когда
- Тесты на httptest-фейке Google API: список, создание, отметка, задания Classroom, напоминания без дублей,
  повторное подключение не шлёт ссылку.
- Обнови connectors-oauth.md, `todo/task-26.md`.
