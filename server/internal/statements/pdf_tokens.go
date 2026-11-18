package statements

import (
	"bytes"
	"encoding/hex"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Low-level PDF content-stream tokenizing helpers used by textOperators
// (pdf.go) — split into their own file to keep pdf.go under the repo's
// 500-line non-test-file limit (internal/lint).

func isAlpha(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

// mergeCharByCharRuns collapses consecutive short decoded pieces into one
// line, trimming pure-whitespace runs away — задача 46: a tagged PDF's
// BDC/EMC spans already group a paragraph's glyphs correctly (see
// textOperators), but its UNTAGGED runs (a live test found this on
// signature-line names) draw one character per Tj call with no other
// grouping signal at all. A single short line on its own (not part of a
// run — a table's "№" or "1" cell, say) is left exactly as it was: it
// only merges with a *neighboring* short line, never with a long one.
func mergeCharByCharRuns(parts []string) []string {
	const shortRuneLimit = 3
	var out []string
	var buf strings.Builder
	flush := func() {
		if s := strings.TrimSpace(buf.String()); s != "" {
			out = append(out, s)
		}
		buf.Reset()
	}
	for _, p := range parts {
		if len([]rune(p)) <= shortRuneLimit {
			buf.WriteString(p)
			continue
		}
		flush()
		out = append(out, p)
	}
	flush()
	return out
}

// pdfHexString reads a "<48656C6C6F>" hex string starting at '<' (already
// known not to be "<<") — whitespace inside is ignored, an odd digit count
// is padded with a trailing 0, per the PDF string spec.
func pdfHexString(in []byte, start int) ([]byte, int, bool) {
	rel := bytes.IndexByte(in[start+1:], '>')
	if rel < 0 {
		return nil, start + 1, false
	}
	end := start + 1 + rel
	digits := make([]byte, 0, end-start-1)
	for _, c := range in[start+1 : end] {
		if isHexDigit(c) {
			digits = append(digits, c)
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	raw := make([]byte, len(digits)/2)
	if _, err := hex.Decode(raw, digits); err != nil {
		return nil, end + 1, false
	}
	return raw, end + 1, true
}

func isHexDigit(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// pdfName reads a "/Name" token starting at a '/' and returns the name
// (without the slash) and the index just past it.
func pdfName(in []byte, start int) (string, int) {
	i := start + 1
	for i < len(in) && !isPDFDelim(in[i]) {
		i++
	}
	return string(in[start+1 : i]), i
}

func isPDFDelim(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '\f', 0, '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	default:
		return false
	}
}

// skipNumberToken consumes a numeric operand (e.g. a font size before Tf)
// and returns the index just past it; equal to at if there wasn't one.
func skipNumberToken(in []byte, at int) int {
	i := at
	for i < len(in) {
		c := in[i]
		if (c >= '0' && c <= '9') || c == '.' || c == '-' || c == '+' {
			i++
			continue
		}
		break
	}
	return i
}

func pdfString(in []byte, start int) ([]byte, int, bool) {
	var out []byte
	depth := 0
	for i := start + 1; i < len(in); i++ {
		switch in[i] {
		case '\\':
			if i+1 >= len(in) {
				return nil, i, false
			}
			i++
			switch in[i] {
			case 'n':
				out = append(out, '\n')
			case 'r':
				out = append(out, '\r')
			case 't':
				out = append(out, '\t')
			case 'b':
				out = append(out, '\b')
			case 'f':
				out = append(out, '\f')
			case '\r':
				if i+1 < len(in) && in[i+1] == '\n' {
					i++
				}
			case '\n':
				// Line continuation has no byte in a PDF literal string.
			case '0', '1', '2', '3', '4', '5', '6', '7':
				end := i + 1
				for end < len(in) && end < i+3 && in[end] >= '0' && in[end] <= '7' {
					end++
				}
				v, _ := strconv.ParseUint(string(in[i:end]), 8, 8)
				out = append(out, byte(v))
				i = end - 1
			default:
				out = append(out, in[i])
			}
		case '(':
			depth++
			out = append(out, in[i])
		case ')':
			if depth == 0 {
				return out, i + 1, true
			}
			depth--
			out = append(out, in[i])
		default:
			out = append(out, in[i])
		}
	}
	return nil, len(in), false
}

func pdfArrayEnd(in []byte, start int) int {
	for i := start + 1; i < len(in); i++ {
		switch in[i] {
		case '(':
			_, end, ok := pdfString(in, i)
			if !ok {
				return -1
			}
			i = end - 1
		case ']':
			return i + 1
		}
	}
	return -1
}

func skipSpace(in []byte, at int) int {
	for at < len(in) && (in[at] == ' ' || in[at] == '\t' || in[at] == '\r' || in[at] == '\n') {
		at++
	}
	return at
}

func hasOperator(in []byte, at int, operator string) bool {
	if at+len(operator) > len(in) || string(in[at:at+len(operator)]) != operator {
		return false
	}
	end := at + len(operator)
	return end == len(in) || in[end] == ' ' || in[end] == '\t' || in[end] == '\r' || in[end] == '\n'
}

func decodePDFString(in []byte) string {
	if len(in) >= 2 && in[0] == 0xfe && in[1] == 0xff {
		units := make([]uint16, 0, (len(in)-2)/2)
		for i := 2; i+1 < len(in); i += 2 {
			units = append(units, uint16(in[i])<<8|uint16(in[i+1]))
		}
		return string(utf16.Decode(units))
	}
	if utf8.Valid(in) {
		return string(in)
	}
	return ""
}

func printableCount(s string) int {
	n := 0
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= 'А' && r <= 'я') {
			n++
		}
	}
	return n
}
