# Пакет / раздел: sites

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

- `internal/sites/templates` — 7 самодостаточных HTML-шаблонов мини-сайтов (задача 23):
  `wedding`, `toi` (қыз ұзату / сүндет той), `birthday`, `kids`, `event`, `business-card`,
  `menu`. `go:embed`, html/template (контекстное автоэкранирование — весь текст от Qwen и
  человека безопасен), CSS и шрифты встроены в страницу (`<style>` + `@font-face` с data:-URI, WOFF2-сабсеты latin+кириллица+казахские буквы+₸ из `fonts/`, OFL — `fonts/OFL.txt`; у каждого Kind свои 1–2 семейства: свадьба — Cormorant, той — Yeseva One + Ysabeau, ДР — Rubik, детский — Nunito, событие — Oswald + Golos, визитка — Onest, меню — Forum + Golos), без JS и без запросов к сторонним серверам; вес страницы ≤ 300 КБ (тест). Палитры заданы парами светлая/тёмная на тему. Ссылки: 2ГИС и Google Maps по координатам, `tel:`/WhatsApp из телефона (только цифры, `links.go`), соцсети подписываются по домену. RSVP-форма содержит honeypot-поле `website` (сервер должен отбрасывать заполненные). У каждого шаблона 2–3 цветовые темы
  (`Themes(kind)`/`DefaultTheme(kind)`), у каждой темы — светлый/тёмный вариант через
  `prefers-color-scheme` и необязательный форс `SiteContent.Mode` (`data-mode="light"/"dark"`
  на `<html>`, по шаблону Artifact: токены на `:root[data-theme=...]`, тёмный override в
  `@media` с `:not([data-mode="light"])`, форс — явным атрибутом). `SiteContent.Lang`
  (`ru`/`kk`/`both`) переключает статические подписи (`i18n.go`, `UI`/`newUI`) — текст, который
  пишет сам человек или Qwen (заголовок, история, программа, меню), не переводится.
- `Render(w, SiteContent) error` / `RenderString(SiteContent) (string, error)` — вся
  публичная поверхность пакета. Неизвестный `Kind` — ошибка; неизвестная/пустая `Theme` —
  тихий fallback на `DefaultTheme(Kind)` (более вероятная причина — правка с несуществующим
  для этого шаблона цветом, а не повод провалить фоновое дело). `SiteContent` — то, что Qwen
  (или облачный фолбэк) собирает из ответов человека и патчит по правкам («поменяй цвет на
  бежевый», «добавь программу вечера»): заголовок/повод/дата/время/место/адрес/координаты,
  дресс-код, история, программа (`[]ProgramItem`), фото (`[]Photo` — уже обработанные
  `internal/sites`: EXIF снят, ресайз сделан), включённость RSVP-секции, для визитки —
  роль/телефон/соцсети, для меню — `[]MenuSection`.
- RSVP-секция в `base.html` — только разметка (форма без `action`, без JS, с honeypot-полем `website`):
  слой хранения/эндпоинта/антиспама — задача `internal/sites` (Store, slugs, `data/sites.json`,
  `data/sites/<slug>/`), агентских инструментов (`create_site`/`update_site`/`site_rsvps`/…)
  и Qwen-заполнения `SiteContent` — следующий шаг (Codex), этот пакет их не трогает.
- Тесты (`templates_test.go`): рендер всех `Kind × Theme × Mode × Lang` без паник,
  XSS-фикстура (`<script>…</script>` во всех текстовых полях) не встречается в выводе как
  тег — только как `&lt;script&gt;…`; неизвестный `Kind` — ошибка; неизвестная `Theme` —
  фолбэк; минимальный контент не рисует RSVP/галерею, если их не просили;
  `data-mode` отсутствует на `<html>` при `ModeAuto`. `TestGeneratePreview` сохраняет по
  файлу на каждую комбинацию шаблон/тема/режим в `internal/sites/templates/preview/`
  (не в git — см. `.gitignore`) для визуальной проверки в браузере.
