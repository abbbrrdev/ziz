// Package render turns the small Markdown dialect used by Ziz into the
// safest useful representation for each messenger.  It intentionally is not
// a general Markdown implementation: model output is untrusted and the
// supported subset stays small enough to keep Telegram HTML well formed.
package render

import (
	"html"
	"net/url"
	"strings"
	"unicode/utf8"
)

// TelegramLimit is the largest text payload accepted by Telegram's Bot API.
const TelegramLimit = 4096

type format uint8

const (
	telegram format = iota
	whatsApp
	plain
)

// Telegram renders lightweight Markdown as Telegram's HTML dialect.
func Telegram(markdown string) string { return render(markdown, telegram) }

// WhatsApp renders lightweight Markdown in the syntax supported by ordinary
// WhatsApp clients. Links deliberately stay visible, because rich link labels
// are not reliable for a linked (non-Business-API) account.
func WhatsApp(markdown string) string { return render(markdown, whatsApp) }

// Plain removes lightweight Markdown while retaining the useful destination
// of every link. It is used by iMessage and any future text-only channel.
func Plain(markdown string) string { return render(markdown, plain) }

func render(markdown string, target format) string {
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	markdown = strings.ReplaceAll(markdown, "\r", "\n")
	lines := strings.Split(markdown, "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if title, ok := heading(trimmed); ok {
			lines[i] = wrap(target, "bold", inline(title, target))
			continue
		}
		if body, ok := bullet(trimmed); ok {
			lines[i] = "• " + inline(body, target)
			continue
		}
		lines[i] = inline(line, target)
	}
	return strings.Join(lines, "\n")
}

func heading(line string) (string, bool) {
	n := 0
	for n < len(line) && n < 6 && line[n] == '#' {
		n++
	}
	if n == 0 || n == len(line) || line[n] != ' ' {
		return "", false
	}
	return strings.TrimSpace(line[n+1:]), true
}

func bullet(line string) (string, bool) {
	if len(line) >= 2 && (line[0] == '-' || line[0] == '*' || line[0] == '+') && line[1] == ' ' {
		return line[2:], true
	}
	return "", false
}

// inline recognises only links, bold, italic and inline code. An unfinished
// marker is emitted literally (and escaped for HTML), rather than creating a
// malformed Telegram entity.
func inline(s string, target format) string {
	var b strings.Builder
	for len(s) > 0 {
		if strings.HasPrefix(s, "[") {
			if endText := strings.Index(s, "]("); endText > 0 {
				urlStart := endText + 2
				if endURL := strings.IndexByte(s[urlStart:], ')'); endURL >= 0 {
					href := s[urlStart : urlStart+endURL]
					if safeURL(href) {
						label := inline(s[1:endText], target)
						b.WriteString(link(target, label, href))
						s = s[urlStart+endURL+1:]
						continue
					}
				}
			}
		}
		if strings.HasPrefix(s, "**") {
			if end := strings.Index(s[2:], "**"); end >= 0 {
				b.WriteString(wrap(target, "bold", inline(s[2:2+end], target)))
				s = s[2+end+2:]
				continue
			}
		}
		if s[0] == '`' {
			if end := strings.IndexByte(s[1:], '`'); end >= 0 {
				b.WriteString(wrap(target, "code", literal(s[1:1+end], target)))
				s = s[end+2:]
				continue
			}
		}
		if s[0] == '*' || s[0] == '_' {
			mark := s[0]
			if end := strings.IndexByte(s[1:], mark); end > 0 {
				b.WriteString(wrap(target, "italic", inline(s[1:1+end], target)))
				s = s[end+2:]
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			// A model response should always be UTF-8, but replacing an invalid
			// byte keeps the resulting Telegram HTML valid in the rare bad case.
			b.WriteRune('�')
		} else {
			b.WriteString(literal(s[:n], target))
		}
		s = s[n:]
	}
	return b.String()
}

func literal(s string, target format) string {
	if target == telegram {
		return html.EscapeString(s)
	}
	return s
}

func wrap(target format, kind, body string) string {
	switch target {
	case telegram:
		switch kind {
		case "bold":
			return "<b>" + body + "</b>"
		case "italic":
			return "<i>" + body + "</i>"
		case "code":
			return "<code>" + body + "</code>"
		}
	case whatsApp:
		switch kind {
		case "bold":
			return "*" + body + "*"
		case "italic":
			return "_" + body + "_"
		case "code":
			return "`" + body + "`"
		}
	}
	return body
}

func link(target format, label, href string) string {
	switch target {
	case telegram:
		return `<a href="` + html.EscapeString(href) + `">` + label + `</a>`
	case whatsApp, plain:
		if label == "" || label == href {
			return href
		}
		return label + ": " + href
	default:
		return label
	}
}

func safeURL(raw string) bool {
	// Apart from being a sensible outgoing-link policy, the cap guarantees a
	// single Telegram <a> opening tag never exceeds its message limit.
	if len(raw) == 0 || len(raw) > 1800 || strings.ContainsAny(raw, "\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// TelegramChunks splits rendered Telegram HTML without ever cutting a tag or
// an entity. Open entities are closed at the end of a chunk and reopened in
// the next one, so every request remains independently valid HTML.
func TelegramChunks(markdown string) []string {
	return splitTelegramHTML(Telegram(markdown), TelegramLimit)
}

type openTag struct{ open, close string }

func splitTelegramHTML(markup string, limit int) []string {
	if limit <= 0 {
		return []string{markup}
	}
	var out []string
	var b strings.Builder
	var open []openTag
	visible := false

	closingLen := func(tags []openTag) int {
		n := 0
		for _, tag := range tags {
			n += len(tag.close)
		}
		return n
	}
	startChunk := func() {
		for _, tag := range open {
			b.WriteString(tag.open)
		}
		visible = false
	}
	flush := func() {
		if !visible {
			return
		}
		for i := len(open) - 1; i >= 0; i-- {
			b.WriteString(open[i].close)
		}
		out = append(out, b.String())
		b.Reset()
		startChunk()
	}
	startChunk()

	for i := 0; i < len(markup); {
		if markup[i] == '<' {
			if end := strings.IndexByte(markup[i:], '>'); end >= 0 {
				token := markup[i : i+end+1]
				if tag, close, ok := htmlTag(token); ok {
					future := open
					if close {
						future = future[:len(future)-1]
					} else {
						future = append(future, tag)
					}
					if visible && b.Len()+len(token)+closingLen(future) > limit {
						flush()
					}
					b.WriteString(token)
					if close {
						open = open[:len(open)-1]
					} else {
						open = append(open, tag)
					}
					i += len(token)
					continue
				}
			}
		}
		// Escaped entities (&amp; etc.) are indivisible just like HTML tags.
		unit := ""
		if markup[i] == '&' {
			if end := strings.IndexByte(markup[i:], ';'); end > 0 && end <= 12 {
				unit = markup[i : i+end+1]
			}
		}
		if unit == "" {
			_, n := utf8.DecodeRuneInString(markup[i:])
			if n == 0 {
				break
			}
			unit = markup[i : i+n]
		}
		if visible && b.Len()+len(unit)+closingLen(open) > limit {
			flush()
		}
		b.WriteString(unit)
		visible = true
		i += len(unit)
	}
	if visible {
		for i := len(open) - 1; i >= 0; i-- {
			b.WriteString(open[i].close)
		}
		out = append(out, b.String())
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func htmlTag(token string) (openTag, bool, bool) {
	switch {
	case token == "<b>":
		return openTag{"<b>", "</b>"}, false, true
	case token == "<i>":
		return openTag{"<i>", "</i>"}, false, true
	case token == "<code>":
		return openTag{"<code>", "</code>"}, false, true
	case strings.HasPrefix(token, `<a href="`) && strings.HasSuffix(token, `">`):
		return openTag{token, "</a>"}, false, true
	case token == "</b>" || token == "</i>" || token == "</code>" || token == "</a>":
		return openTag{}, true, true
	default:
		return openTag{}, false, false
	}
}
