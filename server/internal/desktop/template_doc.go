package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"strings"

	"github.com/rauan/ziz/internal/docread"
	"github.com/rauan/ziz/internal/invoice"
)

// TemplateDocRunner is задача 46 (документы по образцу): "по образцу на
// компьютере сделай новый документ с данными из другого файла" — read a
// template and source file(s) the person named themselves, extract and
// verify facts in code (never a model's guess), write new content in the
// template's structure, and create the result as a Google Doc or a local
// .docx. agent-desktop never runs for this — no GUI automation reads
// files or types text here, it's all server-side extraction/generation
// plus two client Jobs (read_file, write_file/open_url).
//
// ErrNotTemplateTask (from Run) tells DispatchRunner this instruction
// isn't this kind of task at all — fall through to AgentDesktopRunner.
type TemplateDocRunner struct {
	LLM       LLM
	Model     string
	Generator DocGenerator
	Creator   DocCreator
	Log       *slog.Logger
}

var ErrNotTemplateTask = errors.New("не задача «документ по образцу»")

// GeneratedDoc is a new document's content, in the template's own
// structure — задача 46 п.4/5.
type GeneratedDoc struct {
	Title          string
	HeaderRight    string
	Heading        string
	Body           []string
	SignatureLeft  string
	SignatureRight string
	// TemplateOrganization is who/what the template is addressed to or
	// issued by (its own header/addressee) — used only to compare against
	// the invoice's buyer (п.4's mismatch check), never shown as-is.
	TemplateOrganization string
	// TotalAmount is the amount the generated Body actually states, for
	// the post-generation sanity check against the source invoice's own
	// total (п.4) — 0 means the generator didn't report one.
	TotalAmount float64
}

// DocGenerator writes a new document's content given the template's own
// text and the facts extracted from the source file(s) — задача 46 п.4.
// The real implementation (internal/app) runs one model call with these
// facts and nothing else — no history, no other tools, same spirit as
// Agent.IsolatedAnswer (round 4) but even narrower.
type DocGenerator interface {
	Generate(ctx context.Context, templateText string, facts map[string]any) (GeneratedDoc, error)
}

// DocCreator actually creates the output document — задача 46 п.5: a
// Google Doc through the owner's connected account when possible,
// otherwise a .docx. templateData/templateName (the original template
// file, as read in Run) let CreateDocxBytes clone the template's own
// styles when it's itself a .docx, or approximate a PDF template's layout
// (header right, title centered, signatures tabbed right) otherwise.
type DocCreator interface {
	// CreateGoogleDoc returns the new document's URL.
	CreateGoogleDoc(ctx context.Context, owner string, doc GeneratedDoc) (url string, err error)
	CreateDocxBytes(doc GeneratedDoc, templateData []byte, templateName string) ([]byte, error)
}

// defaultVATRatePercent mirrors internal/invoice's own default — percent,
// not a fraction (16, not 0.16) — used only when an invoice doesn't state
// its own rate.
const defaultVATRatePercent = 12

func (t *TemplateDocRunner) Run(ctx context.Context, instruction string, dev Hands, info Info) (string, error) {
	// задача 46 доводка round 2 п.3: classify on the person's own original
	// words (info.RawText), never on instruction — instruction may already
	// be a rewritten GUI plan (history glued on, or worse, a delegate-
	// shaped instruction) that no longer resembles what was actually
	// asked. Falls back to instruction only for callers that never set
	// RawText at all (keeps old callers/tests working).
	classifyText := instruction
	if strings.TrimSpace(info.RawText) != "" {
		classifyText = info.RawText
	}
	plan, reason := t.classify(ctx, classifyText)
	if t.Log != nil {
		t.Log.Info("desktop: template", "matched", plan.IsTemplateTask,
			"template_file", plan.TemplateFile, "source_files", plan.SourceFiles, "reason", reason)
	}
	if !plan.IsTemplateTask {
		return "", ErrNotTemplateTask
	}
	if strings.TrimSpace(plan.TemplateFile) == "" || len(plan.SourceFiles) == 0 {
		return "", errors.New("не понял, какой файл-образец и какой файл с данными использовать — назови оба точнее")
	}

	templateData, templateName, err := readOneFile(ctx, dev, plan.TemplateFile)
	if err != nil {
		return "", err
	}
	templateText, err := docread.ExtractText(templateData, templateName)
	if err != nil {
		return "", fmt.Errorf("не смог прочитать образец «%s»: %w", templateName, err)
	}

	facts, inv, haveInvoice, err := t.gatherFacts(ctx, dev, plan.SourceFiles)
	if err != nil {
		return "", err
	}

	if t.Generator == nil {
		return "", errors.New("подготовка документов по образцу не настроена на сервере")
	}
	gen, err := t.Generator.Generate(ctx, templateText, facts)
	if err != nil {
		return "", fmt.Errorf("не смог подготовить текст документа: %w", err)
	}

	// задача 46 п.4: сумма в сгенерированном тексте должна совпадать с
	// суммой из счёта — иначе не создавать документ. A 0 from the
	// generator counts as a mismatch too (when we actually had a real
	// total to check against) — the answer is supposed to state the sum
	// (п.6's example), so a missing figure is itself a problem, not a
	// pass-through case.
	if haveInvoice && inv.Total > 0 && !amountsMatch(gen.TotalAmount, inv.Total) {
		return "", fmt.Errorf("сумма в сгенерированном тексте (%.2f) не совпадает со счётом (%.2f) — документ не создан", gen.TotalAmount, inv.Total)
	}

	// задача 46 п.4: покупатель в счёте ≠ организация в образце — спросить.
	if haveInvoice && inv.Buyer != "" && gen.TemplateOrganization != "" &&
		!invoice.BuyerMatchesOrganization(inv.Buyer, gen.TemplateOrganization) {
		res, cerr := dev.Do(ctx, Job{Kind: "confirm", Text: fmt.Sprintf(
			"Покупатель в счёте — «%s», а образец — для «%s». Это разные организации. Всё равно создать документ?",
			inv.Buyer, gen.TemplateOrganization)})
		if cerr != nil {
			return "", cerr
		}
		if !res.OK {
			return "Остановился: покупатель в счёте не совпадает с организацией в образце.", nil
		}
	}

	url, docxFallback, err := t.create(ctx, dev, info, plan.Output, gen, templateData, templateName)
	if err != nil {
		return "", err
	}
	answer := finalAnswer(gen, inv, haveInvoice, docxFallback)
	if url != "" {
		_, _ = dev.Do(ctx, Job{Kind: "open_url", URL: url}) // best effort; the text answer stands either way
	}
	return answer, nil
}

// gatherFacts reads every named source file, extracts its text, and tries
// to parse it as a счёт на оплату (задача 46 п.3) — facts carries
// whatever was extracted for the generator, invoice-shaped or not.
// gatherFacts reads every named source file and extracts its structured
// facts — задача 46 доводка п.2: a hybrid extraction. The primary path is
// one isolated model call (invoice.ExtractWithModel — real layouts, a
// multi-line table or a label with its value on the next line, defeat any
// fixed regex); the regex parser (invoice.ParseText) runs too, purely as
// an additional cross-check — if it also found a total and it disagrees
// with the model's, that itself is a reason to stop, not something to
// silently prefer one over the other on. Either way, the result is then
// validated in code — arithmetic, VAT, and that every number the model
// claimed actually appears in the source text — before it's trusted.
func (t *TemplateDocRunner) gatherFacts(ctx context.Context, dev Hands, names []string) (facts map[string]any, inv invoice.Invoice, haveInvoice bool, err error) {
	facts = map[string]any{}
	var allText strings.Builder
	for _, name := range names {
		data, fname, ferr := readOneFile(ctx, dev, name)
		if ferr != nil {
			return nil, invoice.Invoice{}, false, ferr
		}
		text, terr := docread.ExtractText(data, fname)
		if terr != nil {
			return nil, invoice.Invoice{}, false, fmt.Errorf("не смог прочитать «%s»: %w", fname, terr)
		}
		allText.WriteString(text)
		allText.WriteString("\n")
	}
	sourceText := allText.String()
	facts["source_text"] = sourceText

	modelInv, merr := invoice.ExtractWithModel(ctx, t.LLM, t.Model, sourceText)
	switch {
	case merr == nil:
		inv, haveInvoice = modelInv, true
	default:
		// The model call itself failed (network/API error, or it simply
		// found nothing invoice-shaped) — fall back to the regex parser
		// alone rather than treat this as fatal; a document_from_template
		// task whose source isn't an invoice at all (a plain text source,
		// say) is still legitimate.
		if regexInv, rerr := invoice.ParseText(sourceText); rerr == nil {
			inv, haveInvoice = regexInv, true
		}
	}
	if !haveInvoice {
		return facts, inv, false, nil
	}

	if errs := invoice.CheckLineArithmetic(inv.Items); len(errs) > 0 {
		msgs := make([]string, len(errs))
		for i, e := range errs {
			msgs[i] = e.Error()
		}
		return nil, invoice.Invoice{}, false, fmt.Errorf("в счёте не сходится арифметика: %s", strings.Join(msgs, "; "))
	}
	if cerr := invoice.CheckTotal(inv); cerr != nil {
		return nil, invoice.Invoice{}, false, fmt.Errorf("в счёте не сходится итоговая сумма: %w", cerr)
	}
	if verr := invoice.CheckVAT(inv.Total, inv.VAT, inv.VATRate); verr != nil {
		return nil, invoice.Invoice{}, false, verr
	}
	if nerr := invoice.CheckNumbersInText(inv, sourceText); nerr != nil {
		return nil, invoice.Invoice{}, false, nerr
	}
	// The regex cross-check: only applied when it also found something,
	// and only on Total — a disagreement there is the single clearest
	// signal of a model mistake (задача 46 доводка: "не как единственный
	// источник").
	if merr == nil {
		if regexInv, rerr := invoice.ParseText(sourceText); rerr == nil && regexInv.Total > 0 {
			if math.Abs(regexInv.Total-inv.Total) > 0.02 {
				return nil, invoice.Invoice{}, false, fmt.Errorf(
					"модель и регулярная сверка расходятся в итоговой сумме (%.2f против %.2f) — не создаю документ",
					inv.Total, regexInv.Total)
			}
		}
	}

	inv.EnsureVAT(defaultVATRatePercent)
	inv.EnsureTotalInWords()
	facts["supplier"] = inv.Supplier
	facts["supplier_bin"] = inv.SupplierBIN
	facts["buyer"] = inv.Buyer
	facts["buyer_bin"] = inv.BuyerBIN
	facts["number"] = inv.Number
	facts["date"] = inv.Date
	facts["total"] = inv.Total
	facts["vat"] = inv.VAT
	facts["vat_rate"] = inv.VATRate
	facts["total_in_words"] = inv.TotalInWords
	var items []map[string]any
	for _, it := range inv.Items {
		items = append(items, map[string]any{"name": it.Name, "qty": it.Qty, "unit": it.Unit, "price": it.Price, "sum": it.Sum})
	}
	facts["items"] = items
	return facts, inv, true, nil
}

// readOneFile sends one read_file Job and turns its result into bytes+name
// — or a clear error, including the "ask again" case (задача 46 п.1) when
// the name matched more than one file.
func readOneFile(ctx context.Context, dev Hands, query string) (data []byte, name string, err error) {
	res, err := dev.Do(ctx, Job{Kind: "read_file", FileQuery: query})
	if err != nil {
		return nil, "", err
	}
	if len(res.FileCandidates) > 0 {
		names := make([]string, len(res.FileCandidates))
		for i, c := range res.FileCandidates {
			names[i] = c.Name
		}
		return nil, "", fmt.Errorf("нашёл несколько файлов для «%s»: %s — уточни, какой именно", query, strings.Join(names, ", "))
	}
	if res.FileData == "" {
		return nil, "", fmt.Errorf("не нашёл файл «%s»", query)
	}
	data, derr := base64.StdEncoding.DecodeString(res.FileData)
	if derr != nil {
		return nil, "", fmt.Errorf("битые данные файла «%s»", query)
	}
	return data, res.FileName, nil
}

// create tries Google Docs first (unless docx was explicitly requested),
// falling back to a local .docx on the computer's own Desktop — задача 46
// п.5. usedDocxFallback is true only when that fallback actually ran.
func (t *TemplateDocRunner) create(ctx context.Context, dev Hands, info Info, output string, gen GeneratedDoc, templateData []byte, templateName string) (url string, usedDocxFallback bool, err error) {
	if t.Creator == nil {
		return "", false, errors.New("создание документов не настроено на сервере")
	}
	if output != "docx" {
		if u, cerr := t.Creator.CreateGoogleDoc(ctx, info.Owner, gen); cerr == nil && u != "" {
			return u, false, nil
		}
	}
	data, derr := t.Creator.CreateDocxBytes(gen, templateData, templateName)
	if derr != nil {
		return "", false, derr
	}
	name := safeFileName(gen.Title) + ".docx"
	if _, werr := dev.Do(ctx, Job{Kind: "write_file", FileName: name, FileData: base64.StdEncoding.EncodeToString(data)}); werr != nil {
		return "", false, fmt.Errorf("не смог сохранить файл: %w", werr)
	}
	return "", true, nil
}

func amountsMatch(generated, want float64) bool {
	return generated != 0 && math.Abs(generated-want) < 0.02
}

// finalAnswer is задача 46 п.6's island message shape: "Готово: <заголовок>
// — <о чём>, <сумма> ₸".
func finalAnswer(gen GeneratedDoc, inv invoice.Invoice, haveInvoice, docxFallback bool) string {
	heading := gen.Heading
	if heading == "" {
		heading = gen.Title
	}
	answer := "Готово: " + heading
	if len(gen.Body) > 0 {
		answer += " — " + firstLine(gen.Body[0])
	}
	if haveInvoice && inv.Total > 0 {
		answer += fmt.Sprintf(", %.0f ₸", inv.Total)
	}
	if docxFallback {
		answer += ". Google Docs не подключён — положил .docx на рабочий стол."
	}
	return answer
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSuffix(strings.TrimSpace(s), ".")
}

// safeFileName keeps a generated title usable as a filename — strips
// characters that are illegal (Windows) or just awkward (/, :) on either
// client OS.
func safeFileName(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "Документ"
	}
	r := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-")
	return r.Replace(title)
}
