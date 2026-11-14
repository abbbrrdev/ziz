// Package photo contains the short-lived, privacy-conscious representation of
// an incoming image. It never opens a data directory and never writes bytes to
// disk: messenger adapters pass a picture in, the classifier consumes it, and
// the caller discards it.
package photo

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"math"
	"regexp"
	"strings"
)

const (
	maxBytes  = 12 << 20
	maxPixels = 30_000_000
	maxSide   = 1024
)

// Kind is deliberately a short, closed vocabulary. A classifier must not
// create a new category from text embedded in an image.
type Kind string

const (
	Receipt        Kind = "receipt"
	Medicine       Kind = "medicine"
	Prescription   Kind = "prescription"
	UtilityBill    Kind = "utility_bill"
	Poster         Kind = "poster"
	Document       Kind = "document"
	ChatScreenshot Kind = "chat_screenshot"
	Product        Kind = "product"
	Person         Kind = "person"
	Unknown        Kind = "unknown"
)

// Input has no path by design: all image handling happens in memory.
type Input struct {
	Bytes   []byte
	MIME    string
	Caption string
}

type Item struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

type Reminder struct {
	At   string `json:"at,omitempty"`   // YYYY-MM-DD HH:MM, only if printed
	Text string `json:"text,omitempty"` // a literal, short reminder
}

// ProductDescription contains only visual traits that can make a subsequent
// web search useful. Brand is empty unless a logo or name is actually visible.
type ProductDescription struct {
	Type     string   `json:"type,omitempty"`
	Color    string   `json:"color,omitempty"`
	Material string   `json:"material,omitempty"`
	Features []string `json:"features,omitempty"`
	Brand    string   `json:"brand,omitempty"`
}

// Extracted is the safe, deliberately small result sent back by the visual
// classifier. It holds only data needed to offer an action; app keeps it in
// RAM until the person selects that action.
type Extracted struct {
	Summary      string             `json:"summary,omitempty"`
	Total        float64            `json:"total,omitempty"`
	Currency     string             `json:"currency,omitempty"`
	Items        []Item             `json:"items,omitempty"`
	DueAt        string             `json:"due_at,omitempty"`
	Reminders    []Reminder         `json:"reminders,omitempty"`
	Title        string             `json:"title,omitempty"`
	StartsAt     string             `json:"starts_at,omitempty"`
	Address      string             `json:"address,omitempty"`
	OfficialURL  string             `json:"official_url,omitempty"`
	Phone        string             `json:"phone,omitempty"`
	ReplyDraft   string             `json:"reply_draft,omitempty"`
	Product      ProductDescription `json:"product,omitempty"`
	HasSensitive bool               `json:"has_sensitive,omitempty"`
}

// Classification is the one structured result the vision model may return.
type Classification struct {
	Kind       Kind      `json:"kind"`
	Confidence float64   `json:"confidence"`
	Extracted  Extracted `json:"extracted"`
}

// Normalize verifies an image, bounds decode work, shrinks its long side to
// 1024 pixels and produces JPEG at quality 85 before the vision request. The
// returned bytes are owned by the caller.
func Normalize(in Input) (Input, error) {
	if len(in.Bytes) == 0 {
		return Input{}, errors.New("пустое изображение")
	}
	if len(in.Bytes) > maxBytes {
		return Input{}, errors.New("изображение больше 12 МБ")
	}
	conf, _, err := image.DecodeConfig(bytes.NewReader(in.Bytes))
	if err != nil {
		return Input{}, errors.New("поддерживаются JPEG, PNG и GIF; HEIC из iMessage преобразуется мостом")
	}
	if conf.Width < 1 || conf.Height < 1 || conf.Width > maxPixels/conf.Height {
		return Input{}, errors.New("слишком большое изображение")
	}
	src, _, err := image.Decode(bytes.NewReader(in.Bytes))
	if err != nil {
		return Input{}, fmt.Errorf("прочитать изображение: %w", err)
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w > maxSide || h > maxSide {
		scale := math.Min(float64(maxSide)/float64(w), float64(maxSide)/float64(h))
		w, h = max(1, int(math.Round(float64(w)*scale))), max(1, int(math.Round(float64(h)*scale)))
		src = resizeNearest(src, w, h)
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, src, &jpeg.Options{Quality: 85}); err != nil {
		return Input{}, fmt.Errorf("сжать изображение: %w", err)
	}
	return Input{Bytes: out.Bytes(), MIME: "image/jpeg", Caption: strings.TrimSpace(in.Caption)}, nil
}

func resizeNearest(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sy := b.Min.Y + y*b.Dy()/h
		for x := range w {
			sx := b.Min.X + x*b.Dx()/w
			c := color.RGBAModel.Convert(src.At(sx, sy))
			dst.SetRGBA(x, y, c.(color.RGBA))
		}
	}
	return dst
}

var sensitiveNumber = regexp.MustCompile(`(?:\d[ -]?){11,18}\d`)

// Validate makes a model response safe enough to present. It avoids retaining
// card/IIN-like values even in RAM after the initial classification response.
func (c *Classification) Validate() error {
	switch c.Kind {
	case Receipt, Medicine, Prescription, UtilityBill, Poster, Document, ChatScreenshot, Product, Person, Unknown:
	default:
		return errors.New("неизвестный тип изображения")
	}
	if math.IsNaN(c.Confidence) || math.IsInf(c.Confidence, 0) || c.Confidence < 0 || c.Confidence > 1 {
		return errors.New("confidence должен быть от 0 до 1")
	}
	e := &c.Extracted
	e.Summary, e.Currency, e.DueAt, e.Title, e.StartsAt = compact(e.Summary, 500), compact(e.Currency, 16), compact(e.DueAt, 32), compact(e.Title, 160), compact(e.StartsAt, 32)
	e.Address, e.OfficialURL, e.Phone, e.ReplyDraft = compact(e.Address, 240), compact(e.OfficialURL, 400), compact(e.Phone, 48), compact(e.ReplyDraft, 700)
	if math.IsNaN(e.Total) || math.IsInf(e.Total, 0) || e.Total < 0 {
		return errors.New("некорректная сумма")
	}
	if len(e.Items) > 20 || len(e.Reminders) > 8 {
		return errors.New("слишком много извлечённых позиций")
	}
	for i := range e.Items {
		e.Items[i].Name = compact(e.Items[i].Name, 120)
		if e.Items[i].Name == "" || e.Items[i].Price < 0 || math.IsNaN(e.Items[i].Price) || math.IsInf(e.Items[i].Price, 0) {
			return errors.New("некорректная позиция")
		}
	}
	for i := range e.Reminders {
		e.Reminders[i].At, e.Reminders[i].Text = compact(e.Reminders[i].At, 32), compact(e.Reminders[i].Text, 180)
	}
	e.Product.Type, e.Product.Color, e.Product.Material, e.Product.Brand = compact(e.Product.Type, 100), compact(e.Product.Color, 64), compact(e.Product.Material, 64), compact(e.Product.Brand, 100)
	if len(e.Product.Features) > 8 {
		return errors.New("слишком много признаков вещи")
	}
	for i := range e.Product.Features {
		e.Product.Features[i] = compact(e.Product.Features[i], 100)
	}
	if c.Kind != Product {
		e.Product = ProductDescription{}
	}
	if containsSensitive(*e) {
		e.HasSensitive = true
	}
	if e.HasSensitive {
		*e = Extracted{Summary: "На фото есть чувствительные данные. Я их не сохраняю.", HasSensitive: true}
	}
	return nil
}

func compact(s string, limit int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

func containsSensitive(e Extracted) bool {
	values := []string{e.Summary, e.Currency, e.DueAt, e.Title, e.StartsAt, e.Address, e.OfficialURL, e.Phone, e.ReplyDraft, e.Product.Type, e.Product.Color, e.Product.Material, e.Product.Brand}
	for _, item := range e.Items {
		values = append(values, item.Name)
	}
	for _, reminder := range e.Reminders {
		values = append(values, reminder.At, reminder.Text)
	}
	values = append(values, e.Product.Features...)
	for _, value := range values {
		if sensitiveNumber.MatchString(value) {
			return true
		}
	}
	return false
}
