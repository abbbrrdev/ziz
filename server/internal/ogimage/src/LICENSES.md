# Источники и лицензии иконок

Эти SVG — вход для `internal/ogimage/gen` (HTML → PNG через Playwright,
результат лежит в `../assets/`). Логотип Ziz в этот список не входит — это
собственный знак проекта (`frontend/components/pixel-mark.tsx`), а не
иконка стороннего бренда.

| Файл            | Иконка     | Источник                                              | Лицензия | Версия пакета      |
|-----------------|------------|--------------------------------------------------------|----------|--------------------|
| `google.svg`    | Google «G», 4 цвета | Официальный логотип Google для кнопок входа — id `logo_googleg_48dp`, скачан напрямую с `www.gstatic.com/firebasejs/ui/2.0.0/images/auth/google.svg` (FirebaseUI, тот же домен и правообладатель, что сам Google) | © Google, товарный знак — используется по правилам Google Identity branding guidelines (developers.google.com/identity/branding-guidelines) для представления входа через Google, не свободная лицензия | — |
| `github.svg`    | GitHub (Octocat, монохром) | Simple Icons — simpleicons.org, npm `simple-icons` | CC0 1.0  | simple-icons@16.37.0 |
| `link.svg`      | link (generic-коннектор) | Lucide — lucide.dev, npm `lucide-static`               | ISC      | lucide-static@1.72.0 |
| `landmark.svg`  | landmark (банк)  | Lucide — lucide.dev, npm `lucide-static`               | ISC      | lucide-static@1.72.0 |
| `utensils.svg`  | utensils (трекер питания) | Lucide — lucide.dev, npm `lucide-static`      | ISC      | lucide-static@1.72.0 |
| `dumbbell.svg`  | dumbbell (напарник по залу) | Lucide — lucide.dev, npm `lucide-static`    | ISC      | lucide-static@1.72.0 |
| `timer.svg`     | timer (фокус-спринты) | Lucide — lucide.dev, npm `lucide-static`          | ISC      | lucide-static@1.72.0 |
| `star.svg`      | star (свой помощник) | Lucide — lucide.dev, npm `lucide-static`           | ISC      | lucide-static@1.72.0 |

CC0 1.0 Universal: https://creativecommons.org/publicdomain/zero/1.0/
ISC License: https://opensource.org/license/isc-license-txt

`file-xlsx.svg`, `file-docx.svg` и `file-pptx.svg` — собственные SVG-иконки документов Ziz.

`google.svg` — не open source: это товарный знак Google, используется только как логотип
«Войти через Google» на превью OAuth-страницы Ziz, как и разрешают официальные правила бренда;
перекрашивать его в другой цвет или менять форму нельзя.
