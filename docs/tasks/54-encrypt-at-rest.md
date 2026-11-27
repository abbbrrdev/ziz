# Задача 54: шифрование личных данных на диске (находка №12)

> Работа не завершена. Ниже сохранена исходная инвентаризация; она не означает
> полного покрытия. Требуются HKDF-контексты, остальные хранилища, полная
> предварительная копия данных и отдельное решение для WhatsApp SQLite.
> Не разворачивать ветку до завершения и проверки миграции.

Сначала прочитай CLAUDE.md, находку №12 и раздел «Шифрование» в
`docs/security-audit-2026-11.md`, `server/internal/crypt`,
`docs/architecture/deploy.md` (бэкапы).

## Цель

Личные данные пользователей на диске botest не читаются без `ZIZ_SECRET_KEY`. Ключ не
меняется и не генерируется заново (им уже зашифрованы токены — business/connector/
google/grouphistory/memory/mobileapi/platonus). Если ключа нет — сервис не стартует,
а не пишет открыто.

## Инвентаризация (data/*.json и подкаталоги)

| Файл/каталог | Что хранится | Шифрование | Пишет |
|---|---|---|---|
| `memory/<hash>.json.enc` | личная долгая память (RAG) | ✅ уже (AES-GCM) | `internal/memory` |
| `group_history/*.enc` | история групп (opt-in) | ✅ уже | `internal/grouphistory` |
| `business.json` | переписка Telegram Business | ✅ уже | `internal/business` |
| `connectors.json` | OAuth-токены MCP/GitHub | ✅ уже (поля токенов) | `internal/connector` |
| `google.json` | OAuth-токены Google | ✅ уже (поля значений) | `internal/google` |
| `mobile/auth.json.enc` | мобильные сессии/коды | ✅ уже | `internal/mobileapi` (auth.go) |
| `mobile/journal/*` | история чата в приложении | ✅ уже | `internal/mobileapi` (journal.go) |
| `mobile/push.json` | push-токены устройств | ✅ уже | `internal/mobileapi` (push.go) |
| `mobile/usernames.json` | привязка имени к владельцу | ✅ уже | `internal/mobileapi` (usernames.go) |
| `platonus.json` | пароль личного кабинета вуза | ✅ уже (поле пароля) | `internal/platonus` |
| **`state.json`** | история диалога, факты, напоминания, телефон, язык | ❌ **→ шифруем (эта задача)** | `internal/store` |
| **`calendar.json`** | события календаря + ICS bearer-токен подписки | ❌ **→ шифруем** | `internal/calendar` |
| **`tasks.json`** | долгие дела (содержимое задачи как текст) | ❌ **→ шифруем** | `internal/task` |
| **`docs.json` + `docs/<id>/{spec,file}.json`** | документы (Excel/Word/PowerPoint) и их контент | ❌ **→ шифруем** | `internal/docstore` |
| **`docs/pending-photos/**`** | фото, присланные для документов (24ч) | ❌ **→ шифруем** | `internal/docstore` (photos.go) |
| **`sites.json`** | мини-сайты, RSVP (имена, пожелания, предложения дома) | ❌ **→ шифруем** | `internal/sites` |
| **`communities.json`** | сообщества, жалобы | ❌ **→ шифруем** | `internal/communities` |
| **`boardgames.json`** | встречи-настолки, заметки | ❌ **→ шифруем** | `internal/boardgames` |
| **`mobile/skills.json`** | включённые навыки на устройство | ❌ **→ шифруем** | `internal/mobileapi` (skills.go) |
| **`pending_actions.json`** | ожидающие подтверждения внешние действия (точные адресат/текст) | ❌ **→ шифруем** | `internal/pending` |
| **`actions.json`** | карточки кнопок/опросов (payload может содержать текст сообщения) | ❌ **→ шифруем** | `internal/action` |
| **`groups.json`** | опросы и голоса групповых чатов, split_bill | ❌ **→ шифруем** (явно отмечено аудитом в «Что проверено», не было в исходном списке «особо» — добавлено по ходу, не упущено) | `internal/group` |
| `sites/<id>/<photo>.jpg` | фото мини-сайтов (приглашения) | ❌ отложено — отдаются напрямую по `GET /i/{slug}/p/{id}.jpg`, шифрование требует отдельной расшифровки в HTTP-пути; ниже сенситивности, чем документы/фото docstore, которые явно названы в задаче | `internal/sites` |
| `tickets.json` | обращения оператору (текст жалобы) | ❌ отложено, задача 55 | `internal/ticket` |
| `people.json` | дни рождения, подарки | ❌ отложено, задача 55 | `internal/people` |
| `elder.json` | режим для старших (имя/телефон родственника) | ❌ отложено, задача 55 | `internal/elder` |
| `gov.json` | сроки документов/авто | ❌ отложено, задача 55 | `internal/gov` |
| `statements.json` | разбор банковских PDF-выписок | ❌ отложено, задача 55 — самое чувствительное из отложенного | `internal/statements` |
| `onboarding.json` | лист ожидания, инвайты (хэндл/телефон) | ❌ отложено, задача 55 | `internal/onboarding` |
| `outreach.json` | переписка с заведениями от имени человека | ❌ отложено, задача 55 | `internal/outreach` |
| `rfq.json` | брифы запроса предложений | ❌ отложено, задача 55 | `internal/rfq` |
| `mydata/*` (экспорт) | временный ZIP при выгрузке «моих данных» | проверить отдельно — см. «Живая проверка» | `internal/mydata` |
| `codeagent.json`, `photoedit.json`, `usage.json`, `helpers.json`, `watch.json`, `recipe.json`, `shortlink.json`, `sticker.json`, `desktop/registry.json`, `classroom_watch.json`, `mail_watch.json` | низкая/отсутствующая персональная чувствительность (счётчики, публичные рецепты, служебные курсоры) или не являются целью аудита | не трогаем в этой задаче | соответствующие пакеты |
| `imessage/*` (relay) | служебная очередь relay, не текст сообщений (проверено — см. «Логи») | не трогаем | `internal/imessage` |
| `whatsapp.db` (SQLite, другой модуль) | сессия WhatsApp (ключи шифрования канала, история) | ❌ нельзя на уровне приложения (п. 5) — ОС-уровень, `docs/architecture/deploy.md` | `server/whatsapp` (whatsmeow) |
| `*.log` / journalctl | логи сервиса | проверено на утечку текста сообщений (п. 6) | `log/slog` |

Жирным — то, что шифруется в этой задаче (явный список задачи, «Особо»). Остальное
личное, но отложено в задачу 55 — список, не скрытое упущение. `statements.json`
(банковские выписки) — самое чувствительное из отложенного, рекомендуется делать
задачу 55 следующей, не откладывать далеко.

## Общий механизм

`internal/crypt` получил `SaveJSON`/`LoadJSON`/`SaveBytes`/`LoadBytes` (конверт
`{version,ciphertext}`, тот же формат, что уже вручную писали business/memory/…) и
`LoadOrMigrateJSON`/`LoadOrMigrateBytes` — одна миграция для всех: находит старый
открытый файл → копия в `data/.pre-encrypt-<дата>/<имя>` → шифрует на месте (temp+rename)
→ перечитывает и расшифровывает для проверки → только после успеха файл на диске
остаётся зашифрованным (старый открытый вид заменён атомарно, бэкап остаётся до
истечения срока). Повторный запуск — no-op (конверт уже распознаётся, не трогается).
Битый (не JSON и не конверт) файл — явная ошибка, ничего на диске не меняется.

Каждый пакет теперь требует `key []byte` (32 байта) при `Open`/`OpenStore` — без
ключа явная ошибка при старте, без тихой записи в открытом виде (как уже делает
`internal/business`).

## Срок хранения бэкапов миграции

`data/.pre-encrypt-<дата>/` по умолчанию не удаляется; срок можно включить флагом
`ZIZ_PRE_ENCRYPT_RETENTION_DAYS`, 0 — не удалять совсем.

## Живая проверка

См. `docs/tasks/todo/task-54.md`.
