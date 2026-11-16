package docgen

import "strings"

// Shared geometry: side margins and the area below the thin top accent bar
// that every non-"closing" layout reserves for a title.
const (
	pptxMarginX  = 685800
	pptxBodyTop  = 1371600
	pptxBodyFull = pptxSlideHeight - pptxBodyTop - 400000
)

func pptxContentWidth() int64 { return pptxSlideWidth - 2*pptxMarginX }

// buildSlideShapes renders one slide's shape tree. relID/dims are only
// meaningful for layout=image (the relationship id docx.go assigned to the
// embedded photo and its pixel size, used to fit it into the frame).
func buildSlideShapes(sl Slide, relID string, imgW, imgH int) string {
	switch sl.Layout {
	case LayoutTitle:
		return layoutTitle(sl)
	case LayoutBullets:
		return layoutBullets(sl)
	case LayoutTwoColumns:
		return layoutTwoColumns(sl)
	case LayoutBigNumber:
		return layoutBigNumber(sl)
	case LayoutImage:
		return layoutImage(sl, relID, imgW, imgH)
	case LayoutQuote:
		return layoutQuote(sl)
	case LayoutClosing:
		return layoutClosing(sl)
	default:
		return ""
	}
}

func slideTitleBox(id int, title string) string {
	p := paragraphXML("l", false, run{text: title, sizePt: 30, bold: true, color: pptxDarkText})
	return textBox(id, pptxMarginX, 400000, pptxContentWidth(), 800000, "t", p)
}

func layoutTitle(sl Slide) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	titleP := paragraphXML("ctr", false, run{text: sl.Title, sizePt: 44, bold: true, color: pptxDarkText})
	b.WriteString(textBox(3, pptxMarginX, 2514600, pptxContentWidth(), 1200000, "ctr", titleP))
	if sl.Subtitle != "" {
		subP := paragraphXML("ctr", false, run{text: sl.Subtitle, sizePt: 22, color: pptxGrayText})
		b.WriteString(textBox(4, pptxMarginX, 3886200, pptxContentWidth(), 800000, "ctr", subP))
	}
	return b.String()
}

func layoutBullets(sl Slide) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	b.WriteString(slideTitleBox(3, sl.Title))
	size := bulletFontSize(sl.Bullets)
	paras := make([]string, 0, len(sl.Bullets))
	for _, item := range sl.Bullets {
		paras = append(paras, paragraphXML("l", true, run{text: item, sizePt: size, color: pptxDarkText}))
	}
	b.WriteString(textBox(4, pptxMarginX, pptxBodyTop, pptxContentWidth(), pptxBodyFull, "t", paras...))
	return b.String()
}

func layoutTwoColumns(sl Slide) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	b.WriteString(slideTitleBox(3, sl.Title))

	colGap := int64(228600)
	colWidth := (pptxContentWidth() - colGap) / 2
	size := bulletFontSize(append(append([]string{}, sl.Left...), sl.Right...))

	leftParas := columnParagraphs(sl.LeftTitle, sl.Left, size)
	rightParas := columnParagraphs(sl.RightTitle, sl.Right, size)
	b.WriteString(textBox(4, pptxMarginX, pptxBodyTop, colWidth, pptxBodyFull, "t", leftParas...))
	b.WriteString(textBox(5, pptxMarginX+colWidth+colGap, pptxBodyTop, colWidth, pptxBodyFull, "t", rightParas...))
	return b.String()
}

func columnParagraphs(header string, items []string, size int) []string {
	var paras []string
	if header != "" {
		paras = append(paras, paragraphXML("l", false, run{text: header, sizePt: size + 2, bold: true, color: pptxAccent}))
	}
	for _, item := range items {
		paras = append(paras, paragraphXML("l", true, run{text: item, sizePt: size, color: pptxDarkText}))
	}
	return paras
}

func layoutBigNumber(sl Slide) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	if sl.Title != "" {
		b.WriteString(slideTitleBox(3, sl.Title))
	}
	numP := paragraphXML("ctr", false, run{text: sl.Number, sizePt: 96, bold: true, color: pptxAccent})
	b.WriteString(textBox(4, pptxMarginX, 2200000, pptxContentWidth(), 1800000, "ctr", numP))
	if sl.Caption != "" {
		capP := paragraphXML("ctr", false, run{text: sl.Caption, sizePt: 22, color: pptxGrayText})
		b.WriteString(textBox(5, pptxMarginX, 4100000, pptxContentWidth(), 800000, "ctr", capP))
	}
	return b.String()
}

func layoutImage(sl Slide, relID string, imgW, imgH int) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	top := pptxBodyTop
	if sl.Title != "" {
		b.WriteString(slideTitleBox(3, sl.Title))
	}
	captionH := int64(0)
	if sl.Caption != "" {
		captionH = 600000
	}
	boxH := int64(pptxBodyFull) - captionH
	x, y, w, h := fitImage(imgW, imgH, pptxMarginX, int64(top), pptxContentWidth(), boxH)
	if relID != "" {
		b.WriteString(picture(4, relID, x, y, w, h))
	}
	if sl.Caption != "" {
		capP := paragraphXML("ctr", false, run{text: sl.Caption, sizePt: 18, italic: true, color: pptxGrayText})
		b.WriteString(textBox(5, pptxMarginX, int64(pptxSlideHeight)-700000, pptxContentWidth(), 500000, "ctr", capP))
	}
	return b.String()
}

func layoutQuote(sl Slide) string {
	var b strings.Builder
	b.WriteString(topAccentBar(2))
	quoteP := paragraphXML("ctr", false, run{text: "«" + sl.Quote + "»", sizePt: 30, italic: true, color: pptxDarkText})
	b.WriteString(textBox(3, 1200000, 2000000, pptxSlideWidth-2*1200000, 2200000, "ctr", quoteP))
	if sl.Author != "" {
		authorP := paragraphXML("r", false, run{text: "— " + sl.Author, sizePt: 20, color: pptxAccent})
		b.WriteString(textBox(4, 1200000, 4300000, pptxSlideWidth-2*1200000, 600000, "ctr", authorP))
	}
	return b.String()
}

func layoutClosing(sl Slide) string {
	var b strings.Builder
	b.WriteString(filledRect(2, 0, 0, pptxSlideWidth, pptxSlideHeight, pptxAccent))
	titleP := paragraphXML("ctr", false, run{text: sl.Title, sizePt: 44, bold: true, color: "FFFFFF"})
	b.WriteString(textBox(3, pptxMarginX, 2800000, pptxContentWidth(), 1200000, "ctr", titleP))
	if sl.Subtitle != "" {
		subP := paragraphXML("ctr", false, run{text: sl.Subtitle, sizePt: 22, color: "FFFFFF"})
		b.WriteString(textBox(4, pptxMarginX, 4000000, pptxContentWidth(), 800000, "ctr", subP))
	}
	return b.String()
}
