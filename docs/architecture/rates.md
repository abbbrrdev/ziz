# Пакет / раздел: rates

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/rates` — курсы НБ РК из nationalbank.kz/rss/rates_all.xml (USD,
  EUR, RUB); фид уже содержит изменение к прошлому рабочему дню (`change`),
  второй запрос не нужен.
