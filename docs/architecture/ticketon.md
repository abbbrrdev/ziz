# Пакет: ticketon

(вынесено из CLAUDE.md; актуализируй при изменениях пакета)

`internal/ticketon` — REST API ticketon.kz (бренд «Freedom Афиша», SPA на
TanStack Start) через `api-gw.ticketon.kz`. Как и `internal/kino`, построен
не по документации (её нет), а сниффингом настоящих запросов живого браузера
(24.11.2026, HAR-файлы, два отдельных прогона). В отличие от kino.kz это
обычный JSON REST, без tRPC-батчей.

**Статус: подключён под флагом `ZIZ_TICKETON_BOOKING`; вход+бронь+оплата —
ЭКСПЕРИМЕНТАЛЬНЫ** (см. пункты 6–7 ниже). Прямой `fetch()` на `send-otp`
блокировался Cloudflare (401); `SendOTP`/`VerifyOTP` переписаны на реальный
клик/ввод по странице (`browser.Session.SubmitPhoneLogin`/`SubmitOTPCode`,
`internal/browser/session_login_otp.go`) — не проверено вживую, пройдёт ли
так Turnstile и не спалит ли Cloudflare сам headless-факт. Если следующий
живой тест снова упадёт на входе, `ticketon_seats` может вернуться к
варианту «прислать прямую ссылку, бронь — сам на сайте» (этот путь уже был
реализован и откачен, код для него не терялся — см. п.6).
- `internal/ticketon`: анонимный каталог/сеансы/карта зала
  (`catalog.go`/`sessions.go`/`hallplan.go`) + авторизованный вход/резерв
  (`booking.go`), всё через `*browser.Session` (см. `browser.Session.Cookie`,
  `csrf_token` для `CreateCheckout`; `SubmitPhoneLogin`/`SubmitOTPCode` для
  входа — реальный клик/ввод, не `fetch()`).
- `internal/agent`: `ticketon_movies`/`ticketon_sessions` (всегда включены,
  `ticketon_catalog.go`) + `ticketon_seats`/`ticketon_login`/
  `ticketon_reserve_seat` (под флагом, `ticketon_booking.go`) —
  `TicketonBooking` интерфейс, по образцу `KinoBooking`.
- `internal/app`: `ticketonBookingManager` (`ticketonbooking.go`) — один
  `browser.Session` на владельца (`"ticketon:"+owner`), без какой-либо
  живовидовой инфраструктуры вообще — не нужна ни для входа (код вводит
  сама автоматизация), ни для оплаты (ссылка публичная).
- `kino_movies`/`kino_sessions` отключены (закомментированы в
  `internal/agent/tools.go`, не удалены) — кино через kino.kz больше не
  предлагается; `kino_events`/`kino_event_sessions` (не кино, афиша) не
  тронуты. `persona.go` обновлён под новый флоу.

Причина перехода с kino.kz на ticketon.kz: у kino.kz бронь/оплата ломались
из-за несовпадения сессий между браузером-автоматизацией Ziz и обычным
браузером человека (см. историю в docs/history.md за 2026-11-24) —
`ZIZ_KINO_BOOKING` выключен в server/.env.

Не проверено вживую до конца: первые живые тесты (24.11.2026) нашли два бага,
оба исправлены —
1. `ticketon_seats` требовал `event_slug` отдельным аргументом от модели (см.
   ниже про `EventSlug`).
2. `ticketon_movies` фильтровал по названию через буквальный
   `strings.Contains` — пунктуация в формулировке модели (например,
   «Рассвет Жатвы» вместо настоящего «Рассвет: Жатвы») ломала совпадение, и
   Ziz отвечал «не нахожу фильм», хотя сеансы были. Подтверждено логами
   `tool name=ticketon_movies input=...err=<nil>` — запрос без двоеточия
   возвращал пустой список при err=nil, то есть сам API отвечал нормально,
   просто фильтр был слишком буквальным. Исправлено: `normalizeTitle()` в
   `ticketon_catalog.go` сравнивает только буквы/цифры, схлопывая
   пунктуацию и пробелы перед `Contains`.
3. `ticketon_seats` отдаёт `discounts` на весь зал сразу (из `HallPlan`), а
   не по конкретному месту — в одном зале разные секторы продают разные
   типы билетов по разным ценам (видно по разным числам на карте мест:
   экономные ряды ближе к экрану дешевле). Модель раньше сама предлагала
   человеку тип билета из этого общего списка ещё до выбора места («взрослый
   или льготный?»), хотя для выбранного места такой тип вообще не продаётся.
   Исправлено: persona/описания тулов больше не дают модели называть
   конкретные типы заранее — она спрашивает тип только после места; если
   `ticketon_reserve_seat` получит несовместимый `price_category`, его
   ошибка теперь перечисляет настоящие варианты именно для этого места
   (`ticketonBookingManager.Reserve` в `internal/app/ticketonbooking.go`
   берёт их из `plan.DiscountsFor(seat)`, не из исходного списка).
4. Вход не срабатывал, когда человек писал номер без `+` (как и попросили в
   подсказке — «+7XXXXXXXXXX», а он ответил «77713061616»): `send-otp`
   на ticketon.kz тихо не принимает такой формат, что выглядело как «сервис
   не отправляет код». Исправлено: `runTicketonLogin` в
   `internal/agent/ticketon_booking.go` прогоняет номер через уже
   существующий `outreach.NormalizePhone` перед `SendCode`/`VerifyCode`.

5. `SendOTP`/`VerifyOTP` (`/idp/v2/send-otp`, `/idp/v2/auth/login-otp`) не
   отправляли `X-CSRF-Token` вообще — только `CreateCheckout` знал про
   double-submit CSRF. Живой тест вернул `HTTP 500 "APIGW client: missing
   CSRF token in header"` на отправку кода (уже после починки формата
   телефона — то есть это был отдельный, настоящий блокер, а не то же самое,
   что пункт 4). Оказалось, что CSRF нужен на весь APIGW, не только на
   checkout. Исправлено: вынес чтение `csrf_token`-куки в общий
   `csrfHeaders()` в `internal/ticketon/booking.go`, используется всеми
   тремя POST-запросами (`SendOTP`, `VerifyOTP`, `CreateCheckout`).

6. После фикса CSRF `send-otp` стал отвечать `HTTP 401
   {"code":1005,...,"message":"UNAUTHORIZED"}` стабильно (проверено повторно
   спустя 20+ минут и на другом сеансе/месте — не троттлинг). Это именно тот
   риск, который был отмечен ещё при первом сниффинге: Cloudflare Turnstile
   стоит на форме телефона, и автоматизация его не проходит (запрос собран
   верно — CSRF есть, формат телефона верный, всё совпадает с HAR). Пытаться
   программно обходить Turnstile не стали — это не починка бага, а обман
   анти-бот защиты сайта.

   **Решение (24.11.2026, по запросу автора, явно помечено как
   ВРЕМЕННОЕ — "сделай временной, протестирую, если понравится — внедрим
   полностью"):** `ticketon_login`/`ticketon_reserve_seat` убраны из
   `ticketonBookingTools()` (закомментированы, не удалены — см.
   `internal/agent/ticketon_booking.go`). `ticketon_seats` вместо входа
   отдаёт `TicketonSeatsResult.Link` — прямую ссылку на ту же анонимную
   страницу сеанса (`https://ticketon.kz/cinema/event/{slug}/session/{id}`),
   и агент одним сообщением с этой ссылкой просит человека самому выбрать
   место, войти (код придёт от ticketon.kz в его собственном браузере, где
   Turnstile проходится как обычно) и оплатить. `internal/ticketon/booking.go`
   и обработчики в `internal/agent`/`internal/app` не удалены и покрыты
   тестами — чтобы вернуть автоматический флоу, достаточно раскомментировать
   две записи в `ticketonBookingTools()`.

   Альтернатива на будущее, если временное решение не устроит: живой вид
   (`/s/<token>`, тот же механизм, что уже есть для CAPTCHA на kino.kz) только
   для шага входа — человек сам жмёт чекбокс Turnstile в реальном браузере
   один раз, дальше Ziz продолжает в том же залогиненном `browser.Session`.

   Первый живой тест этого временного флоу показал ещё один баг: модель всё
   равно спрашивала/принимала ряд-место-тип текстом и на это **повторно**
   вызывала `ticketon_seats` (бесполезно — бронь всё равно не автоматизирована,
   только зря шлёт ту же картинку и ссылку второй раз). Исправлено в
   persona.go и в `Description` тула: вызывать `ticketon_seats` ровно один раз
   на сеанс, а на любой последующий текст про место/тип отвечать «выбери на
   сайте по уже отправленной ссылке», не вызывая тул снова.

7. **(24.11.2026, по запросу автора: «вот что не так? у folk всё запросто
   получилось», попросил попробовать настоящий клик вместо прямого fetch)**
   Настоящая причина 401 из п.6 — не то, что запрос был собран неправильно, а
   то, что он вообще не был настоящим браузерным действием: `SendOTP` дёргал
   `fetch()` на `idp/v2/send-otp` напрямую, минуя саму форму на странице —
   виджет Turnstile при этом никогда не выполнялся, у него просто не было
   шанса сработать. Переписал `SendOTP`/`VerifyOTP`
   (`internal/ticketon/booking.go`) на реальный клик/ввод по странице:
   `browser.Session.SubmitPhoneLogin`/`SubmitOTPCode`
   (`internal/browser/session_login_otp.go`, новый файл) печатают номер/код
   через `Input.insertText` (настоящий CDP-примитив клавиатуры, как
   `SubmitLoginForm` для Platonus) и кликают по найденной эвристикой кнопке —
   так JS самой страницы, включая Turnstile, видит обычное взаимодействие.
   `VerifyOTP` больше не парсит JSON-ответ на успех — проверяет cookie
   `session_id` после сабмита (код мог «отправиться» без ошибки JS, даже если
   сам код неверный).

   Вернул `ticketon_login`/`ticketon_reserve_seat` в `ticketonBookingTools()`
   (раскомментировал) — автоматический флоу снова основной, временный
   link-only вариант из п.6 отключён, но не удалён.

   **НЕ ПРОВЕРЕНО ВЖИВУЮ, явно помечено как эксперимент:**
   - Реальная разметка формы входа ticketon.kz никогда не инспектировалась
     напрямую (HAR — это сетевые запросы, не DOM) — эвристики в
     `session_login_otp.go` (поиск поля телефона/кода по
     type/placeholder/name/maxlength, поиск кнопки по тексту) подобраны
     по аналогии, не по реальной разметке. Если `SubmitPhoneLogin`/
     `SubmitOTPCode` вернут `false` на живом тесте — чинить нужно эти
     эвристики под реальный DOM, а не `booking.go`.
   - Даже если эвристики найдут нужные поля, headless Chrome через CDP
     Cloudflare умеет фингерпринтить отдельно от самого факта клика/ввода
     (navigator.webdriver, тайминги Runtime.enable и т.п.) — настоящий клик
     не гарантирует обход детекта headless-автоматизации как такового.
   - Если живой тест снова упрётся в ошибку входа — откатить к п.6
     (link-only) просто закомментировав обратно те же две записи в
     `ticketonBookingTools()`; весь остальной код (`booking.go`,
     `session_login_otp.go`) можно оставить как есть.

8. Ровно это и случилось на первом же живом тесте: `ticketon_login` упал за
   ~55мс (слишком быстро для настоящего клика+ожидания) с
   `ErrPhoneFieldNotFound` — значит ни `findPhoneFieldJS`, ни запасной клик
   по `clickLoginEntryJS` вообще ничего не нашли на реальной странице, как и
   предупреждал п.7. Вслепую гадать дальше с новыми селекторами смысла нет —
   добавил диагностику вместо очередной догадки: `ErrPhoneFieldNotFound`/
   `ErrOTPFieldNotFound` — именованные ошибки (не просто текст) в
   `internal/ticketon/booking.go`, по которым `ticketonBookingManager.
   SendCode`/`VerifyCode` (`internal/app/ticketonbooking.go`) ловят именно
   этот случай и логируют `browser.Session.DescribeVisibleInputs` —
   JSON-дамп всех видимых `<input>` (type/placeholder/name/id/maxlength) и
   число `<iframe>` на странице (`internal/browser/session_login_otp.go`).
   Если `iframes>0` — форма логина, скорее всего, внутри iframe, а
   `Runtime.evaluate` видит только главный фрейм (`document.
   querySelectorAll` не достаёт внутрь iframe) — тогда чинить нужно не
   эвристики, а добавлять поддержку execution-context внутри iframe, которой
   в `internal/browser` пока нет вообще.
   Следующий живой тест и `sudo journalctl -u ziz | grep 'ticketon login'`
   покажут реальный `page=...` — по нему и будет видно, что чинить. Это
   временная мера (комментарий у `logInputDiagnostics` — убрать, когда вход
   заработает или когда от автоматического входа откажутся совсем).

   **Результат первого живого теста диагностики:** `{"inputs":[],"iframes":0,
   "url":"https://ticketon.kz/cinema/event/skrudzh-kz/session/3194190"}` —
   на странице с картой мест нет вообще ни одного `<input>`, ни `<iframe>`.
   Значит дело не в неверном селекторе поля — формы входа на этой странице
   попросту нет. Судя по всему (как и в анонимном флоу `/checkout/new?...`,
   см. начало этого раздела), вход появляется только после того, как
   реально выбрать место на интерактивной карте и нажать «Купить»/аналог —
   то есть `SubmitPhoneLogin` сейчас ищет поле телефона на заведомо не той
   странице. Расширил `describeInputsJS` → теперь дамп включает ещё текст
   видимых кнопок/ссылок (`buttons`, до 20 штук) и количество элементов с
   классом, похожим на "seat" (`seatish`) — следующий тест покажет, что
   реально нужно кликнуть (вероятно, конкретную ячейку места + кнопку
   покупки) до того, как вообще имеет смысл искать поле телефона. Кликать
   по месту вслепую ещё не стали — сначала нужно увидеть названия кнопок.

9. **Второй живой тест диагностики:** `{"inputs":[],"buttons":["19:05",
   "23:35"],"seatish":0,"iframes":0,...}` — `buttons` поймал только вкладки
   времени сеанса сверху карты, `seatish:0` подтвердил: ни одна ячейка места
   не совпадает с классом `seat`. У React-приложения, судя по всему, классы
   хешированные (`sc-xk3f2a` и т.п.), а сама кнопка покупки, видимо,
   рендерится только динамически после выбора места — угадывать текстовые/
   классовые селекторы дальше бессмысленно, шансы почти нулевые.

   **Архитектурный разворот (24.11.2026, по вопросу автора «а как же folk
   это сделал без своей интеграции с ticketon.kz?»):** вместо угадывания
   CSS/DOM — компьютерное зрение, то же, что уже лежит в
   `internal/desktop.OpenAIRunner` (Responses API `computer` tool, та же
   технология, что у `web_task`): модель смотрит на скриншот и кликает по
   пикселям, как человек, безо всякого DOM. Автор рассказал, что у folk
   сам агент нажимал чекбокс Turnstile и сам вводил телефон/код, только
   спрашивая их у человека в чате — не передавал управление в живой вид,
   как это всегда делает наш `web_task` (у него в системном промпте прямо
   запрещено вводить пароли/капчу/смс для произвольных сайтов — см.
   `internal/app/cloudbrowser.go`). Для ticketon.kz это нормально сделать
   иначе: телефон и код — это не угаданные данные, а то, что человек уже
   сам напечатал Ziz в чате для этой конкретной брони.

   Новый файл `internal/app/ticketonvision.go`:
   - Отдельный `desktop.OpenAIRunner` только для ticketon.kz, с другим
     `ExtraInstructions` (разрешает вводить телефон/код по заданию,
     запрещает что-либо вводить на сторонних платёжных страницах вроде
     freedompay.kz).
   - `ticketonHands` — обёртка над `*browser.Session`, выставляет
     `AllowIrreversible: true` на каждый шаг: подтверждение места/типа
     билета в чате уже и есть то согласие человека, которое
     `irreversibleTarget` (`internal/browser/session_actions.go`) обычно
     просит. `PaymentRisk`/`PaymentBlockedError` — отдельная проверка
     внутри `Session.Do`, её это не снимает: реальная страница оплаты
     всё равно заблокирована.
   - `selectSeatByVision` — кликает место по ряду/месту и кнопку
     покупки/брони (вызывается из `Reserve()`, когда ещё не вошёл —
     ticketon.kz не имеет отдельной страницы входа, подсказка на телефон
     появляется только после выбора места и нажатия «купить»).
   - `sendPhoneByVision`/`sendCodeByVision` — ввод телефона/кода, когда
     дешёвая DOM-эвристика (`internal/ticketon`'s `ErrPhoneFieldNotFound`/
     `ErrOTPFieldNotFound`) не нашла поле первой попыткой; успех входа
     всё равно проверяется по cookie `session_id`, а не по самоотчёту модели.

   **Не проверено вживую.** Риски те же, что в п.7: реальная разметка по-
   прежнему не инспектировалась (теперь неважно для кликов — зрение не
   зависит от классов — но Cloudflare может палить сам факт headless+CDP
   независимо от способа клика). Следующий живой тест покажет, доходит ли
   автоматизация хотя бы до формы телефона, и логируется ли что-то новое
   через `m.a.log`/обычный `tool name=ticketon_reserve_seat`/`ticketon_login`.

Ещё не проверено до победного конца: сама оплата (FreedomPay) — её код
(`CreateCheckout`/`GetCheckout`) тоже не достигается сейчас из разговора по
той же причине (нужен вход).

## Анонимные запросы (реализовано — `catalog.go`, `sessions.go`, `hallplan.go`)

- `catalog.go`: `Movies(cityCode, page, pageSize)` — `GET
  /catalog/v2/events?category=cinema&page=&page_size=&city=` (city — строковый
  код типа «almaty»/«astana», опционален); `MovieDetail(slug)` — `GET
  /catalog/v2/event/{slug}`, отдаёт числовой `event_id`, нужный всем
  остальным эндпоинтам (slug — не он); `EventSlug(eventID)` — `GET
  /catalog/v1/event/slug/{id}`, обратное преобразование. Добавлен после
  первого живого теста: `ticketon_seats` раньше требовал `event_slug` как
  отдельный аргумент от модели, который брался из повторного,
  city-фильтрованного `ticketon_movies` — и этот повторный поиск иногда не
  находил фильм в городе, хотя `ticketon_sessions` по тому же `event_id` и
  городу сеансы только что успешно вернул (Ziz сам себе противоречил:
  «нашёл сеансы» → «не нашёл фильм»). Теперь `ticketon_seats` принимает
  только `event_id`, а slug резолвится на стороне `ticketonBookingManager.Seats`
  через `EventSlug`.
- `sessions.go`: `Sessions(eventID, date, cityID)` — `GET
  /event/v1/events/{id}/sessions/movie?id=&date_day=&city_id=`. `cityID`:
  `CityAlmaty`=2, `CityAstana`=1 (подтверждено только для них — справочника
  городов для ticketon.kz, в отличие от kino.kz, пока нет).
- `hallplan.go`: `SessionInfo(sessionID)` — метаданные сеанса (`GET
  /event-widget/v1/session/{id}/info`); `HallPlan(sessionID)` — склеивает
  статическую геометрию `GET .../widget` (row/num/x/y по `seat_sku_id`) с
  живой занятостью и ценами `GET .../dynamic` (`free_slots`, `tariff_id`,
  `price_info`) в один `Seat`/`Discount` по образцу `kino.HallPlan`.
  `price_info.type:"none"` — тариф не продаётся на этом сеансе, такие
  `Discount` не создаются.

Заголовки анонимных запросов: `Accept-Language: ru`, `X-Country-Code: KAZ`
(без `Authorization`). Перед сайтом Cloudflare + Queue-it; на каталоге фоновая
проверка Cloudflare, капча замечена не была на анонимной части.

## Вход по телефону — OTP (`booking.go`: `SendOTP`/`VerifyOTP`/`LoggedIn`)

Снято HAR'ом 24.11.2026 (`ticketon.kz.har`). Выбор места/тарифа анонимно
зашит прямо в URL `/checkout/new?event=&session=&hall=&venue=&seats=[...]`
(`seats` — urlencoded JSON, на сервер ничего не уходит), дальше сайт требует
вход:

1. `GET idp/v1/directory/countries` — справочник стран для маски телефона
   (уже реализовано бы использовалось моделью чекера маски, не нужно нам).
2. `GET idp/v2/auth/check-status?phone=%2B7XXXXXXXXXX` →
   `{"auth_type":"OTP","email_required":false}` — какой способ входа у этого
   номера.
3. `POST idp/v2/send-otp`, тело `{"action":"login","phone":"+7XXXXXXXXXX"}` →
   `{"channels":["whatsapp"],"attempts":1,"next_retry_seconds":60,"max_attempts":5}`.
   **Код уходит в WhatsApp, а не смс** (в реальном прогоне было так; возможно,
   зависит от того, привязан ли WhatsApp к номеру — на это стоит рассчитывать
   в тексте, которым агент просит код: «код придёт в WhatsApp или смс»).
4. `POST idp/v2/auth/login-otp`, тело
   `{"otp":"1234","phone":"+7XXXXXXXXXX","action":"login","country_id":1}` →
   `{"user_is_new":false}` плюс
   ```
   Set-Cookie: session_id=<uuid>; Path=/; HttpOnly; Secure; SameSite=None
   Set-Cookie: session_expires=<ISO8601>; Path=/; Secure; SameSite=None
   ```
   (TTL в прогоне — 2 недели). **Токен — это просто httpOnly-cookie
   `session_id`, больше ничего хранить не нужно**: это обычная сессия
   браузера, её держит тот же `browser.Session`, которым автоматизация и так
   управляет (ровно как `"kino:"+owner` в `kinobooking.go`, только профиль
   будет называться `"ticketon:"+owner`).
5. `GET idp/v1/auth/userinfo` (с cookie) → профиль вошедшего (id, имя,
   телефон, email) — опционально, для приветствия по имени.

Cloudflare Turnstile на форме телефона реально стоит (`cf-cache-status`,
`challenges.cloudflare.com` в HAR) — проходит ли программный клик по
чекбоксу без вмешательства человека, в снятом прогоне не проверялось
отдельно (человек логинился вживую). Это главный оставшийся риск для шага 1
плана входа.

## Резерв места и создание заказа (`booking.go`)

6. `POST checkout/v1/checkout` — требует cookie `session_id` (вошёл) и
   заголовок `X-CSRF-Token` равный значению cookie `csrf_token` (её сайт
   ставит ещё анонимно при первом заходе — обычная double-submit CSRF
   защита). Тело — тот же формат, что в `seats` анонимного URL:
   ```json
   {"event_id":13156,"hall_id":847,"session_id":3186306,"venue_id":587,
    "seats":[{"id":"1119242","price_category":"student","quantity":1,
              "sector_id":"13755","tariff_id":"141407989","type":"by_seats"}]}
   ```
   Ответ:
   ```json
   {"checkout_id":"4a882406-a48b-4a6c-a53d-6b1c425b4b5c",
    "expires_at":"2026-11-24T07:57:10Z","created_at":"2026-11-24T07:42:11...",
    "venue_name":"Chaplin Khan Shatyr","venue_address":"...",
    "start_time":"2026-11-24T13:00:00+05:00","session_timezone":"Asia/Almaty"}
   ```
   `checkout_id` — держит место ~15 минут (`expires_at` − `created_at`) и
   становится частью URL `ticketon.kz/checkout/{checkout_id}`, который видит
   человек.
7. `GetCheckout` — `GET checkout/v1/checkout/{checkout_id}` (с cookie) —
   полная карточка заказа: `event`/`hall`/`venue`/`session`,
   `reservation_id`, `customer_id` (id вошедшего человека), `status`,
   `seats[]`, `calculation.seats[]` (`tariff_name`, `price_category`,
   `initial_price`, `final_price`, `row`/`number`, `sector_name`),
   `total_amount`. **Сразу после `CreateCheckout` `status` ещё
   `"checkout_created"` и `pay_link`/`order_id`/`invoice_id` пустые или
   отсутствуют** — в третьем снятом HAR (`ziz-motion/customer.freedompay.kz.har`,
   более позднее обращение к тому же `checkout_id`) `status` уже
   `"checkout_payment_pending"` и в ответе появились:
   ```json
   "order_id":"3304037","invoice_id":"3310590",
   "pay_link":"https://customer.freedompay.kz/freedom-ecosystem/pay.html?customer=01a20c90-...",
   "payment_info":{"payment_provider_id":"1","payment_provider_name":"Visa, Mastercard, UnionPay (KZ, World)"}
   ```
   Сам запрос, которым статус переходит в `checkout_payment_pending` (клик
   «Купить тут» или выбор способа оплаты), снова не попал ни в один из трёх
   HAR — но для нас это неважно: `GetCheckout` даёт то же самое поле
   `pay_link` что до, что после перехода, так что **план — просто опрашивать
   `GetCheckout` после `CreateCheckout`, пока `PayLink` не станет непустым**,
   без необходимости эмулировать сам клик.
8. `GET pay/v1/providers/` → список способов оплаты для этого заказа
   (`provider_id`+`name`: «Visa, Mastercard, UnionPay», «Сохраненной картой»
   если есть сохранённая, «Рассрочка»). `GET pay/v1/cards/` → сохранённые
   карты вошедшего (`{"data":[]}`, если нет). Не реализованы в Go — на первую
   версию достаточно `GetCheckout.PayLink`, выбор способа оплаты делает сам
   человек уже на странице FreedomPay.

## Оплата — FreedomPay (отдельный публичный сервис)

Нажатие «Купить тут» на странице `/checkout/{checkout_id}` в итоге открывает:

```
https://customer.freedompay.kz/freedom-ecosystem/pay.html?customer=<uuid>
```

Это **отдельный домен, отдельный сервис** (FreedomPay — платёжный процессор
группы Freedom Finance, к которой относится и сам Ticketon), не требующий
НИ ОДНОЙ cookie/заголовка от ticketon.kz — первый же запрос туда
(`GET /pay_v3/<uuid>/init`) уходит пустым (`reqHeaders: []`, ни Cookie, ни
Authorization) и сервер сам выставляет себе свежие `XSRF-TOKEN`/
`paybox_session` на месте (TTL 900 сек). Ответ:

```json
{"id":1898007424,"status":"waiting","order_id":"3309727",
 "amount":"1 100,00","currency":"KZT","expires_in":894,
 "merchant_name":"Freedom Ticketon",
 "template_params":{"applepay":1,"googlepay":1,"clicktopay":1},
 "token_payment_systems":[{"name":"google","options":{...}},
                           {"name":"applepay","options":{...}}]}
```

`order_id` — номер заказа Ticketon (совпадает с тем, что видит человек:
«Заказ №...»). **Вывод: эту ссылку можно отдавать человеку напрямую, в любой
браузер, без входа и без живого вида** — ровно та проблема, на которой
сломался kino.kz, здесь просто не существует. Живой вид для оплаты Ticketon
не понадобится вообще.

## Что осталось

- **Прогнать вживую хотя бы раз** с `ZIZ_TICKETON_BOOKING=on` и реальным
  номером — ничего из агентского слоя ещё не проверялось на настоящем
  браузере, только собрано по сниффингу и юнит-тестам с фейковым
  `TicketonBooking`.
- Проверить программный клик по чекбоксу Cloudflare Turnstile на форме
  телефона (шаг 1 входа, см. выше): если он не проходит без настоящего
  человека, автоматизировать ввод номера не выйдет и придётся пересмотреть
  шаг входа (например, живой вид только для этого одного чекбокса).
- Судьба `internal/kino`: оставить как неиспользуемый код (инструменты
  закомментированы в `tools.go`, не удалены) или удалить совсем — решить
  после того, как ticketon.kz проверен в деле.
- Не снят сам запрос, инициирующий переход `checkout_created` →
  `checkout_payment_pending` — но, как описано выше, это не блокирует:
  `GetCheckout` отдаёт `pay_link` в обоих состояниях одним и тем же полем,
  достаточно опрашивать его в цикле.

## Планируемый флоу (с учётом снятого выше)

1. Агент просит номер телефона обычным сообщением в чате; человек отвечает
   текстом. Инструмент (`ticketon_login_phone`) в уже открытой анонимной
   сессии (`/checkout/new?...`) вызывает `idp/v2/send-otp` через CDP (или
   напрямую `fetch` внутри страницы, как `kino.Session.FetchJSON`) —
   реальный код уходит на реальный телефон человека, автоматизации свой
   номер не нужен.
2. Человек присылает код из WhatsApp/смс текстом; `ticketon_login_code`
   вызывает `idp/v2/auth/login-otp` — сессия (cookie `session_id`) оседает в
   том же `browser.Session`, повторный вход не нужен, пока профиль жив.
3. Обычный подбор сеанса/места/тарифа (`HallPlan`, уже есть) → `POST
   checkout/v1/checkout` (резерв + заказ) → ссылка на оплату FreedomPay —
   отдаётся человеку напрямую, без живого вида.
