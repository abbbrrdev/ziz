# После задачи 29 — долгая память и RAG

- [ ] Добавить в `server/.env`: `ZIZ_MEMORY=on`, `ZIZ_SECRET_KEY`,
  `ZIZ_MEMORY_EMBEDDINGS=ollama`, `ZIZ_MEMORY_OLLAMA_MODEL=bge-m3`.
- [ ] На botest установить и проверить локальный эмбеддер: `ollama pull bge-m3`,
  затем после установки новой версии из `/opt/ziz/` выполнить
  `sudo -u ziz /opt/ziz/bin/ziz memory-bench` и записать время индексации,
  поиска, размер и `bytes/chunk`.
- [ ] Сравнить тем же `memory-bench` с
  `ZIZ_MEMORY_EMBEDDINGS=openai` и принять решение по фактическим замерам.
- [ ] В личном чате проверить: назови факт, попроси «что я говорил про …»,
  убедись, что ответ содержит дату источника; затем проверь «забудь это» и
  «забудь всё».
- [ ] Убедиться, что в `data/memory/*.json.enc` нет читаемого текста, а
  сообщения Telegram Business и группы туда не попадают.
