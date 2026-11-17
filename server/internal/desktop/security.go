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
