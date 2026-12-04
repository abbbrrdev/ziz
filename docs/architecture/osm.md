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

## Адреса по координатам (офлайн-геокодирование)

У многих точек в OSM есть только координаты (нет `addr:street`). Раз в неделю
`deploy/update-places.sh` после выгрузки заведений вырезает контекст (дома с
`addr:housenumber`, именованные улицы, `shop=mall`/рынки/здания retail·commercial·office,
административные районы 7–10 уровня, `place=suburb|quarter|neighbourhood`) и
запускает `ziz-places geocode` (`cmd/ziz-places` → `osm.EnrichFile`). Каждой точке
без адреса дописывается:
- `addr:street` + `addr:housenumber` ближайшего дома в 50 м (`ziz:addr=house`), иначе
  ближайшая улица в 150 м (`ziz:addr=street`);
- `ziz:landmark` — ТРЦ/БЦ, в котором точка или в 150 м («ТРЦ Хан Шатыр»);
- `ziz:district` — самый мелкий админ-район, иначе ближайший микрорайон в 2 км.

Своё `addr:*` точки не трогается. В памяти держится только контекст рядом с местами.
При поиске внешних запросов нет: `Local` читает эти теги в `Place.Address`
(«пр. Мангилик Ел 55» — `places.FormatAddress`), `Place.Landmark`, `Place.District`.
Бинарник собирает и кладёт на сервер `make places-update` (кросс-компиляция под
архитектуру сервера); без него скрипт пишет предупреждение и оставляет выгрузку как есть.
Тест: `internal/osm/geocode_test.go`.

## Обновление и диагностика

`make places-update` с Mac собирает геокодер, устанавливает еженедельное обновление
на `HOST` (по умолчанию botest) и сразу скачивает общую выгрузку Казахстана, включая
Астану и Алматы. Требуются SSH/sudo, curl, доступ к Geofabrik и место для PBF и временных
файлов; скрипт устанавливает osmium-tool через apt при необходимости. Он включает
`shop=bakery`, `confectionery`, `pastry` и сохраняет прежний файл при подозрительно
малой выгрузке. Обновление файла подхватывается без перезапуска. Для поиска по
названию поддерживаются фрагменты и распространённая транслитерация; она не
покрывает все варианты написания.

Проверьте `ls -lh /opt/ziz/data/places-kz.geojsonseq`, права чтения пользователя
`ziz`, дату файла и `sudo cat /var/log/ziz-places.log`; запуск вручную: `sudo
/usr/local/bin/ziz-update-places`. Отсутствующий, пустой или нечитабельный индекс
вызывает запасной Overpass; если и он недоступен, поиск возвращает ошибку, а не
«ничего не найдено». Неполная карта OSM или радиус поиска тоже могут объяснять
отсутствие конкретного места. Ошибка обновления не заменяет прежний индекс.

Пример проверки числа записей рядом с центром Астаны и поиска пекарен с
фрагментом названия (нужны `python3` и доступ к файлу; `sudo` — если требуется
для чтения). Проверка считает только именованные объекты с координатами; круг
радиусом 30 км приблизительно соответствует поиску, а не административной
границе города. Вместо `руми` подставьте нужный фрагмент:

```sh
sudo python3 - <<'PY'
import json, math
path = '/opt/ziz/data/places-kz.geojsonseq'
center = (51.1694, 71.4491)

def points(value):
    if isinstance(value, list):
        if len(value) >= 2 and all(isinstance(x, (int, float)) for x in value[:2]):
            yield value[:2]
        else:
            for child in value:
                yield from points(child)

def nearby(coords):
    pts = list(points(coords))
    if not pts:
        return False
    lon = sum(p[0] for p in pts) / len(pts)
    lat = sum(p[1] for p in pts) / len(pts)
    a = math.sin(math.radians(lat-center[0])/2)**2 + math.cos(math.radians(lat))*math.cos(math.radians(center[0]))*math.sin(math.radians(lon-center[1])/2)**2
    return 2*6371*math.asin(min(1, math.sqrt(a))) <= 30

count = 0
with open(path, encoding='utf-8') as source:
    for line in source:
        try:
            feature = json.loads(line.lstrip('\x1e \t'))
            tags = feature.get('properties') or {}
            if not tags.get('name') or not nearby((feature.get('geometry') or {}).get('coordinates')):
                continue
            count += 1
            if tags.get('shop') in ('bakery', 'confectionery', 'pastry') and 'руми' in tags['name'].casefold():
                print(tags['name'], tags.get('addr:street', ''), tags.get('addr:housenumber', ''))
        except (ValueError, TypeError):
            continue
print('Именованных объектов в радиусе 30 км:', count)
PY
```

Если локальный индекс недоступен и Overpass вернул пустой список, поиск также
возвращает ошибку: пустой ответ запасного сервиса не доказывает отсутствие мест.
