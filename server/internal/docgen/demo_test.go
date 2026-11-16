package docgen

import (
	"os"
	"path/filepath"
	"testing"
)

// TestGenerateDemoFiles writes three real demo files to testdata/out (not in
// git — see .gitignore) so a human can open them in Excel/Word/PowerPoint
// and look at them directly, the same role as internal/sites/templates'
// TestGeneratePreview. Run it explicitly:
//
//	go test ./internal/docgen/... -run TestGenerateDemoFiles -v
func TestGenerateDemoFiles(t *testing.T) {
	dir := filepath.Join("testdata", "out")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	xlsx, err := RenderXlsx(demoExpensesSpec())
	if err != nil {
		t.Fatal(err)
	}
	writeDemoFile(t, dir, "Расходы за ноябрь.xlsx", xlsx)

	docx, err := RenderDocx(demoMonthPlanSpec(), "План на месяц")
	if err != nil {
		t.Fatal(err)
	}
	writeDemoFile(t, dir, "План на месяц.docx", docx)

	pptx, err := RenderPptx(demoPitchSpec(), map[string][]byte{"p1": demoPhoto(t)})
	if err != nil {
		t.Fatal(err)
	}
	writeDemoFile(t, dir, "Питч Ziz.pptx", pptx)
}

func writeDemoFile(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %s (%d KB)", path, len(data)/1024)
}
