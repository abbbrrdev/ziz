# Пакет / раздел: kino

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/kino` — внутренний tRPC kino.kz: sessions.findMovies,
  sessions.getSessions; город — cookie `city` = id города kino.kz;
  buy_url = /ru/movie/{id}/tickets/{session_id}?cinemaId=&cityId=.
  `cities.go` — все 77 городов kino.kz (id, координаты), FindCity (по
  названию/склонению), NearestCity (по геолокации).
  `categories.go` + events.findEvents/events.getSessions — всё остальное,
  что продаёт kino.kz (концерты, театр, стендап, спорт, туры, детям,
  искусство, развлечения). См. «Афиша (не кино)» ниже.
