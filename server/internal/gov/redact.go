// Package gov holds the deliberately small, private document memory used by
// the government-services helpers. It never keeps identity or document
// numbers.
package gov

import (
	"regexp"
	"strings"
)

var (
	iinPattern = regexp.MustCompile(`(?i)(?:\bиин\b|\bжсн\b|\biin\b)\s*(?:[:№#]|номер)?\s*[0-9][0-9 -]{10,14}\b|\b[0-9]{12}\b`)
	docPattern = regexp.MustCompile(`(?i)(?:номер\s+|№\s*)(?:удостоверения(?:\s+личности)?|паспорта|водительских\s+прав|прав|техпаспорта|сртс|документа)\s*[:№#-]?\s*[A-ZА-ЯЁ]*[0-9][A-ZА-ЯЁ0-9 -]{2,}`)
)

// HasSensitive reports whether a string contains an IIN or a document
// number. It is used before writing any user-controlled document field.
func HasSensitive(text string) bool {
	return iinPattern.MatchString(text) || docPattern.MatchString(text)
}

// RedactSensitive removes values that must not enter chat history or a model
// prompt. It intentionally leaves dates and car registration plates intact:
// they are needed to set the allowed reminders and vehicle profile.
func RedactSensitive(text string) string {
	text = iinPattern.ReplaceAllString(text, "[скрыто]")
	return docPattern.ReplaceAllString(text, "номер документа [скрыто]")
}

func cleanField(value, name string) (string, error) {
	value = strings.TrimSpace(value)
	if HasSensitive(value) {
		return "", errSensitive(name)
	}
	return value, nil
}
