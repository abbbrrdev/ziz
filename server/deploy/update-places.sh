#!/usr/bin/env bash
# Скачивает открытую выгрузку OpenStreetMap по Казахстану (Geofabrik) и вырезает
# заведения для Ziz: рестораны, кафе, бары, барберы, салоны, мойки, СТО,
# стоматологии, фитнес, сауны, гостиницы → /opt/ziz/data/places-kz.geojsonseq.
# Ziz подхватывает новый файл сам, без перезапуска.
#
# Первый запуск с Mac (заодно ставит еженедельное обновление):
#   scp deploy/update-places.sh botest@100.95.143.21: && ssh -t botest@100.95.143.21 bash update-places.sh --install
set -euo pipefail

URL=${PBF_URL:-https://download.geofabrik.de/asia/kazakhstan-latest.osm.pbf}
DEST=${DEST:-/opt/ziz/data/places-kz.geojsonseq}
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
  printf '#!/bin/sh\n/usr/local/bin/ziz-update-places >/var/log/ziz-places.log 2>&1\n' | $SUDO tee /etc/cron.weekly/ziz-places >/dev/null
  $SUDO chmod 755 /etc/cron.weekly/ziz-places
  echo "✅ Еженедельное обновление включено (/etc/cron.weekly/ziz-places, лог /var/log/ziz-places.log)"
fi
