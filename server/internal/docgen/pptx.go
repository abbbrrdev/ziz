package docgen

import (
	"bytes"
	"fmt"
	"image"
	_ "image/jpeg" // decode just the pixel dimensions of an embedded photo
	"strconv"
)

// RenderPptx turns a validated PptxSpec into real .pptx bytes: 16:9 slides,
// the seven fixed layouts, a single #1F5BFF accent and up to
// MaxBulletsPerSlide bullets with an auto-shrinking font. photos resolves
// every Slide.PhotoID an "image" layout references to already-normalized
// JPEG bytes (see docstore's pending-photo cache); RenderPptx itself knows
// nothing about chat uploads. Call Validate first; RenderPptx re-validates
// defensively but its errors are not as specific.
func RenderPptx(spec PptxSpec, photos map[string][]byte) ([]byte, error) {
	if err := validatePptx(spec); err != nil {
		return nil, err
	}

	files := map[string][]byte{
		// "[Content_Types].xml" is filled in below once the slide count is known.
		"_rels/.rels":                                  pptxDotRels(),
		"docProps/core.xml":                            docPropsCoreXML(""),
		"docProps/app.xml":                             docPropsAppXML("Ziz"),
		"ppt/presProps.xml":                            pptxPresPropsXML,
		"ppt/viewProps.xml":                            pptxViewPropsXML,
		"ppt/tableStyles.xml":                          pptxTableStylesXML,
		"ppt/slideMasters/slideMaster1.xml":            pptxSlideMasterXML,
		"ppt/slideMasters/_rels/slideMaster1.xml.rels": pptxSlideMasterRelsXML,
		"ppt/slideLayouts/slideLayout1.xml":            pptxSlideLayoutXML,
		"ppt/slideLayouts/_rels/slideLayout1.xml.rels": pptxSlideLayoutRelsXML,
		"ppt/theme/theme1.xml":                         pptxThemeXML,
	}
	order := []string{
		"[Content_Types].xml", "_rels/.rels", "docProps/core.xml", "docProps/app.xml",
		"ppt/presentation.xml", "ppt/_rels/presentation.xml.rels",
		"ppt/slideMasters/slideMaster1.xml", "ppt/slideMasters/_rels/slideMaster1.xml.rels",
		"ppt/slideLayouts/slideLayout1.xml", "ppt/slideLayouts/_rels/slideLayout1.xml.rels",
		"ppt/theme/theme1.xml", "ppt/presProps.xml", "ppt/viewProps.xml", "ppt/tableStyles.xml",
	}

	mediaByPhoto := map[string]string{} // photoID -> media file name, so the same photo reused across slides embeds once
	mediaOrdered := map[string]bool{}
	hasImages := false
	presRels := []relationship{{"rId1", relTypeSlideMaster, "slideMasters/slideMaster1.xml"}}
	sldIDs := make([]string, 0, len(spec.Slides))

	for i, sl := range spec.Slides {
		n := i + 1
		slidePart := fmt.Sprintf("ppt/slides/slide%d.xml", n)
		relsPart := fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", n)

		slideRels := []relationship{{"rId1", relTypeSlideLayout, "../slideLayouts/slideLayout1.xml"}}
		relID, imgW, imgH := "", 0, 0
		if sl.Layout == LayoutImage {
			mediaName, w, h, err := embedPhoto(files, mediaByPhoto, photos, sl.PhotoID, n)
			if err != nil {
				return nil, fmt.Errorf("слайд %d: %w", n, err)
			}
			hasImages = true
			relID = "rId2"
			slideRels = append(slideRels, relationship{relID, relTypeImage, "../media/" + mediaName})
			imgW, imgH = w, h
			if mediaPart := "ppt/media/" + mediaName; !mediaOrdered[mediaPart] {
				mediaOrdered[mediaPart] = true
				order = append(order, mediaPart)
			}
		}

		files[slidePart] = slideXML(buildSlideShapes(sl, relID, imgW, imgH))
		files[relsPart] = relsXML(slideRels)
		order = append(order, slidePart, relsPart)

		rID := fmt.Sprintf("rId%d", i+2)
		presRels = append(presRels, relationship{rID, relTypeSlide, fmt.Sprintf("slides/slide%d.xml", n)})
		sldIDs = append(sldIDs, fmt.Sprintf(`<p:sldId id="%d" r:id="%s"/>`, 256+i, rID))
	}

	files["[Content_Types].xml"] = pptxContentTypes(len(spec.Slides), hasImages)
	files["ppt/presentation.xml"] = presentationXML(sldIDs)
	files["ppt/_rels/presentation.xml.rels"] = relsXML(presRels)

	data, err := buildZip(order, files)
	if err != nil {
		return nil, fmt.Errorf("собрать pptx: %w", err)
	}
	if len(data) > MaxFileBytes {
		return nil, fmt.Errorf("файл получился больше 10 МБ (%d МБ) — используй меньше или мельче фото", len(data)>>20)
	}
	return data, nil
}

func embedPhoto(files map[string][]byte, mediaByPhoto map[string]string, photos map[string][]byte, photoID string, slideNum int) (name string, w, h int, err error) {
	if photoID == "" {
		return "", 0, 0, fmt.Errorf("нет photo_id")
	}
	raw, ok := photos[photoID]
	if !ok {
		return "", 0, 0, fmt.Errorf("фото %q не найдено (пришли фото ещё раз и выбери его id через doc_photos)", photoID)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", 0, 0, fmt.Errorf("не удалось прочитать фото %q: %w", photoID, err)
	}
	if existing, done := mediaByPhoto[photoID]; done {
		return existing, cfg.Width, cfg.Height, nil
	}
	name = "image" + strconv.Itoa(slideNum) + ".jpeg"
	files["ppt/media/"+name] = raw
	mediaByPhoto[photoID] = name
	return name, cfg.Width, cfg.Height, nil
}

func slideXML(shapes string) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	fmt.Fprintf(&b, `<p:sld xmlns:a="%s" xmlns:r="%s" xmlns:p="%s">`, nsA, nsR, nsP)
	b.WriteString(`<p:cSld><p:bg><p:bgPr><a:solidFill><a:srgbClr val="FFFFFF"/></a:solidFill><a:effectLst/></p:bgPr></p:bg><p:spTree>`)
	b.WriteString(`<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr>`)
	b.WriteString(`<p:grpSpPr><a:xfrm><a:off x="0" y="0"/><a:ext cx="0" cy="0"/><a:chOff x="0" y="0"/><a:chExt cx="0" cy="0"/></a:xfrm></p:grpSpPr>`)
	b.WriteString(shapes)
	b.WriteString(`</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`)
	return b.Bytes()
}

func presentationXML(sldIDs []string) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	fmt.Fprintf(&b, `<p:presentation xmlns:a="%s" xmlns:r="%s" xmlns:p="%s">`, nsA, nsR, nsP)
	b.WriteString(`<p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rId1"/></p:sldMasterIdLst>`)
	b.WriteString(`<p:sldIdLst>`)
	for _, id := range sldIDs {
		b.WriteString(id)
	}
	b.WriteString(`</p:sldIdLst>`)
	fmt.Fprintf(&b, `<p:sldSz cx="%d" cy="%d"/><p:notesSz cx="6858000" cy="9144000"/>`, pptxSlideWidth, pptxSlideHeight)
	b.WriteString(`</p:presentation>`)
	return b.Bytes()
}

const (
	nsA = "http://schemas.openxmlformats.org/drawingml/2006/main"
	nsP = "http://schemas.openxmlformats.org/presentationml/2006/main"
)
