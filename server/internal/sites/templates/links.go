package templates

import (
	"html/template"
	"net/url"
	"strings"
)

// phoneDigits keeps only digits and a leading +, so the result is safe to mark as a trusted URL.
func phoneDigits(s string) string {
	var b strings.Builder
	for i, r := range strings.TrimSpace(s) {
		if r >= '0' && r <= '9' || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// telURL builds a tel: link. html/template would reject the tel: scheme, so the value is built
// from digits only and returned as template.URL.
func telURL(phone string) template.URL {
	d := phoneDigits(phone)
	if d == "" {
		return ""
	}
	return template.URL("tel:" + d)
}

// waURL builds a WhatsApp chat link for a phone number (digits only, no +).
func waURL(phone string) string {
	d := strings.TrimPrefix(phoneDigits(phone), "+")
	if strings.HasPrefix(d, "8") && len(d) == 11 { // Kazakh 8XXXXXXXXXX → 7XXXXXXXXXX
		d = "7" + d[1:]
	}
	if len(d) < 10 {
		return ""
	}
	return "https://wa.me/" + d
}

// socialURL turns "instagram.com/name" or "@name"-less links into an https URL. Anything that is
// not a plain host/path (javascript:, data:, …) is left for html/template to neutralise.
func socialURL(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return s
	}
	return "https://" + s
}

// socialLabel names a link by its service, falling back to the host.
func socialLabel(s string) string {
	u, err := url.Parse(socialURL(s))
	if err != nil || u.Host == "" {
		return s
	}
	h := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	switch {
	case strings.Contains(h, "instagram"):
		return "Instagram"
	case h == "wa.me" || strings.Contains(h, "whatsapp"):
		return "WhatsApp"
	case h == "t.me" || strings.Contains(h, "telegram"):
		return "Telegram"
	case strings.Contains(h, "tiktok"):
		return "TikTok"
	case strings.Contains(h, "youtube") || h == "youtu.be":
		return "YouTube"
	case strings.Contains(h, "2gis"):
		return "2ГИС"
	case strings.Contains(h, "kaspi"):
		return "Kaspi"
	}
	return h
}

// initial is the first letter of s (rune-safe), for the avatar placeholder.
func initial(s string) string {
	for _, r := range strings.TrimSpace(s) {
		return strings.ToUpper(string(r))
	}
	return ""
}
