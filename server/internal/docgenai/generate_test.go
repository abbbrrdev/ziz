package docgenai

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/docgen"
)

// scriptedModel returns one tool_use response per call, in order; it errors
// if asked for more calls than scripted. Mirrors internal/sites' countedSiteModel.
type scriptedModel struct {
	mu        sync.Mutex
	responses []func() (*claude.Response, error)
	calls     int
}

func (m *scriptedModel) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.calls >= len(m.responses) {
		return nil, errors.New("scriptedModel: no more scripted responses")
	}
	resp := m.responses[m.calls]
	m.calls++
	return resp()
}

func (m *scriptedModel) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func toolResp(name string, v any) func() (*claude.Response, error) {
	return func() (*claude.Response, error) {
		b, _ := json.Marshal(v)
		return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", Name: name, Input: b}}}, nil
	}
}

func textResp(s string) func() (*claude.Response, error) {
	return func() (*claude.Response, error) {
		return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: s}}}, nil
	}
}

func errResp(err error) func() (*claude.Response, error) {
	return func() (*claude.Response, error) { return nil, err }
}

func pptxPlanJSON(n int) map[string]any {
	slides := make([]map[string]any, n)
	for i := range slides {
		layout := "bullets"
		if i == 0 {
			layout = "title"
		} else if i == n-1 {
			layout = "closing"
		}
		slides[i] = map[string]any{"layout": layout, "topic": "тема слайда"}
	}
	return map[string]any{"title": "Луна", "slides": slides}
}

func pptxFillBulletsJSON() map[string]any {
	return map[string]any{"title": "Заголовок", "bullets": []string{"Пункт один", "Пункт два"}}
}

func pptxFillTitleJSON() map[string]any {
	return map[string]any{"title": "Луна", "subtitle": "Наш спутник"}
}

func TestGeneratePptxValidPlanAndFillOnFirstTry(t *testing.T) {
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", pptxPlanJSON(3)),
		toolResp("doc_fill", pptxFillTitleJSON()),
		toolResp("doc_fill", pptxFillBulletsJSON()),
		toolResp("doc_fill", map[string]any{"title": "Итог"}),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Title != "Луна" || len(res.Spec.Pptx.Slides) != 3 {
		t.Fatalf("result = %+v", res)
	}
	if res.Spec.Pptx.Slides[0].Layout != docgen.LayoutTitle || res.Spec.Pptx.Slides[2].Layout != docgen.LayoutClosing {
		t.Fatalf("slides = %+v", res.Spec.Pptx.Slides)
	}
	if m.Calls() != 4 {
		t.Fatalf("calls = %d, want 4 (1 plan + 3 fill)", m.Calls())
	}
}

func TestGeneratePptxInvalidPlanJSONRetriesThenSucceeds(t *testing.T) {
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		textResp("не json"),
		toolResp("doc_plan", pptxPlanJSON(2)),
		toolResp("doc_fill", pptxFillTitleJSON()),
		toolResp("doc_fill", map[string]any{"title": "Итог"}),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Spec.Pptx.Slides) != 2 {
		t.Fatalf("slides = %+v", res.Spec.Pptx.Slides)
	}
}

func TestGeneratePptxTwoInvalidPlansFailsWithClearError(t *testing.T) {
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		textResp("не json раз"),
		textResp("не json два"),
	}}
	_, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна"})
	if err == nil {
		t.Fatal("expected an error after two invalid plan attempts")
	}
	if m.Calls() != 2 {
		t.Fatalf("calls = %d, want exactly 2 (no third attempt)", m.Calls())
	}
}

func onePptxBulletsPlan() map[string]any {
	return map[string]any{"title": "x", "slides": []map[string]any{{"layout": "bullets", "topic": "тема"}}}
}

func TestGeneratePptxFillOverLimitRetriesThenSucceeds(t *testing.T) {
	tooMany := map[string]any{"title": "x", "bullets": []string{"1", "2", "3", "4", "5", "6", "7"}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", onePptxBulletsPlan()),
		toolResp("doc_fill", tooMany),
		toolResp("doc_fill", pptxFillBulletsJSON()),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Spec.Pptx.Slides[0].Bullets) != 2 {
		t.Fatalf("slide = %+v", res.Spec.Pptx.Slides[0])
	}
}

func TestGeneratePptxFillTooManyWordsPerBulletFails(t *testing.T) {
	longBullet := "это очень длинный пункт который содержит гораздо больше слов чем разрешённый максимум в двенадцать слов для одного пункта"
	bad := map[string]any{"title": "x", "bullets": []string{longBullet}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", onePptxBulletsPlan()),
		toolResp("doc_fill", bad),
		toolResp("doc_fill", bad),
	}}
	_, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 1})
	if err == nil {
		t.Fatal("expected an error for a bullet over the word limit on both attempts")
	}
}

func TestGeneratePptxUnknownLayoutInPlanFails(t *testing.T) {
	bad := map[string]any{"title": "x", "slides": []map[string]any{{"layout": "carousel", "topic": "t"}}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", bad),
		toolResp("doc_plan", bad),
	}}
	_, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна"})
	if err == nil {
		t.Fatal("expected an error for an unknown layout")
	}
}

func TestGeneratePptxImageSlideFallsBackToBulletsWithoutImageProvider(t *testing.T) {
	plan := map[string]any{"title": "x", "slides": []map[string]any{{"layout": "image", "topic": "лунная поверхность"}}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", pptxFillBulletsJSON()),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if res.Spec.Pptx.Slides[0].Layout != docgen.LayoutBullets {
		t.Fatalf("slide = %+v, want fallback to bullets", res.Spec.Pptx.Slides[0])
	}
}

type fakeImages struct {
	found map[string]string // topic -> photoID
}

func (f fakeImages) Find(_ context.Context, query string) (string, string, bool, error) {
	if id, ok := f.found[query]; ok {
		return id, "Автор: Х, CC0", true, nil
	}
	return "", "", false, nil
}

func TestGeneratePptxImageSlideUsesProviderAndAttributesCaption(t *testing.T) {
	plan := map[string]any{"title": "x", "slides": []map[string]any{
		{"layout": "image", "topic": "лунная поверхность"},
		{"layout": "bullets", "topic": "другое"},
	}}
	fill1 := map[string]any{"caption": "Поверхность Луны"}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", fill1),
		toolResp("doc_fill", pptxFillBulletsJSON()),
	}}
	images := fakeImages{found: map[string]string{"лунная поверхность": "wm123"}}
	res, err := Generate(context.Background(), Deps{Model: m, Images: images}, Request{Kind: docgen.Pptx, Topic: "Луна", Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	slide := res.Spec.Pptx.Slides[0]
	if slide.Layout != docgen.LayoutImage || slide.PhotoID != "wm123" {
		t.Fatalf("slide = %+v", slide)
	}
	if slide.Caption != "Поверхность Луны — Автор: Х, CC0" {
		t.Fatalf("caption = %q", slide.Caption)
	}
}

func TestGeneratePptxImageBudgetCapsAtOnePerTwoSlides(t *testing.T) {
	plan := map[string]any{"title": "x", "slides": []map[string]any{
		{"layout": "image", "topic": "a"},
		{"layout": "image", "topic": "b"},
		{"layout": "bullets", "topic": "c"},
	}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", map[string]any{"caption": "A"}),
		toolResp("doc_fill", pptxFillBulletsJSON()), // slide b downgraded to bullets: budget (3/2=1) already used
		toolResp("doc_fill", pptxFillBulletsJSON()),
	}}
	images := fakeImages{found: map[string]string{"a": "id-a", "b": "id-b"}}
	res, err := Generate(context.Background(), Deps{Model: m, Images: images}, Request{Kind: docgen.Pptx, Topic: "x", Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	imageSlides := 0
	for _, s := range res.Spec.Pptx.Slides {
		if s.Layout == docgen.LayoutImage {
			imageSlides++
		}
	}
	if imageSlides != 1 {
		t.Fatalf("image slides = %d, want 1 (budget len(slides)/2=1)", imageSlides)
	}
}

func TestGenerateDocxValidPlanAndFill(t *testing.T) {
	plan := map[string]any{"title": "План", "sections": []map[string]any{
		{"type": "heading", "topic": "intro"},
		{"type": "bullet_list", "topic": "steps"},
	}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", map[string]any{"level": 1, "text": "Введение"}),
		toolResp("doc_fill", map[string]any{"items": []string{"Шаг 1", "Шаг 2"}}),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Docx, Topic: "План", Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Spec.Docx.Blocks) != 2 || res.Spec.Docx.Blocks[0].Type != docgen.BlockHeading || res.Spec.Docx.Blocks[1].Type != docgen.BlockBullets {
		t.Fatalf("blocks = %+v", res.Spec.Docx.Blocks)
	}
}

func TestGenerateXlsxValidPlanAndFill(t *testing.T) {
	plan := map[string]any{"title": "Бюджет", "sheets": []map[string]any{
		{"name": "Траты", "topic": "поездка", "columns": []map[string]any{
			{"name": "Категория", "type": "text"}, {"name": "Сумма", "type": "money_kzt"}}},
	}}
	fill := map[string]any{"rows": [][]any{{"Билеты", 50000}, {"Отель", 80000}}, "totals": []any{"Итого", "=SUM(B2:B3)"}}
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", fill),
	}}
	res, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Xlsx, Topic: "Бюджет", Size: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Spec.Xlsx.Sheets) != 1 || len(res.Spec.Xlsx.Sheets[0].Rows) != 2 {
		t.Fatalf("sheets = %+v", res.Spec.Xlsx.Sheets)
	}
}

func TestGenerateXlsxRowLengthMismatchRetriesThenFails(t *testing.T) {
	plan := map[string]any{"title": "Бюджет", "sheets": []map[string]any{
		{"name": "Траты", "topic": "поездка", "columns": []map[string]any{
			{"name": "Категория", "type": "text"}, {"name": "Сумма", "type": "money_kzt"}}},
	}}
	badFill := map[string]any{"rows": [][]any{{"Билеты"}}} // missing the second column's value
	m := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", plan),
		toolResp("doc_fill", badFill),
		toolResp("doc_fill", badFill),
	}}
	_, err := Generate(context.Background(), Deps{Model: m}, Request{Kind: docgen.Xlsx, Topic: "Бюджет"})
	if err == nil {
		t.Fatal("expected an error after two row-length mismatches")
	}
}

func TestGenerateUsesFactualModelForFactualTopic(t *testing.T) {
	general := &scriptedModel{responses: []func() (*claude.Response, error){errResp(errors.New("general model must not be called"))}}
	factual := &scriptedModel{responses: []func() (*claude.Response, error){
		toolResp("doc_plan", pptxPlanJSON(1)),
		toolResp("doc_fill", pptxFillTitleJSON()),
	}}
	_, err := Generate(context.Background(), Deps{Model: general, FactualModel: factual}, Request{Kind: docgen.Pptx, Topic: "История Казахстана", Size: 1})
	if err != nil {
		t.Fatal(err)
	}
	if general.Calls() != 0 || factual.Calls() != 2 {
		t.Fatalf("general calls=%d factual calls=%d", general.Calls(), factual.Calls())
	}
}

func TestIsFactualTopicHeuristic(t *testing.T) {
	cases := map[string]bool{
		"История Казахстана":     true,
		"Наука и космос":         true,
		"План тренировок":        false,
		"Поздравление с юбилеем": false,
	}
	for topic, want := range cases {
		if got := IsFactualTopic(topic, ""); got != want {
			t.Errorf("IsFactualTopic(%q) = %v, want %v", topic, got, want)
		}
	}
}

func TestDetectLanguage(t *testing.T) {
	if detectLanguage("", "Бюджет поездки", "") != "ru" {
		t.Error("expected ru for Cyrillic topic")
	}
	if detectLanguage("", "Қазақстан тарихы", "") != "kk" {
		t.Error("expected kk for Kazakh-letter topic")
	}
	if detectLanguage("", "Moon presentation", "") != "en" {
		t.Error("expected en for Latin topic")
	}
	if detectLanguage("en", "Бюджет", "") != "en" {
		t.Error("explicit language must win over detection")
	}
}
