package web

import (
	"fmt"
	"html"
	"strings"
)

// renderMarkdown converts a minimal Markdown subset — headings (#..######),
// paragraphs, "- "/"* " bullet lists and GFM pipe tables — into HTML. It is
// deliberately not a general Markdown implementation: no inline emphasis,
// links or code spans. The only document it renders (docs/privacy.md,
// embedded as privacy.md) never uses them, and a bigger parser is not worth
// the risk of mis-rendering a legal document. Every text fragment is HTML-
// escaped, so the source can be edited freely without worrying about stray
// "<"/"&" breaking the page.
func renderMarkdown(src string) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	lines := strings.Split(src, "\n")
	var out strings.Builder
	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		switch {
		case trimmed == "":
			i++
		case isHeading(trimmed):
			renderHeading(trimmed, &out)
			i++
		case isBullet(trimmed):
			i = renderList(lines, i, &out)
		case isTableRow(trimmed) && i+1 < len(lines) && isTableSeparator(lines[i+1]):
			i = renderTable(lines, i, &out)
		default:
			i = renderParagraph(lines, i, &out)
		}
	}
	return out.String()
}

func isHeading(line string) bool {
	n := strings.IndexFunc(line, func(r rune) bool { return r != '#' })
	return n > 0 && n <= 6 && (n == len(line) || line[n] == ' ')
}

func renderHeading(line string, out *strings.Builder) {
	level := strings.IndexFunc(line, func(r rune) bool { return r != '#' })
	text := strings.TrimSpace(line[level:])
	fmt.Fprintf(out, "<h%d>%s</h%d>\n", level, html.EscapeString(text), level)
}

func isBullet(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ")
}

// renderList consumes every consecutive bullet line starting at i and
// returns the index of the first line after the list.
func renderList(lines []string, i int, out *strings.Builder) int {
	out.WriteString("<ul>\n")
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if !isBullet(trimmed) {
			break
		}
		fmt.Fprintf(out, "<li>%s</li>\n", html.EscapeString(strings.TrimSpace(trimmed[2:])))
		i++
	}
	out.WriteString("</ul>\n")
	return i
}

func isTableRow(line string) bool {
	return strings.HasPrefix(line, "|") && strings.Count(line, "|") >= 2
}

// isTableSeparator matches a GFM header-separator row, e.g. "| --- | --- |":
// once pipes, spaces, ":" and "-" are stripped, nothing but a dash should remain.
func isTableSeparator(line string) bool {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "|") {
		return false
	}
	stripped := strings.Map(func(r rune) rune {
		switch r {
		case '|', ' ', ':', '-':
			return -1
		default:
			return r
		}
	}, trimmed)
	return stripped == "" && strings.Contains(trimmed, "-")
}

func tableCells(line string) []string {
	trimmed := strings.TrimSpace(line)
	trimmed = strings.TrimPrefix(trimmed, "|")
	trimmed = strings.TrimSuffix(trimmed, "|")
	parts := strings.Split(trimmed, "|")
	cells := make([]string, len(parts))
	for i, p := range parts {
		cells[i] = strings.TrimSpace(p)
	}
	return cells
}

// renderTable consumes a header row, the separator row below it (i+1, already
// confirmed by the caller) and every consecutive data row, returning the
// index of the first line after the table. Tables sit inside a horizontally
// scrollable wrapper so a wide table stays readable on a phone instead of
// forcing the whole page to zoom out.
func renderTable(lines []string, i int, out *strings.Builder) int {
	out.WriteString(`<div class="table-wrap"><table><thead><tr>`)
	for _, cell := range tableCells(lines[i]) {
		fmt.Fprintf(out, "<th>%s</th>", html.EscapeString(cell))
	}
	out.WriteString("</tr></thead><tbody>\n")
	i += 2 // header + separator
	for i < len(lines) && isTableRow(strings.TrimSpace(lines[i])) {
		out.WriteString("<tr>")
		for _, cell := range tableCells(lines[i]) {
			fmt.Fprintf(out, "<td>%s</td>", html.EscapeString(cell))
		}
		out.WriteString("</tr>\n")
		i++
	}
	out.WriteString("</tbody></table></div>\n")
	return i
}

// renderParagraph joins every consecutive plain line starting at i (markdown's
// usual soft line break — a single newline inside a paragraph becomes a
// space) and returns the index of the first line after the paragraph.
func renderParagraph(lines []string, i int, out *strings.Builder) int {
	var parts []string
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || isHeading(trimmed) || isBullet(trimmed) || isTableRow(trimmed) {
			break
		}
		parts = append(parts, trimmed)
		i++
	}
	fmt.Fprintf(out, "<p>%s</p>\n", html.EscapeString(strings.Join(parts, " ")))
	return i
}
