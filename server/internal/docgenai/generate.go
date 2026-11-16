package docgenai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/docgen"
)

// ImageProvider finds one licensed photo for a pptx "image" slide's topic —
// internal/app wires this to Wikimedia Commons + docstore.RememberPhoto
// (задача 30b). ok=false (not an error) means no suitable photo was found;
// the slide then falls back to a bullets layout, same as "картинки
// опциональны, нет подходящей — слайд без картинки, не ошибка".
type ImageProvider interface {
	Find(ctx context.Context, query string) (photoID, attribution string, ok bool, err error)
}

// ImageProviderFunc adapts a plain function to ImageProvider (same idea as
// http.HandlerFunc) — internal/app builds one per call, bound to the
// current owner, instead of defining its own named type.
type ImageProviderFunc func(ctx context.Context, query string) (photoID, attribution string, ok bool, err error)

func (f ImageProviderFunc) Find(ctx context.Context, query string) (string, string, bool, error) {
	return f(ctx, query)
}

// Deps is everything Generate needs beyond the Request itself. Model is
// used for most calls; FactualModel (if set) replaces it for topics the
// factual heuristic flags, typically the same underlying model with a lower
// temperature. Facts, if non-empty, is already-fetched web_search text
// folded into every prompt; Generate does not fetch facts itself — that is
// internal/app's job (it owns the MCP client).
type Deps struct {
	Model        Model
	FactualModel Model
	Facts        string
	Images       ImageProvider
}

func (d Deps) model(factual bool) Model {
	if factual && d.FactualModel != nil {
		return d.FactualModel
	}
	return d.Model
}

// factualKeywords flags topics where низкая температура и факт-чек
// matter most — history, science, numbers. Heuristic, not ML; easy to
// extend (задача 30b, "ФАКТЫ").
var factualKeywords = []string{
	"истор", "наук", "космос", "астроном", "физик", "хими", "биолог", "географ", "эконом", "статистик",
	"технолог", "медицин", "матем", "дата", "цифр", "стат", "history", "science", "tarih", "ğylym",
}

// IsFactualTopic is exported so internal/app can decide whether to spend a
// web_search call before Generate, without duplicating the keyword list.
func IsFactualTopic(topic, details string) bool {
	text := strings.ToLower(topic + " " + details)
	for _, kw := range factualKeywords {
		if strings.Contains(text, kw) {
			return true
		}
	}
	return false
}

// Generate runs the whole plan→fill→assemble pipeline and returns a ready
// docgen.Spec. docgen.Validate (the existing задача 30 safety net) is the
// last check before returning — a bug here fails loudly instead of writing
// a broken file.
func Generate(ctx context.Context, deps Deps, req Request) (Result, error) {
	lang := detectLanguage(req.Language, req.Topic, req.Details)
	factual := IsFactualTopic(req.Topic, req.Details)
	model := deps.model(factual)

	var (
		title string
		spec  docgen.Spec
		err   error
	)
	switch req.Kind {
	case docgen.Pptx:
		title, spec.Pptx, err = generatePptx(ctx, model, req, lang, deps)
		spec.Kind = docgen.Pptx
	case docgen.Docx:
		title, spec.Docx, err = generateDocx(ctx, model, req, lang, deps.Facts)
		spec.Kind = docgen.Docx
	case docgen.Xlsx:
		title, spec.Xlsx, err = generateXlsx(ctx, model, req, lang, deps.Facts)
		spec.Kind = docgen.Xlsx
	default:
		return Result{}, fmt.Errorf("doc_generate: неизвестный kind %q", req.Kind)
	}
	if err != nil {
		return Result{}, err
	}
	if err := docgen.Validate(spec); err != nil {
		return Result{}, fmt.Errorf("готовый документ не прошёл проверку: %w", err)
	}
	return Result{Title: title, Spec: spec}, nil
}

func generatePptx(ctx context.Context, model Model, req Request, lang string, deps Deps) (string, *docgen.PptxSpec, error) {
	system, user := pptxPlanPrompt(req, deps.Facts)
	raw, err := askJSONRetry(ctx, model, system, user, "doc_plan", pptxPlanSchema(), validatePptxPlan)
	if err != nil {
		return "", nil, fmt.Errorf("план презентации: %w", err)
	}
	var plan pptxPlan
	_ = json.Unmarshal(raw, &plan)

	imageBudget := len(plan.Slides) / 2
	imagesUsed := 0
	out := &docgen.PptxSpec{Slides: make([]docgen.Slide, len(plan.Slides))}
	for i, s := range plan.Slides {
		layout := docgen.SlideLayout(s.Layout)
		var photoID, attribution string
		wantsImage := layout == docgen.LayoutImage
		if wantsImage {
			if deps.Images == nil || imagesUsed >= imageBudget {
				layout = docgen.LayoutBullets
			} else if id, attr, ok, ferr := deps.Images.Find(ctx, s.Topic); ferr == nil && ok {
				photoID, attribution = id, attr
				imagesUsed++
			} else {
				layout = docgen.LayoutBullets
			}
		}
		sl, err := fillPptxSlide(ctx, model, req.Topic, string(layout), s.Topic, lang, deps.Facts)
		if err != nil {
			return "", nil, fmt.Errorf("слайд %d (%s): %w", i+1, s.Topic, err)
		}
		sl.Layout = layout
		if layout == docgen.LayoutImage {
			sl.PhotoID = photoID
			sl.Caption = attributedCaption(sl.Caption, attribution)
		}
		out.Slides[i] = sl
	}
	return plan.Title, out, nil
}

func fillPptxSlide(ctx context.Context, model Model, docTitle, layout, topic, lang, facts string) (docgen.Slide, error) {
	system, user := pptxFillPrompt(docTitle, layout, topic, lang, facts)
	validate := func(raw json.RawMessage) error {
		var sl docgen.Slide
		if err := json.Unmarshal(raw, &sl); err != nil {
			return fmt.Errorf("невалидный JSON: %w", err)
		}
		sl.Layout = docgen.SlideLayout(layout)
		return validatePptxFill(sl)
	}
	raw, err := askJSONRetry(ctx, model, system, user, "doc_fill", pptxFillSchema(), validate)
	if err != nil {
		return docgen.Slide{}, err
	}
	var sl docgen.Slide
	_ = json.Unmarshal(raw, &sl)
	sl.Layout = docgen.SlideLayout(layout)
	return sl, nil
}

// attributedCaption appends the Wikimedia attribution in the same Caption
// field pptx's "image" layout already renders — задача 30b asks for small
// print, not a new visual style; docgen's image caption is already the
// smallest text on that slide.
func attributedCaption(caption, attribution string) string {
	caption = strings.TrimSpace(caption)
	if attribution == "" {
		return caption
	}
	if caption == "" {
		return attribution
	}
	return caption + " — " + attribution
}

func generateDocx(ctx context.Context, model Model, req Request, lang, facts string) (string, *docgen.DocxSpec, error) {
	system, user := docxPlanPrompt(req, facts)
	raw, err := askJSONRetry(ctx, model, system, user, "doc_plan", docxPlanSchema(), validateDocxPlan)
	if err != nil {
		return "", nil, fmt.Errorf("план документа: %w", err)
	}
	var plan docxPlan
	_ = json.Unmarshal(raw, &plan)

	out := &docgen.DocxSpec{Blocks: make([]docgen.Block, len(plan.Sections))}
	for i, s := range plan.Sections {
		b, err := fillDocxSection(ctx, model, plan.Title, s.Type, s.Topic, lang, facts)
		if err != nil {
			return "", nil, fmt.Errorf("раздел %d (%s): %w", i+1, s.Topic, err)
		}
		out.Blocks[i] = b
	}
	return plan.Title, out, nil
}

func fillDocxSection(ctx context.Context, model Model, docTitle, blockType, topic, lang, facts string) (docgen.Block, error) {
	system, user := docxFillPrompt(docTitle, blockType, topic, lang, facts)
	validate := func(raw json.RawMessage) error {
		var b docgen.Block
		if err := json.Unmarshal(raw, &b); err != nil {
			return fmt.Errorf("невалидный JSON: %w", err)
		}
		b.Type = docgen.BlockType(blockType)
		return validateDocxFill(b)
	}
	raw, err := askJSONRetry(ctx, model, system, user, "doc_fill", docxFillSchema(), validate)
	if err != nil {
		return docgen.Block{}, err
	}
	var b docgen.Block
	_ = json.Unmarshal(raw, &b)
	b.Type = docgen.BlockType(blockType)
	return b, nil
}

func generateXlsx(ctx context.Context, model Model, req Request, lang, facts string) (string, *docgen.XlsxSpec, error) {
	system, user := xlsxPlanPrompt(req, facts)
	raw, err := askJSONRetry(ctx, model, system, user, "doc_plan", xlsxPlanSchema(), validateXlsxPlan)
	if err != nil {
		return "", nil, fmt.Errorf("план таблицы: %w", err)
	}
	var plan xlsxPlan
	_ = json.Unmarshal(raw, &plan)

	out := &docgen.XlsxSpec{Sheets: make([]docgen.Sheet, len(plan.Sheets))}
	for i, s := range plan.Sheets {
		fill, err := fillXlsxSheet(ctx, model, plan.Title, s.Name, s.Topic, s.Columns, req.defaultSize(), lang, facts)
		if err != nil {
			return "", nil, fmt.Errorf("лист %q: %w", s.Name, err)
		}
		out.Sheets[i] = docgen.Sheet{Name: s.Name, Columns: s.Columns, Rows: fill.Rows, Totals: fill.Totals, Chart: fill.Chart}
	}
	return plan.Title, out, nil
}

func fillXlsxSheet(ctx context.Context, model Model, docTitle, sheetName, topic string, columns []docgen.Column, rows int, lang, facts string) (xlsxFill, error) {
	names := make([]string, len(columns))
	for i, c := range columns {
		names[i] = fmt.Sprintf("%s (%s)", c.Name, c.Type)
	}
	system, user := xlsxFillPrompt(docTitle, sheetName, topic, names, rows, lang, facts)
	validate := func(raw json.RawMessage) error {
		var f xlsxFill
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("невалидный JSON: %w", err)
		}
		return validateXlsxFill(f, columns)
	}
	raw, err := askJSONRetry(ctx, model, system, user, "doc_fill", xlsxFillSchema(), validate)
	if err != nil {
		return xlsxFill{}, err
	}
	var f xlsxFill
	_ = json.Unmarshal(raw, &f)
	return f, nil
}

// ---- plan-level validation (closed vocabularies, before any fill call) ----

func validatePptxPlan(raw json.RawMessage) error {
	var p pptxPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("нет title")
	}
	if len(p.Slides) == 0 {
		return fmt.Errorf("нет slides")
	}
	if len(p.Slides) > docgen.MaxPptxSlides {
		return fmt.Errorf("%d слайдов, максимум %d", len(p.Slides), docgen.MaxPptxSlides)
	}
	for i, s := range p.Slides {
		switch docgen.SlideLayout(s.Layout) {
		case docgen.LayoutTitle, docgen.LayoutBullets, docgen.LayoutTwoColumns, docgen.LayoutBigNumber,
			docgen.LayoutImage, docgen.LayoutQuote, docgen.LayoutClosing:
		default:
			return fmt.Errorf("слайд %d: неизвестная раскладка %q", i+1, s.Layout)
		}
		if strings.TrimSpace(s.Topic) == "" {
			return fmt.Errorf("слайд %d: нет topic", i+1)
		}
	}
	return nil
}

func validateDocxPlan(raw json.RawMessage) error {
	var p docxPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("нет title")
	}
	if len(p.Sections) == 0 {
		return fmt.Errorf("нет sections")
	}
	if len(p.Sections) > docgen.MaxDocxBlocks {
		return fmt.Errorf("%d разделов, слишком много", len(p.Sections))
	}
	for i, s := range p.Sections {
		switch docgen.BlockType(s.Type) {
		case docgen.BlockHeading, docgen.BlockParagraph, docgen.BlockBullets, docgen.BlockNumbered, docgen.BlockChecklist, docgen.BlockTable:
		default:
			return fmt.Errorf("раздел %d: неизвестный type %q", i+1, s.Type)
		}
		if strings.TrimSpace(s.Topic) == "" {
			return fmt.Errorf("раздел %d: нет topic", i+1)
		}
	}
	return nil
}

func validateXlsxPlan(raw json.RawMessage) error {
	var p xlsxPlan
	if err := json.Unmarshal(raw, &p); err != nil {
		return fmt.Errorf("невалидный JSON: %w", err)
	}
	if strings.TrimSpace(p.Title) == "" {
		return fmt.Errorf("нет title")
	}
	if len(p.Sheets) == 0 {
		return fmt.Errorf("нет sheets")
	}
	if len(p.Sheets) > docgen.MaxSheets {
		return fmt.Errorf("%d листов, слишком много", len(p.Sheets))
	}
	for i, s := range p.Sheets {
		if strings.TrimSpace(s.Name) == "" {
			return fmt.Errorf("лист %d: нет name", i+1)
		}
		if len(s.Columns) == 0 {
			return fmt.Errorf("лист %d: нет columns", i+1)
		}
		for _, c := range s.Columns {
			switch c.Type {
			case docgen.ColText, docgen.ColNumber, docgen.ColMoneyKZT, docgen.ColDate, docgen.ColPercent:
			default:
				return fmt.Errorf("лист %d: неизвестный тип колонки %q", i+1, c.Type)
			}
		}
	}
	return nil
}
