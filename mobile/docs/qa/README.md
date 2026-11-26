# Проверка push вручную

`push-example.apns` — пример payload для `xcrun simctl push`: имитирует то, что
реально присылает Expo Push API (заголовок «Ziz», короткий текст, `chatId` в
`data` для перехода в чат). Подходит для dev-build/`expo run:ios` на симуляторе —
в Expo Go push не работает.

```bash
# симулятор должен быть загружен (Booted) и приложение установлено
xcrun simctl push booted kz.ziz.app mobile/docs/qa/push-example.apns
```

Что проверить:
1. Приложение свёрнуто или закрыто → баннер появляется, тап по нему открывает
   чат с Ziz (`src/lib/use-notifications.ts`'s `addNotificationResponseReceivedListener`).
2. Приложение полностью закрыто (force quit) → `xcrun simctl push`, затем открыть
   приложение из иконки (не из баннера) — чат с Ziz должен быть виден/обновлён
   (`getLastNotificationResponseAsync` в том же файле ловит это только при
   открытии через баннер; обычный холодный старт просто должен не упасть и
   нормально показать чат).
3. Приложение открыто и чат с Ziz на экране → `xcrun simctl push` — никакого
   баннера быть не должно (`setNotificationHandler` отключает его), просто
   сообщение должно появиться/обновиться в чате (поллинг раз в 8с и так его бы
   подтянул — push должен подхватить это быстрее через `invalidateQueries`).

На реальном Expo push (экран «Уведомления» в приложении, сервер с `ZIZ_PUSH=on`)
`xcrun simctl push` не нужен — это только для изолированной проверки клиентской
части без сервера. Полный путь (сервер → Expo → телефон) нужно проверять на
настоящем устройстве через dev-build, см. HANDOFF.
