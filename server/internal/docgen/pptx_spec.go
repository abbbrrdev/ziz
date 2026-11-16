package docgen

import "fmt"

type SlideLayout string

const (
	LayoutTitle      SlideLayout = "title"
	LayoutBullets    SlideLayout = "bullets"
	LayoutTwoColumns SlideLayout = "two_columns"
	LayoutBigNumber  SlideLayout = "big_number"
	LayoutImage      SlideLayout = "image"
	LayoutQuote      SlideLayout = "quote"
	LayoutClosing    SlideLayout = "closing"
)

// Slide holds every field any layout might use; which ones are read depends
// on Layout. PhotoID references a photo the person already sent in chat
// (see docstore's pending-photo cache, same opaque-token idea as sites).
type Slide struct {
	Layout     SlideLayout `json:"layout"`
	Title      string      `json:"title,omitempty"`
	Subtitle   string      `json:"subtitle,omitempty"`
	Bullets    []string    `json:"bullets,omitempty"`
	LeftTitle  string      `json:"left_title,omitempty"`
	RightTitle string      `json:"right_title,omitempty"`
	Left       []string    `json:"left,omitempty"`
	Right      []string    `json:"right,omitempty"`
	Number     string      `json:"number,omitempty"`
	Caption    string      `json:"caption,omitempty"`
	PhotoID    string      `json:"photo_id,omitempty"`
	Quote      string      `json:"quote,omitempty"`
	Author     string      `json:"author,omitempty"`
}

type PptxSpec struct {
	Slides []Slide `json:"slides"`
}

func validatePptx(s PptxSpec) error {
	if len(s.Slides) == 0 {
		return fmt.Errorf("нужен хотя бы один слайд")
	}
	if len(s.Slides) > MaxPptxSlides {
		return fmt.Errorf("слишком много слайдов (%d), максимум %d", len(s.Slides), MaxPptxSlides)
	}
	for i, sl := range s.Slides {
		n := i + 1
		switch sl.Layout {
		case LayoutTitle:
			if sl.Title == "" {
				return fmt.Errorf("слайд %d (title): нет заголовка", n)
			}
		case LayoutBullets:
			if sl.Title == "" {
				return fmt.Errorf("слайд %d (bullets): нет заголовка", n)
			}
			if len(sl.Bullets) == 0 {
				return fmt.Errorf("слайд %d (bullets): нет пунктов", n)
			}
			if len(sl.Bullets) > MaxBulletsPerSlide {
				return fmt.Errorf("слайд %d: слишком много пунктов (%d), максимум %d — раздели на два слайда", n, len(sl.Bullets), MaxBulletsPerSlide)
			}
		case LayoutTwoColumns:
			if len(sl.Left) == 0 && len(sl.Right) == 0 {
				return fmt.Errorf("слайд %d (two_columns): обе колонки пустые", n)
			}
			if len(sl.Left) > MaxBulletsPerSlide || len(sl.Right) > MaxBulletsPerSlide {
				return fmt.Errorf("слайд %d: слишком много пунктов в колонке, максимум %d на колонку", n, MaxBulletsPerSlide)
			}
		case LayoutBigNumber:
			if sl.Number == "" {
				return fmt.Errorf("слайд %d (big_number): нет числа", n)
			}
		case LayoutImage:
			if sl.PhotoID == "" {
				return fmt.Errorf("слайд %d (image): нет photo_id присланного фото", n)
			}
		case LayoutQuote:
			if sl.Quote == "" {
				return fmt.Errorf("слайд %d (quote): нет цитаты", n)
			}
		case LayoutClosing:
			if sl.Title == "" {
				return fmt.Errorf("слайд %d (closing): нет заголовка", n)
			}
		default:
			return fmt.Errorf("слайд %d: неизвестная раскладка %q", n, sl.Layout)
		}
	}
	return nil
}
