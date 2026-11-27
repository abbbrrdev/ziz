# Ziz — мобильное приложение

React Native (Expo SDK 58, React 19, New Architecture) по концепту «Ziz — мобильное приложение»
(iOS · Liquid Glass). Один код — iOS, Android и веб для превью.

## Стек

- **Expo SDK 58** + **expo-router** (файловая навигация, typed routes, `src/app/`)
- **NativeTabs** — системный таб-бар: Liquid Glass на iOS 26, Material на Android; на вебе свой стеклянный бар (`(tabs)/_layout.web.tsx`)
- **expo-audio** — запись голосовых сообщений и воспроизведение ответов героев (на iOS/Android)
- **expo-glass-effect** — настоящий Liquid Glass на iOS 26, фолбэк на `expo-blur` (`components/ui/glass.tsx`)
- **TanStack Query** — данные, кэш, оптимистичная отправка сообщений
- **Zustand** + `expo-sqlite/kv-store` — настройки и токен (на вебе localStorage)
- **Reanimated 4** — пружинные нажатия, появление сообщений, переходы
- **react-native-svg** — иконки и пиксельный знак Ziz
- Шрифт **Onest** (`@expo-google-fonts/onest`), светлая и тёмная тема
- React Compiler включён (`experiments.reactCompiler`)

## Запуск

```bash
cd mobile
npm install
npx expo start          # i — iOS-симулятор, a — Android, w — веб
npm run typecheck
```

Liquid Glass и NativeTabs виден на iOS 26 в dev build: `npx expo run:ios`.
В Expo Go всё работает, но стекло будет через blur.

## Экраны

| Маршрут | Экран из концепта |
|---|---|
| `(tabs)/index` | Чаты: закреплённые, поиск, список |
| `chat/[id]` | Чат с Ziz / героем / общий чат (люди + ИИ) |
| `(tabs)/heroes` | Герои: Мои / Популярные / Новые |
| `hero/new` | Новый герой (модалка) |
| `call/[id]` | Запись и отправка голосового сообщения герою |
| `(tabs)/skills` | Навыки: включены / добавить / от сообщества |
| `settings` | Тема, статус подключения |
| `sign-in` | Вход на свой сервер Ziz по коду из мессенджера, кнопка «Демо-режим» |
| `enable-notifications` | После входа на сервер: «Чтобы Ziz мог написать первым…», разрешение на push |

## Push-уведомления

`expo-notifications` + `src/lib/push.ts`/`use-notifications.ts` (задача 50). Разрешение
запрашивается один раз после входа на сервер (`enable-notifications`), не при первом
запуске и не в демо-режиме; отказ не переспрашивается повторно — повторно включить можно
в Настройках (откроет системные настройки, если ОС уже решила). Токен регистрируется на
сервере (`POST/DELETE /v1/mobile/push/register`, нужен `ZIZ_PUSH=on` — см.
`docs/architecture/mobile-api.md`), снимается при выходе. Тап по уведомлению открывает чат
с Ziz; на переднем плане баннер не показывается — чат обновляется сам. Push-токены — только
на реальном устройстве (`expo-device`), в вебе и симуляторе без устройства пропускаются.

## Данные: демо и сервер

`src/api/types.ts` — контракт. Две реализации:

- `MockApi` (`api/mock.ts` + `api/seed.ts`) — демо-режим по умолчанию, контент из концепта, задержки как у сервера.
- `HttpApi` (`api/http.ts`) — настоящий сервер Ziz, эндпоинты `/v1/mobile/*`.
  Серверная часть описана в `docs/tasks/48-mobile-api.md`; пока её нет — приложение работает в демо.

Вход: адрес сервера + номер/@username → Ziz присылает 6-значный код туда, где человек уже с ним
переписывается (Telegram / WhatsApp / iMessage) → токен в настройках.

## Структура

```
src/
  app/            маршруты (expo-router)
  api/            контракт, демо-бэкенд, HTTP-клиент, хуки TanStack Query
  components/ui/  Glass, Text, Avatar, Icon, контролы (Segmented, Chip, Toggle, Row)
  components/chat сообщения, композер, «печатает…»
  theme/          токены концепта (цвета, радиусы, шрифты), светлая/тёмная
  store/          настройки (Zustand + persist)
  lib/            даты, плюрализация
```

## Правила

- Только `npx expo install <pkg>` для зависимостей — подбирает версии под SDK.
- Цвета и размеры — из `theme/tokens.ts`, не хардкодить.
- У каждого ИИ-участника есть значок «ИИ» (`AIBadge` / `AIPixel`): человек всегда видит, кто бот.
- Герои — только оригинальные персонажи.
