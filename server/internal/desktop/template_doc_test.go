package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

// fixturesDir holds the real invoice/memo this task was calibrated
// against — see docs/tasks/46-fixtures/README.md.
const fixturesDir = "../../../docs/tasks/46-fixtures/"

func readRealFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(fixturesDir + name)
	if err != nil {
		t.Fatalf("missing fixture %s (see docs/tasks/46-fixtures/README.md): %v", name, err)
	}
	return data
}

// fakeTemplateHands answers read_file/write_file/confirm/open_url Jobs
// from a small in-memory table, for TemplateDocRunner tests — it never
// touches a real filesystem or client.
type fakeTemplateHands struct {
	files     map[string]fakeFile
	confirmOK bool
	jobs      []Job
}

type fakeFile struct {
	name       string
	data       []byte
	candidates []FileCandidate
}

func (h *fakeTemplateHands) Do(_ context.Context, j Job) (Result, error) {
	h.jobs = append(h.jobs, j)
	switch j.Kind {
	case "read_file":
		f, ok := h.files[j.FileQuery]
		if !ok {
			return Result{}, errors.New("не нашёл файл «" + j.FileQuery + "»")
		}
		if len(f.candidates) > 0 {
			return Result{OK: true, FileCandidates: f.candidates}, nil
		}
		return Result{OK: true, FileName: f.name, FileData: base64.StdEncoding.EncodeToString(f.data)}, nil
	case "confirm":
		return Result{OK: h.confirmOK}, nil
	default: // write_file, open_url
		return Result{OK: true}, nil
	}
}

type fakeGenerator struct {
	doc             GeneratedDoc
	err             error
	calls           int
	gotFacts        map[string]any
	gotTemplateText string
}

func (f *fakeGenerator) Generate(_ context.Context, templateText string, facts map[string]any) (GeneratedDoc, error) {
	f.calls++
	f.gotTemplateText, f.gotFacts = templateText, facts
	return f.doc, f.err
}

type fakeCreator struct {
	googleURL              string
	googleErr              error
	docxBytes              []byte
	docxErr                error
	googleCalls, docxCalls int
}

func (f *fakeCreator) CreateGoogleDoc(_ context.Context, _ string, _ GeneratedDoc) (string, error) {
	f.googleCalls++
	return f.googleURL, f.googleErr
}

func (f *fakeCreator) CreateDocxBytes(_ GeneratedDoc, _ []byte, _ string) ([]byte, error) {
	f.docxCalls++
	return f.docxBytes, f.docxErr
}

func templatePlanResp(isTemplate bool, templateFile string, sourceFiles []string, output string) *claude.Response {
	args, _ := json.Marshal(TemplatePlan{IsTemplateTask: isTemplate, TemplateFile: templateFile, SourceFiles: sourceFiles, Output: output})
	return toolCallResp("p", "template_plan", string(args))
}

const sampleInvoiceTXT = `Счёт на оплату № 145 от 12.11.2026
Поставщик: ТОО "Альфа Снаб"
Покупатель: ТОО "Бета Трейд"

1 Заправка картриджа для принтера 5 4500.00 22500.00

Итого: 22500.00
Сумма прописью: Двадцать две тысячи пятьсот тенге 00 тиын`

// TestTemplateDocRunnerNotATemplateTask: an ordinary computer-control
// instruction must fall straight through — no file reads, no generator,
// no creator — so DispatchRunner can hand it to AgentDesktopRunner.
func TestTemplateDocRunnerNotATemplateTask(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{templatePlanResp(false, "", nil, "")}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{}}
	gen := &fakeGenerator{}
	cre := &fakeCreator{}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	_, err := r.Run(context.Background(), "открой YouTube", hands, Info{})
	if !errors.Is(err, ErrNotTemplateTask) {
		t.Fatalf("err = %v, want ErrNotTemplateTask", err)
	}
	if len(hands.jobs) != 0 || gen.calls != 0 || cre.googleCalls != 0 {
		t.Fatalf("touched the device/generator/creator for a non-template task: jobs=%v gen=%d cre=%d", hands.jobs, gen.calls, cre.googleCalls)
	}
}

// TestTemplateDocRunnerClassifiesOnRawTextNotInstruction is задача 46
// доводка round 2 п.3: a live test showed the classifier was given a
// rewritten GUI instruction (history glued on, and in that case a
// delegate-shaped plan naming another app) instead of the person's own
// original words — it never recognized a real document_from_template
// request. Run must classify on info.RawText, and always log the decision
// regardless of outcome.
func TestTemplateDocRunnerClassifiesOnRawTextNotInstruction(t *testing.T) {
	const raw = `Мне писали счет на оплату. Нужно сделать сюжетную записку. На рабочем столе есть файл служебка-пример. Сделай по нему новую служебку по файлу «Счет на оплату» в Google Docs.`
	const rewritten = `Недавний разговор на этом компьютере...\nЗадача сейчас: В текущем окне Claude вставь в поле «Ответить» и отправь этот запрос: «` + raw + `»`

	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "служебка-пример", []string{"Счет на оплату"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{}}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: &fakeGenerator{}, Creator: &fakeCreator{}}

	// The template/source files aren't set up, so this will fail later —
	// what matters here is only that it got PAST classification as a
	// template task, proving RawText (not the rewritten instruction) was
	// what got classified.
	_, err := r.Run(context.Background(), rewritten, hands, Info{RawText: raw})
	if errors.Is(err, ErrNotTemplateTask) {
		t.Fatal("classified on the rewritten instruction, not info.RawText — must recognize the template task")
	}
	if len(llm.requests) == 0 {
		t.Fatal("classify never called the model")
	}
	sent := string(llm.requests[0].Messages[0].Content[0].Text)
	if !strings.Contains(sent, "служебка-пример") || strings.Contains(sent, "Claude") {
		t.Fatalf("classify was sent %q, want the raw text, not the rewritten instruction", sent)
	}
}

// TestTemplateDocRunnerLogsDecisionEvenWhenNotMatched is задача 46 доводка
// round 2 п.3: the classifier's decision must always be logged, including
// why it said no — not only on a match.
func TestTemplateDocRunnerLogsDecisionEvenWhenNotMatched(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{templatePlanResp(false, "", nil, "")}}
	var buf strings.Builder
	log := slog.New(slog.NewTextHandler(&buf, nil))
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Log: log}
	_, err := r.Run(context.Background(), "открой YouTube", &fakeTemplateHands{}, Info{RawText: "открой YouTube"})
	if !errors.Is(err, ErrNotTemplateTask) {
		t.Fatalf("err = %v", err)
	}
	got := buf.String()
	if !strings.Contains(got, "desktop: template") || !strings.Contains(got, "matched=false") {
		t.Fatalf("log = %q, want a logged non-match decision", got)
	}
}

// TestTemplateDocRunnerEndToEndGoogleDocs is задача 46's live-test
// scenario: a template + an invoice, generated into a Google Doc.
func TestTemplateDocRunnerEndToEndGoogleDocs(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт на оплату"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка пример": {name: "Служебка пример.txt", data: []byte("ОБРАЗЕЦ СЛУЖЕБНОЙ ЗАПИСКИ\nГенеральному директору ТОО \"Ромашка\"\nПрошу заправить картриджи.")},
		"Счёт на оплату":  {name: "Счёт на оплату.txt", data: []byte(sampleInvoiceTXT)},
	}}
	gen := &fakeGenerator{doc: GeneratedDoc{
		Title: "Служебная записка", Heading: "СЛУЖЕБНАЯ ЗАПИСКА",
		HeaderRight:          "Генеральному директору ТОО \"Ромашка\"",
		Body:                 []string{"Прошу организовать регенерацию 5 картриджей HP 106 на сумму 22500 тенге."},
		TemplateOrganization: "ТОО \"Бета Трейд\"", // matches the invoice's buyer on purpose
		TotalAmount:          22500,
	}}
	cre := &fakeCreator{googleURL: "https://docs.google.com/document/d/abc/edit"}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}

	got, err := r.Run(context.Background(), `на рабочем столе есть "Служебка пример" — по нему сделай новую служебную записку в Google Docs по "Счёт на оплату"`,
		hands, Info{Owner: "tg:1"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "СЛУЖЕБНАЯ ЗАПИСКА") || !strings.Contains(got, "регенерацию") || !strings.Contains(got, "22500 ₸") {
		t.Fatalf("answer = %q", got)
	}
	if cre.googleCalls != 1 || cre.docxCalls != 0 {
		t.Fatalf("googleCalls=%d docxCalls=%d, want 1/0", cre.googleCalls, cre.docxCalls)
	}
	// the generator must have received the invoice's own verified facts,
	// not raw text alone.
	if gen.gotFacts["total"] != 22500.0 {
		t.Fatalf("facts[total] = %v, want 22500", gen.gotFacts["total"])
	}
	if gen.gotFacts["buyer"] != `ТОО "Бета Трейд"` {
		t.Fatalf("facts[buyer] = %v", gen.gotFacts["buyer"])
	}
	var sawOpenURL bool
	for _, j := range hands.jobs {
		if j.Kind == "open_url" && j.URL == cre.googleURL {
			sawOpenURL = true
		}
		if j.Kind == "confirm" {
			t.Fatal("buyer matches the template's organization — must not ask for confirmation")
		}
	}
	if !sawOpenURL {
		t.Fatal("expected an open_url job for the created Google Doc")
	}
}

// TestTemplateDocRunnerArithmeticMismatchAborts is задача 46 п.3: a line
// that doesn't add up must stop before any generation/creation happens.
func TestTemplateDocRunnerArithmeticMismatchAborts(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт"}, "google_docs"),
	}}
	broken := strings.Replace(sampleInvoiceTXT, "22500.00\n\nИтого", "20000.00\n\nИтого", 1)
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка пример": {name: "x.txt", data: []byte("образец")},
		"Счёт":            {name: "y.txt", data: []byte(broken)},
	}}
	gen := &fakeGenerator{}
	cre := &fakeCreator{}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	_, err := r.Run(context.Background(), "x", hands, Info{})
	if err == nil || !strings.Contains(err.Error(), "арифметика") {
		t.Fatalf("err = %v, want an arithmetic-mismatch error", err)
	}
	if gen.calls != 0 || cre.googleCalls != 0 {
		t.Fatal("generation/creation must never run after a failed arithmetic check")
	}
}

// TestTemplateDocRunnerGeneratedAmountMismatchAbortsBeforeCreate is задача
// 46 п.4: if the generated text's own stated amount doesn't match the
// invoice, the document must not be created.
func TestTemplateDocRunnerGeneratedAmountMismatchAbortsBeforeCreate(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка пример": {name: "x.txt", data: []byte("образец")},
		"Счёт":            {name: "y.txt", data: []byte(sampleInvoiceTXT)},
	}}
	gen := &fakeGenerator{doc: GeneratedDoc{Heading: "Служебка", Body: []string{"текст"}, TotalAmount: 99999}}
	cre := &fakeCreator{googleURL: "https://x"}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	_, err := r.Run(context.Background(), "x", hands, Info{})
	if err == nil || !strings.Contains(err.Error(), "не совпадает со счётом") {
		t.Fatalf("err = %v, want an amount-mismatch error", err)
	}
	if cre.googleCalls != 0 || cre.docxCalls != 0 {
		t.Fatal("must never create the document when the generated amount is wrong")
	}
}

// TestTemplateDocRunnerBuyerMismatchAsksConfirm is задача 46 п.4.
func TestTemplateDocRunnerBuyerMismatchAsksConfirm(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{confirmOK: false, files: map[string]fakeFile{
		"Служебка пример": {name: "x.txt", data: []byte("образец")},
		"Счёт":            {name: "y.txt", data: []byte(sampleInvoiceTXT)},
	}}
	gen := &fakeGenerator{doc: GeneratedDoc{
		Heading: "Служебка", Body: []string{"текст"}, TotalAmount: 22500,
		TemplateOrganization: "ТОО Совсем Другая Компания",
	}}
	cre := &fakeCreator{googleURL: "https://x"}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	got, err := r.Run(context.Background(), "x", hands, Info{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Остановился") {
		t.Fatalf("got = %q, want a decline-stop message", got)
	}
	var sawConfirm bool
	for _, j := range hands.jobs {
		if j.Kind == "confirm" {
			sawConfirm = true
		}
	}
	if !sawConfirm {
		t.Fatal("expected a confirm job for the buyer/organization mismatch")
	}
	if cre.googleCalls != 0 {
		t.Fatal("must not create the document after a declined mismatch confirm")
	}
}

// TestTemplateDocRunnerAmbiguousFileAsksAgain is задача 46 п.1: several
// plausible files must not be guessed at.
func TestTemplateDocRunnerAmbiguousFileAsksAgain(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка", []string{"Счёт"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка": {candidates: []FileCandidate{{Name: "Служебка пример.docx", Size: 100}, {Name: "Служебка старая.docx", Size: 200}}},
	}}
	gen := &fakeGenerator{}
	cre := &fakeCreator{}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	_, err := r.Run(context.Background(), "x", hands, Info{})
	if err == nil || !strings.Contains(err.Error(), "несколько файлов") {
		t.Fatalf("err = %v, want an ask-again message naming the candidates", err)
	}
	if gen.calls != 0 {
		t.Fatal("must not generate anything while the file is still ambiguous")
	}
}

// TestTemplateDocRunnerFallsBackToDocxWhenGoogleFails is задача 46 п.5.
func TestTemplateDocRunnerFallsBackToDocxWhenGoogleFails(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт"}, "google_docs"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка пример": {name: "x.txt", data: []byte("образец")},
		"Счёт":            {name: "y.txt", data: []byte(sampleInvoiceTXT)},
	}}
	gen := &fakeGenerator{doc: GeneratedDoc{Title: "Служебка", Heading: "Служебка", Body: []string{"текст"}, TotalAmount: 22500}}
	cre := &fakeCreator{googleErr: errors.New("Google: insufficient scope"), docxBytes: []byte("fake docx")}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}
	got, err := r.Run(context.Background(), "x", hands, Info{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "рабочий стол") {
		t.Fatalf("answer = %q, want it to mention the Desktop fallback", got)
	}
	if cre.docxCalls != 1 {
		t.Fatalf("docxCalls = %d, want 1", cre.docxCalls)
	}
	var sawWriteFile bool
	for _, j := range hands.jobs {
		if j.Kind == "write_file" {
			sawWriteFile = true
			if j.FileData == "" {
				t.Fatal("write_file sent with no data")
			}
		}
	}
	if !sawWriteFile {
		t.Fatal("expected a write_file job")
	}
}

// TestTemplateDocRunnerRealFixturesBuyerMismatchAsksConfirm is задача 46
// доводка п.3: on the real fixtures, the invoice's buyer (ТОО "SPM-25")
// doesn't match the memo template's own organization (ТОО «Ботестамыр»)
// — this must ask, not silently generate the wrong document. The model's
// invoice-extraction call is left unanswered (fakeLLM's queue has only
// the plan response) so gatherFacts falls back to the regex cross-check,
// which this round calibrated against this exact real PDF.
func TestTemplateDocRunnerRealFixturesBuyerMismatchAsksConfirm(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт на оплату"}, "docx"),
	}}
	hands := &fakeTemplateHands{confirmOK: false, files: map[string]fakeFile{
		"Служебка пример": {name: "memo-example.pdf", data: readRealFixture(t, "memo-example.pdf")},
		"Счёт на оплату":  {name: "invoice-1-13851.pdf", data: readRealFixture(t, "invoice-1-13851.pdf")},
	}}
	gen := &fakeGenerator{doc: GeneratedDoc{
		Heading: "СЛУЖЕБНАЯ ЗАПИСКА", Body: []string{"регенерация 5 картриджей HP 106 на общую сумму 22 500 тенге"},
		TotalAmount: 22500, TemplateOrganization: "ТОО «Ботестамыр»", // what a real model would read off the memo's own header
	}}
	cre := &fakeCreator{}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}

	got, err := r.Run(context.Background(),
		`на рабочем столе есть "Служебка пример" — по нему сделай новую служебную записку по "Счёт на оплату"`,
		hands, Info{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "Остановился") {
		t.Fatalf("got = %q, want a decline-stop message", got)
	}
	var sawConfirm bool
	for _, j := range hands.jobs {
		if j.Kind == "confirm" {
			sawConfirm = true
			if !strings.Contains(j.Text, "SPM-25") || !strings.Contains(j.Text, "Ботестамыр") {
				t.Fatalf("confirm text = %q, want it to name both organizations", j.Text)
			}
		}
	}
	if !sawConfirm {
		t.Fatal("expected a confirm job for the buyer/organization mismatch")
	}
	if cre.docxCalls != 0 || cre.googleCalls != 0 {
		t.Fatal("must not create the document after a declined mismatch confirm")
	}
	// the extracted buyer really is "SPM-25" — otherwise this test would
	// just be asserting a mismatch against a generator fixture typo, not
	// against the real invoice's own data.
	if gen.gotFacts["buyer"] == nil || !strings.Contains(gen.gotFacts["buyer"].(string), "SPM-25") {
		t.Fatalf("facts[buyer] = %v, want it to mention SPM-25 (from the real invoice)", gen.gotFacts["buyer"])
	}
}

// TestTemplateDocRunnerRealFixturesGoldenAnswer is задача 46 доводка п.4's
// exact expected wording, end to end against the real fixtures (buyer
// matched on purpose this time, so creation actually proceeds).
func TestTemplateDocRunnerRealFixturesGoldenAnswer(t *testing.T) {
	llm := &fakeLLM{responses: []*claude.Response{
		templatePlanResp(true, "Служебка пример", []string{"Счёт на оплату"}, "docx"),
	}}
	hands := &fakeTemplateHands{files: map[string]fakeFile{
		"Служебка пример": {name: "memo-example.pdf", data: readRealFixture(t, "memo-example.pdf")},
		"Счёт на оплату":  {name: "invoice-1-13851.pdf", data: readRealFixture(t, "invoice-1-13851.pdf")},
	}}
	const wantBody = "регенерация 5 картриджей HP 106 на общую сумму 22 500 (двадцать две тысячи пятьсот) тенге, в том числе НДС — 3 103,45 тенге"
	const wantTotalLine = "Итого: 22 500 (двадцать две тысячи пятьсот) тенге"
	gen := &fakeGenerator{doc: GeneratedDoc{
		Heading: "СЛУЖЕБНАЯ ЗАПИСКА", Body: []string{wantBody, wantTotalLine},
		TotalAmount: 22500, TemplateOrganization: `ТОО "SPM-25"`, // matched on purpose
	}}
	cre := &fakeCreator{docxBytes: []byte("fake docx")}
	r := &TemplateDocRunner{LLM: llm, Model: "test-model", Generator: gen, Creator: cre}

	got, err := r.Run(context.Background(),
		`на рабочем столе есть "Служебка пример" — по нему сделай новую служебную записку по "Счёт на оплату"`,
		hands, Info{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "СЛУЖЕБНАЯ ЗАПИСКА") || !strings.Contains(got, "регенерация 5 картриджей HP 106") || !strings.Contains(got, "22500 ₸") {
		t.Fatalf("answer = %q", got)
	}
	if cre.docxCalls != 1 {
		t.Fatalf("docxCalls = %d, want 1", cre.docxCalls)
	}
}
