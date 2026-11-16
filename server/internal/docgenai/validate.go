package docgenai

import (
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/docgen"
)

const maxWordsPerBullet = 12

// validatePptxFill catches obvious model mistakes on one slide fast — it is
// deliberately stricter than docgen.Validate (which still runs once over
// the whole assembled spec at the end) so a bad single slide triggers the
// one allowed retry instead of failing the whole document late.
func validatePptxFill(sl docgen.Slide) error {
	switch sl.Layout {
	case docgen.LayoutTitle:
		if strings.TrimSpace(sl.Title) == "" {
			return fmt.Errorf("нет title")
		}
	case docgen.LayoutBullets:
		if strings.TrimSpace(sl.Title) == "" {
			return fmt.Errorf("нет title")
		}
		if len(sl.Bullets) == 0 {
			return fmt.Errorf("нет bullets")
		}
		if len(sl.Bullets) > docgen.MaxBulletsPerSlide {
			return fmt.Errorf("%d пунктов, максимум %d", len(sl.Bullets), docgen.MaxBulletsPerSlide)
		}
		if err := checkBulletWords(sl.Bullets); err != nil {
			return err
		}
	case docgen.LayoutTwoColumns:
		if len(sl.Left) == 0 && len(sl.Right) == 0 {
			return fmt.Errorf("обе колонки пустые")
		}
		if len(sl.Left) > docgen.MaxBulletsPerSlide || len(sl.Right) > docgen.MaxBulletsPerSlide {
			return fmt.Errorf("слишком много пунктов в колонке, максимум %d", docgen.MaxBulletsPerSlide)
		}
		if err := checkBulletWords(sl.Left); err != nil {
			return err
		}
		if err := checkBulletWords(sl.Right); err != nil {
			return err
		}
	case docgen.LayoutBigNumber:
		if strings.TrimSpace(sl.Number) == "" {
			return fmt.Errorf("нет number")
		}
	case docgen.LayoutImage:
		if strings.TrimSpace(sl.Caption) == "" {
			return fmt.Errorf("нет caption (описание для подбора фото)")
		}
	case docgen.LayoutQuote:
		if strings.TrimSpace(sl.Quote) == "" {
			return fmt.Errorf("нет quote")
		}
	case docgen.LayoutClosing:
		if strings.TrimSpace(sl.Title) == "" {
			return fmt.Errorf("нет title")
		}
	}
	return nil
}

func checkBulletWords(bullets []string) error {
	for _, b := range bullets {
		if n := len(strings.Fields(b)); n > maxWordsPerBullet {
			return fmt.Errorf("пункт %q — %d слов, максимум %d", short(b), n, maxWordsPerBullet)
		}
	}
	return nil
}

// validateDocxFill mirrors validatePptxFill for one docx section.
func validateDocxFill(b docgen.Block) error {
	switch b.Type {
	case docgen.BlockHeading:
		if b.Level < 1 || b.Level > 3 {
			return fmt.Errorf("level должен быть 1-3")
		}
		if strings.TrimSpace(b.Text) == "" {
			return fmt.Errorf("нет text")
		}
	case docgen.BlockParagraph:
		if strings.TrimSpace(b.Text) == "" {
			return fmt.Errorf("нет text")
		}
	case docgen.BlockBullets, docgen.BlockNumbered:
		if len(b.Items) == 0 {
			return fmt.Errorf("нет items")
		}
	case docgen.BlockChecklist:
		if len(b.Items) == 0 {
			return fmt.Errorf("нет items")
		}
		if b.Checked != nil && len(b.Checked) != len(b.Items) {
			return fmt.Errorf("checked должен быть той же длины, что items")
		}
	case docgen.BlockTable:
		if b.Table == nil || len(b.Table.Header) == 0 {
			return fmt.Errorf("нет таблицы с заголовком")
		}
		for i, row := range b.Table.Rows {
			if len(row) != len(b.Table.Header) {
				return fmt.Errorf("строка %d таблицы: %d значений, а колонок %d", i+1, len(row), len(b.Table.Header))
			}
		}
	}
	return nil
}

// validateXlsxFill checks one sheet's generated rows against its planned
// columns before they are assembled into the final docgen.Sheet.
func validateXlsxFill(f xlsxFill, columns []docgen.Column) error {
	if len(f.Rows) == 0 {
		return fmt.Errorf("нет rows")
	}
	for i, row := range f.Rows {
		if len(row) != len(columns) {
			return fmt.Errorf("строка %d: %d значений, а колонок %d", i+1, len(row), len(columns))
		}
	}
	if f.Totals != nil && len(f.Totals) != len(columns) {
		return fmt.Errorf("totals: %d значений, а колонок %d", len(f.Totals), len(columns))
	}
	if f.Chart != nil {
		if f.Chart.Type != "bar" && f.Chart.Type != "pie" {
			return fmt.Errorf("chart.type должен быть bar или pie")
		}
		if f.Chart.CategoryColumn < 1 || f.Chart.CategoryColumn > len(columns) || f.Chart.ValueColumn < 1 || f.Chart.ValueColumn > len(columns) {
			return fmt.Errorf("chart ссылается на несуществующую колонку")
		}
	}
	return nil
}
