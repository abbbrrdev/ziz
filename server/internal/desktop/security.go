package desktop

import "regexp"

// dangerousElement matches a role or name that means "stop and ask a human
// before acting here" (задача 44, п.5): password/card/SMS-code fields and
// payment/delete/send buttons. Same spirit as internal/browserbase's
// sensitivePage/finalAction, applied to one accessibility-tree element
// instead of a whole page.
var dangerousElement = regexp.MustCompile(`(?i)(password|парол|\bcvv\b|\bcvc\b|card[ _-]?(?:number|details)?|данные[а-я ]{0,12}карты|номер[а-я ]{0,12}карты|\b(?:sms|otp)[ _-]?code\b|код[а-я ]{0,24}подтвержден|\bpay(?:ment)?\b|оплат|купить|checkout|\bdelete\b|удалит|\bremove\b|удалени|\bsend\b|отправ(?:ить|ка|ь)|\btransfer\b|перевод[а-я ]{0,12}денег)`)

// isDangerous reports whether an element's role or name suggests the
// runner is about to touch a password/card/code field or trigger a
// payment/delete/send action.
func isDangerous(n treeNode) bool {
	return dangerousElement.MatchString(n.Role) || dangerousElement.MatchString(n.Name)
}

// permissionElement matches a button that grants a system/site permission
// (geolocation, camera, microphone, notifications, "allow access to…") —
// задача "desktop ux round 3" п.2: the executor must never tap this on its
// own initiative, only after a human says «да» to the resulting confirm.
// No \b here: Go's RE2 \b is ASCII-only and doesn't treat a boundary next
// to a Cyrillic letter as a boundary at all, which silently never matched
// "Разрешить" during testing — the standalone-button case is anchored with
// ^…$ instead, and the "allow/разрешить + context word" case doesn't need
// a boundary since both keywords are specific enough on their own.
var permissionElement = regexp.MustCompile(`(?i)^\s*(allow|разреш(?:ить|и))\s*$|(?:allow|разреш(?:ить|и)).{0,40}(location|геолокац|camera|камер|microphone|микрофон|notifications?|уведомлен|access|доступ|control|управля)`)

// isPermissionGrant reports whether an element's name is a button that
// grants a permission, rather than declines/dismisses one — "Не разрешать"/
// "Blocked"/a close button never match this, by design: declining a
// permission needs no confirmation at all.
func isPermissionGrant(n treeNode) bool {
	return permissionElement.MatchString(n.Name)
}

// injection matches the same common prompt-injection phrasing
// internal/browserbase strips from page text — accessibility-tree element
// names/values are just as untrusted as a web page's text.
var injection = regexp.MustCompile(`(?i)(ignore.{0,40}(previous|instructions|систем)|system prompt|developer message|инструкц.{0,30}(игнор|систем)|do not follow|act as)`)

// sanitizeText removes an injection attempt from one piece of element text
// (name or value) rather than dropping the whole element — losing a
// button's visible label would make the snapshot useless to the model.
func sanitizeText(s string) string {
	return injection.ReplaceAllString(s, "[строка скрыта: похожа на попытку инструкции]")
}
