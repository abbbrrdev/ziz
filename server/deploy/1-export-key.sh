#!/bin/zsh
# Шаг 1 — запускать в СВОЁМ пользователе macOS.
# Достаёт ключ OpenAI из Связки ключей (запись InterviewHelper) и временно кладёт
# его в /Users/Shared/ziz/.openai_key, чтобы пользователь Ziz забрал его к себе.
set -euo pipefail
dir=${0:A:h:h}
key=$(security find-generic-password -s com.broni.InterviewHelper -a openai_api_key -w)
umask 022
print -rn -- "$key" > "$dir/.openai_key"
chmod 644 "$dir/.openai_key"
chmod -R a+rX "$dir"
echo "✅ Ключ подготовлен. Теперь переключись в пользователя Ziz и запусти:"
echo "   /Users/Shared/ziz/deploy/2-setup-ziz-user.sh"
