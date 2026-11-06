#!/usr/bin/env bash
# Ставит Ollama на сервер и скачивает локальную модель для Ziz, подобрав её под железо.
# Запускать с Mac (скрипт копируется на сервер и выполняется там):
#   scp deploy/setup-local-llm.sh botest@100.95.143.21: && ssh -t botest@100.95.143.21 bash setup-local-llm.sh
# Свою модель можно задать явно:
#   ssh -t botest@100.95.143.21 MODEL=qwen3:8b bash setup-local-llm.sh
set -euo pipefail

echo "== Железо =="
ram_gb=$(awk '/MemTotal/ {printf "%d", $2/1024/1024}' /proc/meminfo)
cpu=$(lscpu | sed -n 's/^Model name:[[:space:]]*//p' | head -1)
cores=$(nproc)
vram_gb=0
if command -v nvidia-smi >/dev/null 2>&1; then
  vram_gb=$(nvidia-smi --query-gpu=memory.total --format=csv,noheader,nounits | awk '{s+=$1} END {printf "%d", s/1024}')
  nvidia-smi --query-gpu=name,memory.total --format=csv,noheader
fi
echo "CPU: $cpu ($cores потоков) · RAM: ${ram_gb} ГБ · VRAM: ${vram_gb} ГБ"

# Подбор модели (теги Ollama, 4-битные). MoE 30b-a3b активирует ~3B параметров на токен,
# поэтому быстро идёт даже на процессоре, если хватает памяти.
if [[ -z "${MODEL:-}" ]]; then
  if   (( vram_gb >= 20 )); then MODEL=qwen3:30b-a3b
  elif (( vram_gb >= 10 )); then MODEL=qwen3:14b
  elif (( vram_gb >= 6 ));  then MODEL=qwen3:8b
  elif (( ram_gb >= 32 ));  then MODEL=qwen3:30b-a3b
  elif (( ram_gb >= 12 ));  then MODEL=qwen3:8b
  else                           MODEL=qwen3:4b
  fi
fi
echo "Модель: $MODEL"

if ! command -v ollama >/dev/null 2>&1; then
  echo "== Ставлю Ollama =="
  curl -fsSL https://ollama.com/install.sh | sh
fi

# Ollama слушает только localhost (по умолчанию) и держит модель в памяти постоянно,
# чтобы первый ответ после паузы не ждал загрузки.
sudo mkdir -p /etc/systemd/system/ollama.service.d
sudo tee /etc/systemd/system/ollama.service.d/ziz.conf >/dev/null <<'EOF'
[Service]
Environment=OLLAMA_HOST=127.0.0.1:11434
Environment=OLLAMA_KEEP_ALIVE=-1
Environment=OLLAMA_NUM_PARALLEL=2
EOF
sudo systemctl daemon-reload
sudo systemctl enable --now ollama >/dev/null 2>&1
sudo systemctl restart ollama
sleep 2

echo "== Скачиваю $MODEL (может занять несколько минут) =="
ollama pull "$MODEL"

echo "== Проверка скорости =="
start=$(date +%s.%N)
answer=$(curl -s http://127.0.0.1:11434/v1/chat/completions -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"Ответь одним предложением: какая столица Казахстана? /no_think\"}]}" \
  | sed -n 's/.*"content":"\([^"]*\)".*/\1/p' | head -c 200)
end=$(date +%s.%N)
secs=$(awk -v a="$start" -v b="$end" 'BEGIN {printf "%.1f", b-a}')
printf 'Ответ: %s\nВремя: %s с (первый запуск дольше — модель грузится в память)\n' "$answer" "$secs"

cat <<EOF

✅ Готово. Добавь в .env на Mac и сделай деплой:
ZIZ_LOCAL_URL=http://127.0.0.1:11434/v1
ZIZ_LOCAL_MODEL=$MODEL
ZIZ_ROUTER=local-first
EOF
