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
	// fonts (задача 46 live test): real-world PDFs almost always embed
	// subset fonts under Identity-H encoding — every Tj/TJ string is 2-byte
	// CIDs, not character codes, and the only way back to text is each
	// font's own /ToUnicode CMap. Without this, decode either produces
	// control-character garbage or nothing at all. See pdf_cmap.go.
	fonts := buildFontCMaps(parseObjects(pdf))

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
		parts = append(parts, textOperators(stream, fonts)...)
		remaining = remaining[start+endRel+len("endstream"):]
	}
	parts = mergeCharByCharRuns(parts)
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

// textOperators walks one content stream's Tj/TJ operands. fonts (keyed
// by resource name, e.g. "F1") lets it decode Identity-H CID strings
// through the active font's ToUnicode table — tracked via the stream's own
// "/F1 12 Tf" operator — falling back to the plain-byte decode for a font
// with no CMap (or none at all, e.g. a synthetic test fixture).
//
// A tagged/accessible PDF (задача 46's real memo fixture) draws one
// character per Tj call, each in its own BT/ET block, with no other
// signal that a run of them forms one word or line — except the
// surrounding /P <</MCID n>>BDC … EMC marked-content span, which is
// exactly one paragraph/line's worth of glyphs. So: inside a BDC…EMC span,
// every decoded piece is concatenated directly into that span (reusing the
// font's own space-CID mappings for word breaks, already correct);
// outside one — the untagged, "whole words per Tj/TJ call" PDFs most
// other real documents and all of this package's synthetic test fixtures
// are — each call's result stays its own line, exactly as before.
func textOperators(stream []byte, fonts map[string]cmapTable) []string {
	var out []string
	var span *strings.Builder
	currentFont := ""
	decode := func(raw []byte) string {
		if cm, ok := fonts[currentFont]; ok {
			if s := decodeCIDBytes(raw, cm); s != "" {
				return s
			}
		}
		return decodePDFString(raw)
	}
	emit := func(s string) {
		if span != nil {
			span.WriteString(s)
			return
		}
		if s != "" {
			out = append(out, s)
		}
	}
	for i := 0; i < len(stream); {
		switch {
		case stream[i] == '/':
			name, end := pdfName(stream, i)
			j := skipSpace(stream, end)
			if numEnd := skipNumberToken(stream, j); numEnd > j {
				if k := skipSpace(stream, numEnd); hasOperator(stream, k, "Tf") {
					currentFont = name
					i = k + len("Tf")
					continue
				}
			}
			i = end
		case stream[i] == '(':
			raw, end, ok := pdfString(stream, i)
			if !ok {
				i++
				continue
			}
			j := skipSpace(stream, end)
			if hasOperator(stream, j, "Tj") {
				emit(decode(raw))
			}
			i = end
		case stream[i] == '<':
			// "<<" opens a dictionary (e.g. a BDC marked-content properties
			// dict) — never a hex string; skip it, its contents never matter
			// here. A single "<" is a hex string, the other Tj/TJ operand
			// form (one CID per character is common — see задача 46 live
			// test on a real memo PDF).
			if i+1 < len(stream) && stream[i+1] == '<' {
				if end := bytes.Index(stream[i:], []byte(">>")); end >= 0 {
					i += end + 2
				} else {
					i++
				}
				continue
			}
			raw, end, ok := pdfHexString(stream, i)
			if !ok {
				i++
				continue
			}
			j := skipSpace(stream, end)
			if hasOperator(stream, j, "Tj") {
				emit(decode(raw))
			}
			i = end
		case stream[i] == '[':
			end := pdfArrayEnd(stream, i)
			if end < 0 {
				i++
				continue
			}
			j := skipSpace(stream, end)
			if hasOperator(stream, j, "TJ") {
				var stringsInArray []string
				for p := i + 1; p < end; p++ {
					switch stream[p] {
					case '(':
						raw, after, ok := pdfString(stream, p)
						if !ok {
							p = end // bail out of the array, not the whole stream
							continue
						}
						stringsInArray = append(stringsInArray, decode(raw))
						p = after - 1
					case '<':
						raw, after, ok := pdfHexString(stream, p)
						if !ok {
							p = end
							continue
						}
						stringsInArray = append(stringsInArray, decode(raw))
						p = after - 1
					}
				}
				emit(strings.TrimSpace(strings.Join(stringsInArray, "")))
			}
			i = end
		case isAlpha(stream[i]):
			wordEnd := i
			for wordEnd < len(stream) && isAlpha(stream[wordEnd]) {
				wordEnd++
			}
			switch string(stream[i:wordEnd]) {
			case "BDC":
				span = &strings.Builder{}
			case "EMC":
				if span != nil {
					if s := strings.TrimSpace(span.String()); s != "" {
						out = append(out, s)
					}
					span = nil
				}
			}
			i = wordEnd
		default:
			i++
		}
	}
	if span != nil {
		if s := strings.TrimSpace(span.String()); s != "" { // an unclosed BDC — flush what we have
			out = append(out, s)
		}
	}
	return out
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
