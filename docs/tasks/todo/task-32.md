# После задачи 32 — Telegram Business

- [ ] В BotFather включить Business Mode для бота Ziz и разрешить нужные Business updates.
- [ ] У владельца с Telegram Premium: Настройки → Telegram для бизнеса → Чат-боты → подключить Ziz и выбрать личные чаты.
- [ ] В локальном `server/.env` указать `ZIZ_TG_BUSINESS=on` и, для теста, `ZIZ_OUTREACH=test` с `ZIZ_OUTREACH_TEST_TO=tg:<тестовый_chat_id>`.
- [ ] Проверить: входящее сообщение даёт черновик; «Отправить» пишет через Business connection; «Изменить», «Пропустить», «не трогай чат с …» и «я на встрече до 15:00» работают.
- [ ] После ручной проверки: `make test`, `git add ... && git commit -m 'feat: add Telegram Business drafts'`, затем `make server && make deploy`.
