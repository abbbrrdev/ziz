// Package docread extracts plain text from a file a person named on their
// own computer (задача 46, документы по образцу: a template or a source
// document like an invoice) — pdf (reusing internal/statements' stdlib-only
// extractor), docx (its own minimal OOXML walk, stdlib only), and txt.
package docread

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/rauan/ziz/internal/statements"
)

// ExtractText extracts plain text from data, dispatching on filename's
// extension.
func ExtractText(data []byte, filename string) (string, error) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".pdf":
		return statements.ExtractText(data)
	case ".docx":
		return extractDocxText(data)
	case ".txt":
		return string(data), nil
	default:
		return "", fmt.Errorf("не умею читать текст из файлов %s", filepath.Ext(filename))
	}
}

// extractDocxText reads word/document.xml out of the .docx zip and walks
// its WordprocessingML: <w:t> elements are the actual text runs, </w:p>
// ends a paragraph (rendered as a newline) — everything else (styles,
// run properties, …) is ignored.
func extractDocxText(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("это не .docx: %w", err)
	}
	var docXML *zip.File
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			docXML = f
			break
		}
	}
	if docXML == nil {
		return "", errors.New("в .docx не нашёл word/document.xml")
	}
	rc, err := docXML.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, 50<<20))
	if err != nil {
		return "", err
	}
	return walkWordXML(raw)
}

func walkWordXML(raw []byte) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var b strings.Builder
	inText := false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("плохой XML в .docx: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local == "t" {
				inText = true
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				b.WriteString("\n")
			case "tab":
				b.WriteString("\t")
			}
		case xml.CharData:
			if inText {
				b.Write(t)
			}
		}
	}
	return strings.TrimSpace(b.String()), nil
}
