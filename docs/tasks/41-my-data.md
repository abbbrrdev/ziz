# Задача 41 — «Мои данные»: экспорт и удаление

## Цель

По команде владельца Ziz показывает краткую сводку, отдаёт архив без
секретов и полностью стирает все его данные. Удаление не затрагивает чужие
данные, общие группы и системные настройки.

## Инвентарь хранилищ

| Хранилище | Путь / пакет | Привязка | Экспорт | Удаление |
|---|---|---|---|---|
| Профиль, история, факты, настройки, напоминания | `data/state.json`, `store` | `User.Handle`, `Reminder.Handle` | профиль и напоминания | удалить запись пользователя и все его напоминания |
| Долгая память | `data/memory/<sha256>.json.enc`, `memory` | хэш handle | расшифрованные факты | удалить файл памяти |
| Документы и исходники | `data/docs.json`, `data/docs/<id>/`, `docstore` | `Doc.Owner` | metadata, `spec.json`, готовые файлы | metadata и blob-каталоги |
| Черновые фото документов | `data/docs/pending-photos/`, `docstore` | хэш owner | сами фото не экспортируются без явного документа | удалить owner-каталог |
| Мини-сайты, RSVP и медиа | `data/sites.json`, `data/sites/`, `sites` | `Site.Owner` | сайт, его RSVP и медиа | сайт, RSVP, медиа и pending-фото владельца |
| Business drafts | `data/business.json`, `business` | Telegram owner id | metadata/черновики без чужих токенов | connection, drafts, messages, exclusions, away-state |
| История групп | `data/group_history/*.enc`, `grouphistory` | `Entry.AuthorID` | только собственные записи, без чужих | отфильтровать только записи автора |
| Помощники | `data/helpers.json`, `helpers` | `Helper.Owner` | помощники и журналы | удалить все helpers владельца |
| Наблюдатели | `data/watches.json`, `watch` | `Watch.Owner` | watches | отменить и удалить |
| Долгие дела / RFQ / тикеты | `tasks.json`, `rfq.json`, `tickets.json` | `Owner` | собственные записи | удалить, не оставлять фоновые действия |
| Автоматизации | `data/recipes.json`, `recipe` | `Recipe.Owner` | личные рецепты | удалить личные; опубликованный шаблон снять из каталога |
| Близкие, госдокументы, подписки | `people.json`, `gov.json`, `statements.json` | `Owner` | все собственные записи | удалить только owner-записи |
| Локальный календарь | `data/calendar.json`, `calendar` | handle | локальные события/ICS state | удалить owner-календарь |
| Google | `data/google.json`, `google` | handle | только «Google подключён» и scopes | revoke refresh token, удалить шифрованный grant и mail/classroom cursor |
| Коннекторы / GitHub | `data/connectors.json`, `connector` | `Connector.Owner` | name/url/auth без токенов | удалить credentials и pending OAuth |
| Code agents / Desktop | `code_tasks.json`, `devices.json` | owner / helper | собственные задачи и привязки | удалить задачи, снять owner/helper-привязки |
| Outreach | `data/outreach.json`, `outreach` | `Thread.Owner` | собственные треды | удалить треды и переписку |
| Эфемерные действия | `data/actions.json`, `action` | `Owner` | не экспортируются | удалить активные карточки/батчи |
| Usage / Browserbase limits | `data/usage/*.jsonl`, `browserbase-limits.json` | SHA-256 handle | usage events по хэшу | переписать JSONL без хэша и убрать лимиты |
| Архивы экспорта | `data/my-data/`, `mydata` | owner в закрытом реестре | сам свежесозданный ZIP | отозвать все временные ZIP и ссылки владельца |
| Фото/голос/звонки | `photo`, `voice`, `browser` | оперативная память / сессия | нет постоянного пользовательского журнала | прекратить активные owner-сессии, очистить in-memory фото и зашифрованный browser profile; `last-call.wav` CLI-only и не owner-specific |
| Общие данные | `groups.json`, `shortlinks.json`, places/callcenters, WhatsApp session | нет owner-поля или общие | не входят | не удаляются, чтобы не затронуть других |

## План

1. Сделать `internal/mydata`: безопасный ZIP, реестр ссылок на 24 часа и
   интерфейсы источников для сводки, экспорта и удаления.
2. Добавить owner-scoped export/delete API в перечисленные persistent stores;
   encrypted/hashed stores обрабатывать только через свои пакеты.
3. Подключить агентский инструмент для фраз «мои данные», «что ты обо мне
   знаешь», «выгрузи мои данные», «удали все мои данные», а также частичные
   удаления документов и сайтов. Финальное удаление — только после
   server-owned `ask_choice`.
4. В `app` собрать все источники, отправить ZIP как файл и через публичную
   24-часовую ссылку; не логировать содержание, токены или handle.
5. Тестировать изоляцию двух владельцев, содержимое ZIP без секретов, отзыв
   Google, фильтрацию group history и usage, стирание browser profile, а
   также пустой повторный вход.
