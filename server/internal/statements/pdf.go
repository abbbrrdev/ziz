package statements

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

const maxPDFBytes = 20 << 20

var (
	// ErrNoText means this is probably a scanned or unsupported PDF. It is
	// separate so the app can answer honestly instead of guessing from pixels.
	ErrNoText         = errors.New("в PDF не найден извлекаемый текст")
	ErrNoTransactions = errors.New("в PDF не найдены строки списаний")
	dateInLine        = regexp.MustCompile(`(?:\b(\d{2})[./-](\d{2})[./-](\d{4})\b|\b(\d{4})-(\d{2})-(\d{2})\b)`)
	amountInLine      = regexp.MustCompile(`[-+]?\s*(?:\d{1,3}(?:[ \x{00A0}]\d{3})+(?:[,.]\d{1,2})?|\d+(?:[,.]\d{1,2})?)\s*(?:₸|KZT|тенге)?`)
)

// ParsePDF reads a text-based PDF without writing it to disk. It supports
// literal strings in normal and Flate-compressed content streams, which are
// the two forms used by the synthetic bank-statement fixtures and many exports.
func ParsePDF(pdf []byte, now time.Time) (Analysis, error) {
	text, err := ExtractText(pdf)
	if err != nil {
		return Analysis{}, err
	}
	txs, err := TransactionsFromText(text)
	if err != nil {
		return Analysis{}, err
	}
	return Analyze(txs, now), nil
}

// ParseFile is for adapters that were given a temporary file. It always
// removes that file, including on a parse error. Telegram uses ParsePDF and
// is stricter still: its upload never reaches disk.
func ParseFile(path string, now time.Time) (Analysis, error) {
	defer os.Remove(path)
	pdf, err := os.ReadFile(path)
	if err != nil {
		return Analysis{}, err
	}
	return ParsePDF(pdf, now)
}

// ExtractText extracts PDF text-show operands. It is intentionally narrow:
// OCR and encoded font maps are not guessed at, because a wrong financial
// result is worse than asking for a selectable-text export.
func ExtractText(pdf []byte) (string, error) {
	if len(pdf) > maxPDFBytes {
		return "", fmt.Errorf("PDF больше %d МБ", maxPDFBytes>>20)
	}
	if !bytes.HasPrefix(bytes.TrimSpace(pdf), []byte("%PDF-")) {
		return "", errors.New("это не PDF")
	}
	var parts []string
	remaining := pdf
	for {
		at := bytes.Index(remaining, []byte("stream"))
		if at < 0 {
			break
		}
		headerStart := max(0, at-300)
		header := remaining[headerStart:at]
		start := at + len("stream")
		if start < len(remaining) && remaining[start] == '\r' {
			start++
		}
		if start < len(remaining) && remaining[start] == '\n' {
			start++
		}
		endRel := bytes.Index(remaining[start:], []byte("endstream"))
		if endRel < 0 {
			break
		}
		stream := remaining[start : start+endRel]
		if bytes.Contains(header, []byte("/FlateDecode")) {
			decoded, err := inflate(stream)
			if err != nil {
				remaining = remaining[start+endRel+len("endstream"):]
				continue
			}
			stream = decoded
		}
		parts = append(parts, textOperators(stream)...)
		remaining = remaining[start+endRel+len("endstream"):]
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if printableCount(text) < 8 {
		return "", ErrNoText
	}
	return text, nil
}

func inflate(in []byte) ([]byte, error) {
	zr, err := zlib.NewReader(bytes.NewReader(in))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, maxPDFBytes))
}

func textOperators(stream []byte) []string {
	var out []string
	for i := 0; i < len(stream); {
		switch stream[i] {
		case '(':
			raw, end, ok := pdfString(stream, i)
			if !ok {
				i++
				continue
			}
			j := skipSpace(stream, end)
			if hasOperator(stream, j, "Tj") {
				out = append(out, decodePDFString(raw))
			}
			i = end
		case '[':
			end := pdfArrayEnd(stream, i)
			if end < 0 {
				i++
				continue
			}
			j := skipSpace(stream, end)
			if hasOperator(stream, j, "TJ") {
				var stringsInArray []string
				for p := i + 1; p < end; p++ {
					if stream[p] != '(' {
						continue
					}
					raw, after, ok := pdfString(stream, p)
					if !ok {
						break
					}
					stringsInArray = append(stringsInArray, decodePDFString(raw))
					p = after - 1
				}
				if joined := strings.TrimSpace(strings.Join(stringsInArray, "")); joined != "" {
					out = append(out, joined)
				}
			}
			i = end
		default:
			i++
		}
	}
	return out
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

// TransactionsFromText recognises the common "date — merchant — amount"
// layout and a semicolon/pipe-separated export. Credits and refunds are
// ignored; the returned slice has debits only.
func TransactionsFromText(text string) ([]Transaction, error) {
	var out []Transaction
	for _, raw := range strings.Split(text, "\n") {
		line := strings.Join(strings.Fields(raw), " ")
		match := dateInLine.FindStringSubmatchIndex(line)
		if match == nil {
			continue
		}
		date, err := parseDateMatch(line, match)
		if err != nil {
			continue
		}
		rest := line[match[1]:]
		amount, amountStart, ok := parseLineAmount(rest)
		if !ok || isCredit(line) {
			continue
		}
		merchant := cleanMerchant(rest[:amountStart])
		if merchant == "" {
			merchant = cleanMerchant(rest[amountStart:])
		}
		merchant = strings.TrimSpace(strings.NewReplacer("|", " ", ";", " ", "списание", "", "расход", "", "debit", "", "payment", "").Replace(merchant))
		if merchant == "" || printableCount(merchant) < 2 {
			continue
		}
		out = append(out, Transaction{Date: date, Merchant: merchant, Amount: amount, Currency: currencyFrom(line)})
	}
	if len(out) == 0 {
		return nil, ErrNoTransactions
	}
	return out, nil
}

func parseDateMatch(line string, match []int) (time.Time, error) {
	if match[2] >= 0 { // dd.mm.yyyy
		return time.Parse("02.01.2006", strings.ReplaceAll(line[match[2]:match[7]], "/", "."))
	}
	return time.Parse(time.DateOnly, line[match[8]:match[13]])
}

func parseLineAmount(s string) (float64, int, bool) {
	matches := amountInLine.FindAllStringIndex(s, -1)
	for _, match := range matches {
		raw := s[match[0]:match[1]]
		if !strings.ContainsAny(raw, "-+,.₸") && !strings.Contains(strings.ToUpper(raw), "KZT") && !strings.Contains(strings.ToLower(raw), "тенге") {
			continue
		}
		amount, err := parseAmount(raw)
		if err == nil && amount > 0 {
			return amount, match[0], true
		}
	}
	return 0, 0, false
}

func parseAmount(raw string) (float64, error) {
	s := strings.NewReplacer("₸", "", "KZT", "", "kzt", "", "тенге", "", " ", "", "\u00a0", "").Replace(raw)
	s = strings.TrimSpace(s)
	negative := strings.HasPrefix(s, "-")
	s = strings.TrimLeft(s, "+-")
	comma, dot := strings.LastIndex(s, ","), strings.LastIndex(s, ".")
	if comma >= 0 && dot >= 0 {
		if comma > dot {
			s = strings.ReplaceAll(s, ".", "")
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if comma >= 0 {
		if len(s)-comma <= 3 {
			s = strings.ReplaceAll(s, ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if dot >= 0 && len(s)-dot > 3 {
		s = strings.ReplaceAll(s, ".", "")
	}
	amount, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, err
	}
	if negative {
		return amount, nil
	}
	return amount, nil
}

func isCredit(line string) bool {
	lower := strings.ToLower(line)
	return containsAny(lower, "пополнение", "зачисление", "возврат", "income", "credit", "refund") && !strings.Contains(lower, "debit")
}

func currencyFrom(line string) string {
	if strings.Contains(line, "$") {
		return "USD"
	}
	if strings.Contains(line, "€") {
		return "EUR"
	}
	return "KZT"
}
