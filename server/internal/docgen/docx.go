package docgen

import (
	"bytes"
	"fmt"
	"strconv"
)

// A4 in twips (1/1440 inch) and ГОСТ-ish margins (left wider for binding).
const (
	docxPageWidth    = 11906
	docxPageHeight   = 16838
	docxMarginTop    = 1134
	docxMarginRight  = 850
	docxMarginBottom = 1134
	docxMarginLeft   = 1701
)

// RenderDocx turns a validated DocxSpec into real .docx bytes: Calibri body
// text, Heading1-3/bullet/numbered/checklist/table blocks, page numbers in
// the footer and ГОСТ-style margins. Call Validate first; RenderDocx
// re-validates defensively but its errors are not as specific.
func RenderDocx(spec DocxSpec, title string) ([]byte, error) {
	if err := validateDocx(spec); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	for i, b := range spec.Blocks {
		if err := writeDocxBlock(&body, b); err != nil {
			return nil, fmt.Errorf("блок %d: %w", i+1, err)
		}
	}
	fmt.Fprintf(&body, `<w:sectPr><w:footerReference w:type="default" r:id="rId5"/>`+
		`<w:pgSz w:w="%d" w:h="%d"/><w:pgMar w:top="%d" w:right="%d" w:bottom="%d" w:left="%d" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr>`,
		docxPageWidth, docxPageHeight, docxMarginTop, docxMarginRight, docxMarginBottom, docxMarginLeft)

	var doc bytes.Buffer
	doc.WriteString(xmlHeader)
	fmt.Fprintf(&doc, `<w:document xmlns:w="%s" xmlns:r="%s"><w:body>`, nsW, nsR)
	doc.Write(body.Bytes())
	doc.WriteString(`</w:body></w:document>`)

	files := map[string][]byte{
		"[Content_Types].xml":          docxContentTypes(),
		"_rels/.rels":                  docxDotRels(),
		"docProps/core.xml":            docPropsCoreXML(title),
		"docProps/app.xml":             docPropsAppXML("Ziz"),
		"word/document.xml":            doc.Bytes(),
		"word/_rels/document.xml.rels": docxDocumentRels(),
		"word/styles.xml":              docxStylesXML,
		"word/numbering.xml":           docxNumberingXML,
		"word/fontTable.xml":           docxFontTableXML,
		"word/settings.xml":            docxSettingsXML,
		"word/footer1.xml":             docxFooterXML,
	}
	order := []string{
		"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml",
		"word/document.xml", "word/_rels/document.xml.rels", "word/styles.xml",
		"word/numbering.xml", "word/fontTable.xml", "word/settings.xml", "word/footer1.xml",
	}
	data, err := buildZip(order, files)
	if err != nil {
		return nil, fmt.Errorf("собрать docx: %w", err)
	}
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("файл получился больше 10 МБ (%d МБ) — сократи текст", len(data)>>20)
	}
	return data, nil
}

// jcXML returns a <w:jc> paragraph-alignment element for align ("center" or
// "right"), or "" for anything else (left is Word's default — no tag needed).
func jcXML(align string) string {
	switch align {
	case "center", "right":
		return `<w:jc w:val="` + align + `"/>`
	default:
		return ""
	}
}

func writeDocxBlock(w *bytes.Buffer, b Block) error {
	switch b.Type {
	case BlockHeading:
		fmt.Fprintf(w, `<w:p><w:pPr><w:pStyle w:val="Heading%d"/>%s</w:pPr><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`,
			b.Level, jcXML(b.Align), xmlEscape(b.Text))
	case BlockParagraph:
		if b.TabRight != "" {
			fmt.Fprintf(w, `<w:p><w:pPr><w:tabs><w:tab w:val="right" w:pos="%d"/></w:tabs></w:pPr>`+
				`<w:r><w:t xml:space="preserve">%s</w:t></w:r><w:r><w:tab/><w:t xml:space="preserve">%s</w:t></w:r></w:p>`,
				docxPageWidth-docxMarginLeft-docxMarginRight, xmlEscape(b.Text), xmlEscape(b.TabRight))
			break
		}
		if pPr := jcXML(b.Align); pPr != "" {
			fmt.Fprintf(w, `<w:p><w:pPr>%s</w:pPr><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, pPr, xmlEscape(b.Text))
			break
		}
		fmt.Fprintf(w, `<w:p><w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEscape(b.Text))
	case BlockBullets:
		for _, item := range b.Items {
			fmt.Fprintf(w, `<w:p><w:pPr><w:pStyle w:val="ListParagraph"/><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>`+
				`<w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEscape(item))
		}
	case BlockNumbered:
		for _, item := range b.Items {
			fmt.Fprintf(w, `<w:p><w:pPr><w:pStyle w:val="ListParagraph"/><w:numPr><w:ilvl w:val="0"/><w:numId w:val="2"/></w:numPr></w:pPr>`+
				`<w:r><w:t xml:space="preserve">%s</w:t></w:r></w:p>`, xmlEscape(item))
		}
	case BlockChecklist:
		for i, item := range b.Items {
			mark := "☐" // ☐
			if i < len(b.Checked) && b.Checked[i] {
				mark = "☑" // ☑
			}
			fmt.Fprintf(w, `<w:p><w:pPr><w:pStyle w:val="ListParagraph"/></w:pPr>`+
				`<w:r><w:t xml:space="preserve">%s  %s</w:t></w:r></w:p>`, mark, xmlEscape(item))
		}
	case BlockTable:
		writeDocxTable(w, *b.Table)
	case BlockPageBreak:
		w.WriteString(`<w:p><w:r><w:br w:type="page"/></w:r></w:p>`)
	default:
		return fmt.Errorf("неизвестный тип блока %q", b.Type)
	}
	return nil
}

func writeDocxTable(w *bytes.Buffer, t Table) {
	cols := len(t.Header)
	avail := docxPageWidth - docxMarginLeft - docxMarginRight
	colWidth := avail / cols
	w.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="` + strconv.Itoa(avail) + `" w:type="dxa"/>` +
		`<w:tblBorders>` +
		`<w:top w:val="single" w:sz="4" w:color="D9D9D9"/><w:left w:val="single" w:sz="4" w:color="D9D9D9"/>` +
		`<w:bottom w:val="single" w:sz="4" w:color="D9D9D9"/><w:right w:val="single" w:sz="4" w:color="D9D9D9"/>` +
		`<w:insideH w:val="single" w:sz="4" w:color="D9D9D9"/><w:insideV w:val="single" w:sz="4" w:color="D9D9D9"/>` +
		`</w:tblBorders></w:tblPr><w:tblGrid>`)
	for c := 0; c < cols; c++ {
		w.WriteString(`<w:gridCol w:w="` + strconv.Itoa(colWidth) + `"/>`)
	}
	w.WriteString(`</w:tblGrid>`)

	writeDocxTableRow(w, t.Header, colWidth, true)
	for _, row := range t.Rows {
		writeDocxTableRow(w, row, colWidth, false)
	}
	w.WriteString(`</w:tbl><w:p/>`) // a trailing empty paragraph: Word requires content after a table
}

func writeDocxTableRow(w *bytes.Buffer, cells []string, colWidth int, header bool) {
	w.WriteString(`<w:tr>`)
	for _, cell := range cells {
		w.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + strconv.Itoa(colWidth) + `" w:type="dxa"/>`)
		if header {
			w.WriteString(`<w:shd w:val="clear" w:fill="` + docxAccent + `"/>`)
		}
		w.WriteString(`</w:tcPr><w:p>`)
		if header {
			w.WriteString(`<w:r><w:rPr><w:b/><w:color w:val="FFFFFF"/></w:rPr><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
		} else {
			w.WriteString(`<w:r><w:t xml:space="preserve">` + xmlEscape(cell) + `</w:t></w:r>`)
		}
		w.WriteString(`</w:p></w:tc>`)
	}
	w.WriteString(`</w:tr>`)
}
