package flights

import "strings"

// aviasalesBase is задача 47's explicit choice — ссылки на aviasales.kz, the
// .kz storefront, not .com/.ru.
const aviasalesBase = "https://aviasales.kz"

// BuildLink turns a provider-relative link (e.g. "/search/ALA1012NQZ1701?t=...")
// into a full, clickable URL, appending the partner marker if one is
// configured (ZIZ_FLIGHTS_MARKER). rel is trusted to come from the provider's
// own response, never from a person's text.
func BuildLink(rel, marker string) string {
	if rel == "" {
		return ""
	}
	full := rel
	if !strings.HasPrefix(full, "http://") && !strings.HasPrefix(full, "https://") {
		if !strings.HasPrefix(full, "/") {
			full = "/" + full
		}
		full = aviasalesBase + full
	}
	if marker == "" {
		return full
	}
	sep := "?"
	if strings.Contains(full, "?") {
		sep = "&"
	}
	return full + sep + "marker=" + marker
}

// SearchURL builds a generic aviasales.kz route search link from scratch —
// unlike BuildLink, there's no provider-returned "link" to work from yet:
// a watch needs *some* valid https URL for Watch.URL the moment it's
// created, before its first check ever runs and finds a real cached offer
// (whose own link then shows up in the notification text instead). Follows
// Aviasales' own "/search/{origin}{ddmm}{destination}{ddmm?}1" convention.
func SearchURL(origin, destination, departureAt, returnAt, marker string) string {
	rel := "/search/" + origin + ddmm(departureAt) + destination
	if returnAt != "" {
		rel += ddmm(returnAt)
	}
	rel += "1"
	return BuildLink(rel, marker)
}

// ddmm turns "YYYY-MM-DD" into "DDMM", or "YYYY-MM" (month-only) into
// "01MM" — Aviasales' URL scheme has no "whole month" notion, so the 1st is
// as reasonable a placeholder day as any for a link nobody is meant to
// treat as an exact offer.
func ddmm(date string) string {
	parts := strings.Split(date, "-")
	switch len(parts) {
	case 3:
		return parts[2] + parts[1]
	case 2:
		return "01" + parts[1]
	default:
		return "0101"
	}
}
