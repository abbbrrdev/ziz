package docgen

import (
	"bytes"
	"fmt"
)

// run is one formatted span of text inside a paragraph.
type run struct {
	text   string
	sizePt int
	bold   bool
	italic bool
	color  string // hex, no "#"; empty keeps the shape's inherited color
}

func paragraphXML(align string, bullet bool, runs ...run) string {
	var b bytes.Buffer
	b.WriteString(`<a:p><a:pPr`)
	if align != "" {
		fmt.Fprintf(&b, ` algn="%s"`, align)
	}
	b.WriteString(`>`)
	if bullet {
		b.WriteString(`<a:buFont typeface="Arial"/><a:buChar char="&#8226;"/>`)
	} else {
		b.WriteString(`<a:buNone/>`)
	}
	b.WriteString(`</a:pPr>`)
	for _, r := range runs {
		fmt.Fprintf(&b, `<a:r><a:rPr lang="ru-RU" sz="%d" b="%d" i="%d" dirty="0">`, r.sizePt*100, boolInt(r.bold), boolInt(r.italic))
		if r.color != "" {
			fmt.Fprintf(&b, `<a:solidFill><a:srgbClr val="%s"/></a:solidFill>`, r.color)
		}
		b.WriteString(`<a:latin typeface="Calibri"/></a:rPr>`)
		fmt.Fprintf(&b, `<a:t>%s</a:t></a:r>`, xmlEscape(r.text))
	}
	if len(runs) == 0 {
		b.WriteString(`<a:endParaRPr lang="ru-RU"/>`)
	}
	b.WriteString(`</a:p>`)
	return b.String()
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// textBox draws a shape with no border/fill, positioned absolutely (EMU).
// anchor is "t"/"ctr"/"b"; wrap controls a:bodyPr's wrap attribute.
func textBox(id int, x, y, w, h int64, anchor string, paragraphs ...string) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, `<p:sp><p:nvSpPr><p:cNvPr id="%d" name="TextBox%d"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr>`, id, id)
	fmt.Fprintf(&b, `<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:noFill/></p:spPr>`, x, y, w, h)
	fmt.Fprintf(&b, `<p:txBody><a:bodyPr wrap="square" anchor="%s"><a:normAutofit/></a:bodyPr><a:lstStyle/>`, anchor)
	for _, p := range paragraphs {
		b.WriteString(p)
	}
	b.WriteString(`</p:txBody></p:sp>`)
	return b.String()
}

// filledRect draws a solid-color rectangle shape (accent bars, the closing
// slide's full-bleed background) with no text.
func filledRect(id int, x, y, w, h int64, fillHex string) string {
	return fmt.Sprintf(`<p:sp><p:nvSpPr><p:cNvPr id="%d" name="Rect%d"/><p:cNvSpPr/><p:nvPr/></p:nvSpPr>`+
		`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom><a:solidFill><a:srgbClr val="%s"/></a:solidFill>`+
		`<a:ln><a:noFill/></a:ln></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p/></p:txBody></p:sp>`,
		id, id, x, y, w, h, fillHex)
}

// picture embeds an already-uploaded photo by its media relationship id.
func picture(id int, relID string, x, y, w, h int64) string {
	return fmt.Sprintf(`<p:pic><p:nvPicPr><p:cNvPr id="%d" name="Picture%d"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr>`+
		`<p:blipFill><a:blip r:embed="%s"/><a:stretch><a:fillRect/></a:stretch></p:blipFill>`+
		`<p:spPr><a:xfrm><a:off x="%d" y="%d"/><a:ext cx="%d" cy="%d"/></a:xfrm>`+
		`<a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`,
		id, id, relID, x, y, w, h)
}

// fitImage scales imgW×imgH to fit inside the bx,by,bw,bh box (EMU),
// preserving aspect ratio and centering the result within the box.
func fitImage(imgW, imgH int, bx, by, bw, bh int64) (x, y, w, h int64) {
	if imgW <= 0 || imgH <= 0 {
		return bx, by, bw, bh
	}
	scale := min(float64(bw)/float64(imgW), float64(bh)/float64(imgH))
	w = int64(float64(imgW) * scale)
	h = int64(float64(imgH) * scale)
	x = bx + (bw-w)/2
	y = by + (bh-h)/2
	return
}

// topAccentBar is the one recurring visual touch shared by every layout
// except "closing" (which is a full accent-color background instead).
func topAccentBar(id int) string {
	return filledRect(id, 0, 0, pptxSlideWidth, 65000, pptxAccent)
}

// bulletFontSize auto-shrinks text to keep up to MaxBulletsPerSlide items
// readable on one slide without manual intervention.
func bulletFontSize(items []string) int {
	total := 0
	for _, s := range items {
		total += len([]rune(s))
	}
	switch {
	case len(items) <= 3 && total <= 150:
		return 24
	case len(items) <= 5 && total <= 320:
		return 20
	default:
		return 18
	}
}
