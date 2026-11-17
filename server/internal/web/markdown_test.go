package web

import (
	"strings"
	"testing"
)

func TestRenderMarkdownHeadings(t *testing.T) {
	got := renderMarkdown("# Title\n\n## Section\n\n### Sub")
	for _, want := range []string{"<h1>Title</h1>", "<h2>Section</h2>", "<h3>Sub</h3>"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

func TestRenderMarkdownParagraphJoinsSoftLineBreaks(t *testing.T) {
	got := renderMarkdown("Первая строка\nвторая строка без пустой строки между\n\nНовый абзац")
	if !strings.Contains(got, "<p>Первая строка вторая строка без пустой строки между</p>") {
		t.Errorf("soft line break not joined: %q", got)
	}
	if !strings.Contains(got, "<p>Новый абзац</p>") {
		t.Errorf("second paragraph missing: %q", got)
	}
}

func TestRenderMarkdownList(t *testing.T) {
	got := renderMarkdown("- первый\n- второй\n* третий")
	want := "<ul>\n<li>первый</li>\n<li>второй</li>\n<li>третий</li>\n</ul>\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRenderMarkdownTable(t *testing.T) {
	src := "| A | B |\n| --- | --- |\n| 1 | 2 |\n| 3 | 4 |"
	got := renderMarkdown(src)
	if !strings.Contains(got, `<div class="table-wrap">`) {
		t.Error("table must be wrapped for horizontal scroll on mobile")
	}
	if !strings.Contains(got, "<th>A</th>") || !strings.Contains(got, "<th>B</th>") {
		t.Errorf("header cells missing: %q", got)
	}
	if !strings.Contains(got, "<td>1</td>") || !strings.Contains(got, "<td>4</td>") {
		t.Errorf("data cells missing: %q", got)
	}
	// the separator row itself must never be rendered as a data row
	if strings.Contains(got, "<td>---</td>") || strings.Contains(got, "---") {
		t.Errorf("separator row leaked into output: %q", got)
	}
}

func TestRenderMarkdownTableStopsAtBlankLine(t *testing.T) {
	src := "| A |\n| --- |\n| 1 |\n\nПосле таблицы"
	got := renderMarkdown(src)
	if !strings.Contains(got, "<p>После таблицы</p>") {
		t.Errorf("paragraph after table missing: %q", got)
	}
	if strings.Count(got, "<table>") != 1 {
		t.Errorf("expected exactly one table: %q", got)
	}
}

func TestRenderMarkdownEscapesHTML(t *testing.T) {
	got := renderMarkdown("Текст с <script>alert(1)</script> и & амперсандом")
	if strings.Contains(got, "<script>") {
		t.Fatalf("unescaped HTML leaked through: %q", got)
	}
	if !strings.Contains(got, "&lt;script&gt;") || !strings.Contains(got, "&amp; амперсандом") {
		t.Errorf("expected escaped output, got %q", got)
	}
}

func TestRenderMarkdownEscapesInsideListsAndTables(t *testing.T) {
	got := renderMarkdown("- <b>bold</b>\n\n| X |\n| --- |\n| <i>y</i> |")
	if strings.Contains(got, "<b>") || strings.Contains(got, "<i>") {
		t.Fatalf("raw HTML leaked through list/table cell: %q", got)
	}
}

func TestRenderMarkdownNotAHeadingWithoutSpace(t *testing.T) {
	// "#hashtag" is not a heading per CommonMark — must stay a paragraph.
	got := renderMarkdown("#hashtag не заголовок")
	if strings.Contains(got, "<h1>") {
		t.Errorf("должно остаться абзацем: %q", got)
	}
	if !strings.Contains(got, "<p>") {
		t.Errorf("expected a paragraph: %q", got)
	}
}
