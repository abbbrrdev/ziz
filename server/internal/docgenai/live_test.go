//go:build docgen_live

package docgenai

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/docgen"
	"github.com/rauan/ziz/internal/openai"
)

// liveModel builds a real cloud client from the environment — OPENAI_API_KEY
// + ZIZ_MODEL (the same variable names config.go reads from .env), never
// printed. Local Qwen is not exercised here: see
// docs/tasks/30b-doc-generate.md's measurements for why (CPU "thinking" that
// does not respect /no_think/think:false makes a local run take minutes and
// frequently never reach valid JSON — not worth a flaky live test).
func liveModel(t *testing.T) Model {
	t.Helper()
	key := os.Getenv("OPENAI_API_KEY")
	model := os.Getenv("ZIZ_MODEL")
	if key == "" || model == "" {
		t.Skip("set OPENAI_API_KEY and ZIZ_MODEL to run this live demo (see docs/tasks/30b-doc-generate.md)")
	}
	return openai.New(key, model, "low")
}

// TestLiveDemoFiles runs the real plan→fill→render pipeline for the three
// scenarios задача 30b asks for and writes them to testdata/out/ (gitignored)
// — not asserting on content (a live model's wording varies), just that a
// real, valid Office file comes out the other end.
func TestLiveDemoFiles(t *testing.T) {
	model := liveModel(t)
	outDir := filepath.Join("testdata", "out")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		req  Request
	}{
		{"moon.pptx", Request{Kind: docgen.Pptx, Topic: "Луна", Size: 8, Language: "ru"}},
		{"workout-plan.docx", Request{Kind: docgen.Docx, Topic: "План тренировок на месяц", Size: 6, Language: "ru"}},
		{"almaty-trip-budget.xlsx", Request{Kind: docgen.Xlsx, Topic: "Бюджет поездки в Алматы", Size: 10, Language: "ru"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			start := time.Now()
			res, err := Generate(ctx, Deps{Model: model}, c.req)
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("generate: %v (after %s)", err, elapsed)
			}
			t.Logf("%s: generated in %s, title=%q", c.name, elapsed, res.Title)

			var data []byte
			switch res.Spec.Kind {
			case docgen.Pptx:
				data, err = docgen.RenderPptx(*res.Spec.Pptx, nil)
			case docgen.Docx:
				data, err = docgen.RenderDocx(*res.Spec.Docx, res.Title)
			case docgen.Xlsx:
				data, err = docgen.RenderXlsx(*res.Spec.Xlsx)
			}
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			path := filepath.Join(outDir, c.name)
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: wrote %d bytes to %s", c.name, len(data), path)
		})
	}
}
