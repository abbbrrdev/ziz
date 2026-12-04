#!/usr/bin/env bash
# Скачивает открытую выгрузку OpenStreetMap по Казахстану (Geofabrik) и вырезает
# заведения для Ziz: рестораны, кафе, бары, барберы, салоны, мойки, СТО,
# стоматологии, фитнес, сауны, гостиницы → /opt/ziz/data/places-kz.geojsonseq.
# Ziz подхватывает новый файл сам, без перезапуска.
#
# Адреса: у многих точек в OSM только координаты. Если есть ziz-places-geocode
# (cmd/ziz-places; его кладёт `make places-update`), скрипт офлайн дописывает
# каждой точке ближайшую улицу и дом, ориентир (ТРЦ/БЦ в 150 м) и район — без
# внешних запросов при поиске. Нет бинарника — выгрузка остаётся как есть.
#
# Первый запуск с Mac (заодно ставит еженедельное обновление и геокодер):
#   make places-update   (из корня репозитория; HOST=user@host)
set -euo pipefail

URL=${PBF_URL:-https://download.geofabrik.de/asia/kazakhstan-latest.osm.pbf}
DEST=${DEST:-/opt/ziz/data/places-kz.geojsonseq}
GEOCODER=${GEOCODER:-/usr/local/bin/ziz-places-geocode}
SELF_DIR=$(cd "$(dirname "$0")" && pwd)
SUDO=sudo
[[ $(id -u) -eq 0 ]] && SUDO=

WORK=$(mktemp -d /var/tmp/ziz-places.XXXXXX)
trap 'rm -rf "$WORK"' EXIT

if ! command -v osmium >/dev/null 2>&1; then
  echo "→ Ставлю osmium-tool…"
  $SUDO apt-get update -qq
  $SUDO apt-get install -y -qq osmium-tool
fi

echo "→ Скачиваю $URL…"
curl -fL --retry 3 --retry-delay 10 -o "$WORK/kz.osm.pbf" "$URL"
ls -lh "$WORK/kz.osm.pbf" | awk '{print "  " $5}'

echo "→ Вырезаю заведения…"
osmium tags-filter "$WORK/kz.osm.pbf" \
  nwr/amenity=restaurant,cafe,bar,pub,fast_food,hookah_lounge,car_wash,dentist \
  nwr/shop=hairdresser,beauty,car_repair,tyres,bakery,confectionery,pastry \
  nwr/leisure=fitness_centre,sauna \
  nwr/tourism=hotel \
  -o "$WORK/pois.osm.pbf" --overwrite
osmium export "$WORK/pois.osm.pbf" -f geojsonseq -a type,id --geometry-types=point,polygon \
  -o "$WORK/places.geojsonseq" --overwrite

# Офлайн-геокодер: свежий бинарник рядом со скриптом (после make places-update) важнее установленного.
[[ -x "$SELF_DIR/ziz-places-geocode" ]] && GEOCODER="$SELF_DIR/ziz-places-geocode"
if [[ -x "$GEOCODER" ]]; then
  echo "→ Вырезаю дома, улицы, ТРЦ/БЦ и районы для адресов…"
  osmium tags-filter "$WORK/kz.osm.pbf" \
    nwr/addr:housenumber \
    w/highway=trunk,primary,secondary,tertiary,unclassified,residential,living_street,pedestrian \
    nwr/shop=mall nwr/amenity=marketplace nwr/building=retail,commercial,office nwr/landuse=retail \
    r/boundary=administrative nwr/place=suburb,quarter,neighbourhood \
    -o "$WORK/context.osm.pbf" --overwrite
  osmium export "$WORK/context.osm.pbf" -f geojsonseq -a type,id -o "$WORK/context.geojsonseq" --overwrite
  echo "→ Дописываю адреса по координатам…"
  if "$GEOCODER" geocode -places "$WORK/places.geojsonseq" -context "$WORK/context.geojsonseq" -out "$WORK/enriched.geojsonseq"; then
    mv -f "$WORK/enriched.geojsonseq" "$WORK/places.geojsonseq"
  else
    echo "⚠️  Геокодер упал — оставляю выгрузку без дописанных адресов." >&2
  fi
else
  echo "⚠️  Нет $GEOCODER — адреса по координатам не дописаны (запусти make places-update с Mac)." >&2
fi

n=$(grep -c '"name"' "$WORK/places.geojsonseq" || true)
echo "  заведений с названием: $n"
if (( n < 1000 )); then
  echo "❌ Подозрительно мало заведений — оставляю старый файл." >&2
  exit 1
fi

$SUDO install -o ziz -g ziz -m 640 "$WORK/places.geojsonseq" "$DEST.tmp"
$SUDO mv -f "$DEST.tmp" "$DEST"
echo "✅ $DEST обновлён"

if [[ ${1:-} == --install ]]; then
  $SUDO install -m 755 "$0" /usr/local/bin/ziz-update-places
  if [[ -x "$SELF_DIR/ziz-places-geocode" ]]; then
    $SUDO install -m 755 "$SELF_DIR/ziz-places-geocode" /usr/local/bin/ziz-places-geocode
  fi
  printf '#!/bin/sh\n/usr/local/bin/ziz-update-places >/var/log/ziz-places.log 2>&1\n' | $SUDO tee /etc/cron.weekly/ziz-places >/dev/null
  $SUDO chmod 755 /etc/cron.weekly/ziz-places
  echo "✅ Еженедельное обновление включено (/etc/cron.weekly/ziz-places, лог /var/log/ziz-places.log)"
fi
