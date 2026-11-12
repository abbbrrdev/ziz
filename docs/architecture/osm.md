# Пакет / раздел: osm

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/osm` — бесплатный поиск заведений в OpenStreetMap, когда нет ZIZ_2GIS_KEY.
  Основной источник — локальная выгрузка data/places-kz.geojsonseq (osm.Local, поиск в
  памяти, файл перечитывается при изменении). Её делает deploy/update-places.sh на сервере
  (Geofabrik kazakhstan-latest.osm.pbf → osmium tags-filter → export geojsonseq), раз в
  неделю через /etc/cron.weekly/ziz-places. Публичные Overpass-серверы (osm.Client) —
  только запасной вариант: они часто отвечают 502/504. Запрос → категория («ресторан»,
  «барбер», «мойка»…) + кухня («грузинский») + остальные слова как имя/улица. Телефонов
  в OSM мало — недостающий номер агент ищет веб-поиском. Парсить сайт 2gis.kz нельзя
  (правила 2GIS, их внутренний платный API). Общий тип — `internal/places`.
