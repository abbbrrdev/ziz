//go:build soffice

package docgen

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestConvertDemoFilesToPDF is the strongest check available without a
// human: ask a real office suite to open and convert each generated file.
// LibreOffice is not installed everywhere, so this only runs when built
// with -tags soffice, and even then skips cleanly if `soffice` is not on
// PATH — "без soffice тест пропускается" (задача 30).
func TestConvertDemoFilesToPDF(t *testing.T) {
	bin, err := exec.LookPath("soffice")
	if err != nil {
		t.Skip("soffice not found on PATH; skipping real-office conversion check")
	}

	dir := t.TempDir()
	cases := []struct {
		name string
		data []byte
	}{}

	xlsx, err := RenderXlsx(demoExpensesSpec())
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name string
		data []byte
	}{"expenses.xlsx", xlsx})

	docx, err := RenderDocx(demoMonthPlanSpec(), "План на месяц")
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name string
		data []byte
	}{"plan.docx", docx})

	pptx, err := RenderPptx(demoPitchSpec(), map[string][]byte{"p1": demoPhoto(t)})
	if err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name string
		data []byte
	}{"pitch.pptx", pptx})

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := filepath.Join(dir, c.name)
			if err := os.WriteFile(in, c.data, 0o644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, "--headless", "--convert-to", "pdf", "--outdir", dir, in)
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("soffice convert failed: %v\n%s", err, out)
			}
			pdf := filepath.Join(dir, trimExt(c.name)+".pdf")
			info, err := os.Stat(pdf)
			if err != nil {
				t.Fatalf("expected %s to exist: %v", pdf, err)
			}
			if info.Size() == 0 {
				t.Fatalf("%s converted to an empty PDF", c.name)
			}
		})
	}
}

func trimExt(name string) string {
	ext := filepath.Ext(name)
	return name[:len(name)-len(ext)]
}
