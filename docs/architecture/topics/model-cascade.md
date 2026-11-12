# Каскад моделей (локальная → облачная)

- `internal/router` реализует agent.LLM: сначала локальная модель (Ollama на сервере,
  OpenAI-совместимый Chat Completions — `internal/local`), облачная (ZIZ_MODEL) — когда:
  локальная сама вызвала инструмент `escalate`; ошибка/таймаут (ZIZ_LOCAL_TIMEOUT);
  пустой ответ; неизвестный инструмент или битые аргументы; сообщение длиннее
  ZIZ_LOCAL_MAX_INPUT; больше ZIZ_LOCAL_MAX_STEPS вызовов за одно сообщение.
- Эскалация «липкая» в пределах одного сообщения: `claude.WithTurn(ctx)` в agent.Handle,
  состояние — `claude.TurnFrom(ctx)`. Новое сообщение снова начинается с локальной.
- В логах: `answered … model=local|cloud`, `llm escalated to cloud reason=…`.
- Режимы ZIZ_ROUTER: local-first (по умолчанию, если задан ZIZ_LOCAL_URL+ZIZ_LOCAL_MODEL),
  cloud, local. У qwen3* «размышления» выключены (/no_think), ZIZ_LOCAL_THINK=on — включить.
- Установка Ollama и подбор модели под железо: deploy/setup-local-llm.sh (на сервере).
- `ziz doctor` проверяет обе модели и показывает скорость локальной.
