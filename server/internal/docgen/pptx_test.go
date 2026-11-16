package docgen

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"testing"
)

func demoPitchSpec() PptxSpec {
	return PptxSpec{Slides: []Slide{
		{Layout: LayoutTitle, Title: "Ziz", Subtitle: "Персональный ИИ-друг для Казахстана"},
		{Layout: LayoutBullets, Title: "Проблема", Bullets: []string{"Рутина съедает время", "Напоминания теряются", "Брони отнимают звонки"}},
		{Layout: LayoutBullets, Title: "Решение", Bullets: []string{"Ziz помнит человека", "Пишет первым", "Доводит дело до оплаты"}},
		{Layout: LayoutTwoColumns, Title: "До и после", LeftTitle: "Было", Left: []string{"Звонки", "Забытые дела"}, RightTitle: "Стало", Right: []string{"Чат", "Напоминания сами"}},
		{Layout: LayoutBigNumber, Title: "Тяга", Number: "10 000+", Caption: "сообщений обработано"},
		{Layout: LayoutImage, Title: "Команда", PhotoID: "p1", Caption: "Рауан, Астана"},
		{Layout: LayoutQuote, Quote: "Хочу ИИ-друга, а не ещё одно приложение", Author: "Пользователь из Астаны"},
		{Layout: LayoutClosing, Title: "Спасибо!", Subtitle: "ziz.example.kz"},
	}}
}

func demoPhoto(t *testing.T) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := range 480 {
		for x := range 640 {
			im.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 100, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, im, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var requiredPptxParts = []string{
	"[Content_Types].xml", "_rels/.rels", "ppt/presentation.xml", "ppt/_rels/presentation.xml.rels",
	"ppt/slideMasters/slideMaster1.xml", "ppt/slideMasters/_rels/slideMaster1.xml.rels",
	"ppt/slideLayouts/slideLayout1.xml", "ppt/slideLayouts/_rels/slideLayout1.xml.rels",
	"ppt/theme/theme1.xml",
}

func TestRenderPptxIsValidZipWithWellFormedXML(t *testing.T) {
	spec := demoPitchSpec()
	data, err := RenderPptx(spec, map[string][]byte{"p1": demoPhoto(t)})
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a valid zip: %v", err)
	}
	present := map[string]bool{}
	for _, f := range zr.File {
		present[f.Name] = true
		if bytes.HasSuffix([]byte(f.Name), []byte(".xml")) || bytes.HasSuffix([]byte(f.Name), []byte(".rels")) {
			assertWellFormedXML(t, f)
		}
	}
	for _, want := range requiredPptxParts {
		if !present[want] {
			t.Errorf("missing required part %q", want)
		}
	}
	if !present["ppt/slides/slide1.xml"] || !present["ppt/slides/slide8.xml"] {
		t.Fatalf("expected 8 slide parts, got %v", present)
	}
	if !present["ppt/media/image6.jpeg"] {
		t.Fatalf("expected the image slide's photo to be embedded, got %v", present)
	}
}

func TestRenderPptxContainsExpectedText(t *testing.T) {
	data, err := RenderPptx(demoPitchSpec(), map[string][]byte{"p1": demoPhoto(t)})
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	all := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		raw, _ := io.ReadAll(rc)
		all[f.Name] = string(raw)
	}
	if !bytes.Contains([]byte(all["ppt/slides/slide1.xml"]), []byte("Персональный ИИ-друг")) {
		t.Error("title slide missing subtitle text")
	}
	if !bytes.Contains([]byte(all["ppt/slides/slide5.xml"]), []byte("10 000+")) {
		t.Error("big_number slide missing the number")
	}
	if !bytes.Contains([]byte(all["ppt/slides/slide7.xml"]), []byte("Хочу ИИ-друга")) {
		t.Error("quote slide missing the quote")
	}
	if !bytes.Contains([]byte(all["ppt/slides/slide8.xml"]), []byte("Спасибо")) {
		t.Error("closing slide missing the title")
	}
}

func TestRenderPptxRejectsTooManyBullets(t *testing.T) {
	spec := PptxSpec{Slides: []Slide{{Layout: LayoutBullets, Title: "x", Bullets: []string{"1", "2", "3", "4", "5", "6", "7"}}}}
	if _, err := RenderPptx(spec, nil); err == nil {
		t.Fatal("expected a bullet-count limit error")
	}
}

func TestRenderPptxRejectsTooManySlides(t *testing.T) {
	spec := PptxSpec{}
	for i := 0; i < MaxPptxSlides+1; i++ {
		spec.Slides = append(spec.Slides, Slide{Layout: LayoutTitle, Title: "x"})
	}
	if _, err := RenderPptx(spec, nil); err == nil {
		t.Fatal("expected a slide-count limit error")
	}
}

func TestRenderPptxMissingPhotoIsClearError(t *testing.T) {
	spec := PptxSpec{Slides: []Slide{{Layout: LayoutImage, PhotoID: "missing"}}}
	_, err := RenderPptx(spec, nil)
	if err == nil {
		t.Fatal("expected an error for a missing photo id")
	}
}

func TestRenderPptxEscapesSpecialCharacters(t *testing.T) {
	spec := PptxSpec{Slides: []Slide{{Layout: LayoutTitle, Title: `<script>alert("x")</script> & тест`}}}
	data, err := RenderPptx(spec, nil)
	if err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	for _, f := range zr.File {
		if f.Name == "ppt/slides/slide1.xml" {
			assertWellFormedXML(t, f)
		}
	}
}
