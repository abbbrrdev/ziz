package docgen

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
)

// This file is задача 46 п.5's .docx fallback: when the template itself is
// a .docx, clone its own paragraph/run formatting instead of writing plain
// text — only the text changes, the template's own look (fonts, bold,
// alignment, spacing) carries over. Each new paragraph reuses the
// corresponding template paragraph's formatting by position; a template
// shorter than the new text reuses its last paragraph's formatting for the
// rest. This is a best-effort clone (it doesn't understand runs split
// mid-sentence, tables, or multi-section documents) — good enough to
// resemble the template, not a full OOXML style engine.

var (
	docxParagraphRe      = regexp.MustCompile(`(?s)<w:p\b[^>]*/>|<w:p\b[^>]*>.*?</w:p>`)
	docxPPrRe            = regexp.MustCompile(`(?s)<w:pPr>.*?</w:pPr>`)
	docxRPrRe            = regexp.MustCompile(`(?s)<w:rPr>.*?</w:rPr>`)
	docxTrailingSectPrRe = regexp.MustCompile(`(?s)(<w:sectPr\b.*?</w:sectPr>)\s*$`)
)

// DocxParagraphStyle is one template paragraph's reusable formatting: its
// own <w:pPr> (alignment, spacing, style) and its first run's <w:rPr>
// (font, bold, size) — captured verbatim so CloneDocxStyle can replay them.
type DocxParagraphStyle struct {
	pPr string
	rPr string
}

// ExtractDocxParagraphStyles reads a .docx's own paragraph formatting, in
// document order, for CloneDocxStyle to reuse against new text.
func ExtractDocxParagraphStyles(docxBytes []byte) ([]DocxParagraphStyle, error) {
	doc, err := readDocxPart(docxBytes, "word/document.xml")
	if err != nil {
		return nil, err
	}
	paras := docxParagraphRe.FindAllString(string(doc), -1)
	styles := make([]DocxParagraphStyle, len(paras))
	for i, p := range paras {
		styles[i] = DocxParagraphStyle{pPr: docxPPrRe.FindString(p), rPr: docxRPrRe.FindString(p)}
	}
	return styles, nil
}

// CloneDocxStyle rebuilds templateBytes with a new word/document.xml: one
// paragraph per texts[i], formatted like styles[i] (clamped to the last
// style once texts is longer than styles) — everything else in the
// package (styles.xml, fonts, numbering, page setup) is the template's own,
// copied through unchanged.
func CloneDocxStyle(templateBytes []byte, styles []DocxParagraphStyle, texts []string) ([]byte, error) {
	if len(texts) == 0 {
		return nil, errors.New("docx-клон: пустой документ")
	}
	docXML, err := readDocxPart(templateBytes, "word/document.xml")
	if err != nil {
		return nil, err
	}
	var body bytes.Buffer
	for i, text := range texts {
		var st DocxParagraphStyle
		if len(styles) > 0 {
			idx := i
			if idx >= len(styles) {
				idx = len(styles) - 1
			}
			st = styles[idx]
		}
		body.WriteString("<w:p>")
		body.WriteString(st.pPr)
		body.WriteString("<w:r>")
		body.WriteString(st.rPr)
		body.WriteString(`<w:t xml:space="preserve">`)
		body.WriteString(xmlEscape(text))
		body.WriteString("</w:t></w:r></w:p>")
	}
	newDocXML, err := replaceDocxBody(docXML, body.String())
	if err != nil {
		return nil, err
	}
	return rezipDocxReplacing(templateBytes, "word/document.xml", newDocXML)
}

// replaceDocxBody swaps everything between <w:body> and the final
// (document-level) <w:sectPr>/</w:body> for newParagraphsXML, keeping the
// original <w:document>/<w:body> wrapper (and its own namespace
// declarations) and the trailing section properties — page size, margins —
// exactly as the template had them.
func replaceDocxBody(original []byte, newParagraphsXML string) ([]byte, error) {
	s := string(original)
	bodyOpen := bytes.Index(original, []byte("<w:body"))
	if bodyOpen < 0 {
		return nil, errors.New("docx-клон: в образце нет <w:body>")
	}
	bodyOpenEnd := bytes.IndexByte(original[bodyOpen:], '>')
	if bodyOpenEnd < 0 {
		return nil, errors.New("docx-клон: битый <w:body>")
	}
	bodyOpenEnd += bodyOpen + 1
	bodyClose := bytes.LastIndex(original, []byte("</w:body>"))
	if bodyClose < 0 || bodyClose < bodyOpenEnd {
		return nil, errors.New("docx-клон: в образце нет </w:body>")
	}
	sectPr := ""
	if m := docxTrailingSectPrRe.FindStringSubmatch(s[bodyOpenEnd:bodyClose]); m != nil {
		sectPr = m[1]
	}
	var out bytes.Buffer
	out.Write(original[:bodyOpenEnd])
	out.WriteString(newParagraphsXML)
	out.WriteString(sectPr)
	out.Write(original[bodyClose:])
	return out.Bytes(), nil
}

func readDocxPart(docxBytes []byte, part string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(docxBytes), int64(len(docxBytes)))
	if err != nil {
		return nil, fmt.Errorf("docx: открыть: %w", err)
	}
	for _, f := range zr.File {
		if f.Name == part {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			return io.ReadAll(r)
		}
	}
	return nil, fmt.Errorf("docx: часть %q не найдена", part)
}

// rezipDocxReplacing copies every part of templateBytes' zip unchanged
// except replacePart, which gets replacement instead.
func rezipDocxReplacing(templateBytes []byte, replacePart string, replacement []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(templateBytes), int64(len(templateBytes)))
	if err != nil {
		return nil, fmt.Errorf("docx-клон: открыть образец: %w", err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: f.Name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if f.Name == replacePart {
			if _, err := w.Write(replacement); err != nil {
				return nil, err
			}
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		if _, err := io.Copy(w, r); err != nil {
			r.Close()
			return nil, err
		}
		r.Close()
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxFileBytes {
		return nil, fmt.Errorf("docx-клон: файл получился больше лимита")
	}
	return buf.Bytes(), nil
}
