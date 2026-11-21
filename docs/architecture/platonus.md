# Пакет / раздел: platonus

`internal/platonus` — личный кабинет вуза Platonus (ASP.NET-портал без
публичного API и без OAuth): оценки, расписание. Включается только
`ZIZ_PLATONUS=on`, требует `ZIZ_SECRET_KEY`.

## Отличие от eGov/банков

Единственный пакет в проекте, который хранит реальный пароль от чужого
сервиса и сам логинится. Для eGov/банков принята обратная политика
(`internal/agent/gov.go`: «вход, ЭЦП, пароль, СМС-код и оплата — только
человек») — там есть деньги и юридическая подпись. Platonus — только
оценки/расписание, риск ниже, но пароль настоящий: обращайся с ним как с
OAuth-токенами `internal/connector`.

## Хранение

`internal/platonus.Store` — один файл `data/platonus.json`, одна запись на
владельца (повторный `platonus_connect` замещает прошлую). Пароль шифруется
AES-GCM под `ZIZ_SECRET_KEY` при записи и расшифровывается при `Open`, как в
`internal/connector`. `Store.Set` проверяет ссылку через
`netguard.ValidateHTTPSURL` (HTTPS, не loopback/LAN/CGNAT) до первого захода
браузера.

## Вход и чтение

`internal/platonus.Login` открывает `browser.Session` (отдельный от
`web_task` — ключ профиля `"platonus:"+owner`, чтобы cookies не пересекались)
и отправляет форму через `Session.SubmitLoginForm` (новый файл
`internal/browser/session_script.go`): находит поля логина/пароля по
типичным атрибутам, вводит значения через `Input.insertText` (CDP-команда,
не интерполяция в JS — значения никогда не попадают в текст скрипта), жмёт
кнопку входа. Успех определяется эвристикой `Session.LoggedIn` — на странице
больше нет видимого поля пароля.

**Ограничение, принятое осознанно**: точная вёрстка Platonus отличается между
вузами, поэтому `platonus.Snapshot` пока не парсит конкретные таблицы оценок/
расписания — читает видимый текст дэшборда целиком (`VisibleText`, до 4000
символов), хранит только хеш для детекции изменений и короткую выжимку текста
как `LastSummary`. Это даст знать «что-то обновилось» и показать кусок текста,
но не структурированную оценку/экзамен — донастроить `scrape.go` под
конкретный вуз после первого реального теста.

## Проверка и уведомления

`internal/app/platonus.go`: `platonusManager` реализует `agent.PlatonusAccount`
(`Connect`/`Status`/`Disconnect` для инструментов `platonus_connect`/
`platonus_status`/`platonus_disconnect`, не доступны в группах) и ведёт
отдельный тикер `startPlatonus`/`watchPlatonus`/`tickPlatonus` — раз в
`platonusCheckInterval` (4 часа; вход через реальный браузер дороже, чем
JSON-проверки gov/birthdays) последовательно логинится под каждого
подключённого владельца и сравнивает хеш страницы с прошлым. Те же тихие
часы/лимит в день, что у остальных проактивных сообщений
(`a.store.AllowProactive`), доставка — `d.out.Send` + `a.store.AppendHistory`
(тот же паттерн, что `gov.go`/`birthday.go` — проактивные сообщения сейчас не
журналируются в мобильный journal ни у одной фичи, не только у Platonus).

«Забудь меня» удаляет запись через `Store.Clear` (`internal/app/mydata.go`);
`my_data export` отдаёт `Store.Status` — без пароля.
