# Афиша (не кино): концерты, театр, стендап, спорт, туры, детям, искусство

- tRPC-процедуры нашлись в JS-бандлах страниц /ru/concert, /ru/theatre и т.д.
  (как и sessions.findMovies для кино — сайт — Next.js, в чанке конкретной
  страницы ищется `.useSuspenseQuery`/`.useQuery` рядом с именем процедуры).
  `events.findEvents` — листинг (startDate, endDate, eventTypeId, lang);
  `events.getSessions` — сеансы одного события ({id}).
- Категория — `eventTypeId` (не то же самое, что `city`): `kino.Categories` /
  `FindCategory` (internal/kino/categories.go) — concert=3, theatre=4,
  standup=11, sport=5, tours=8, family=9, art=1, entertainment=10, other=6.
- Важная ловушка (нашли живым запросом): поле ответа `event_type_name` —
  это суббренд площадки («Punch Club», «Stand Up Camp»), НЕ категория.
  `kino.Client.Events` берёт Category/CategorySlug из запроса (которую сами
  передали), а не из этого поля — иначе на стендапах название категории
  было бы названием клуба.
- buy_url события: `/ru/event/{categorySlug}/{eventId}/tickets/{sessionId}`
  (отличается от кино: без cinemaId/cityId — у события одна площадка).
- Инструменты агента: `kino_events(category?, query?, days?, city?)` — без
  category сразу пробегает все категории (кап 6 на категорию, 24 всего),
  для «куда сходить на выходных»; `kino_event_sessions(event_id, category, city?)`
  — сеансы одного события, category та же, что вернул kino_events (нужна
  только для buy_url). persona.go просит 2–3 варианта из разных категорий,
  а не список.
