package docgen

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
)

// buildZip assembles an OOXML package (.docx/.pptx are both just a zip of
// XML parts) from path → content. Order matters only for [Content_Types].xml
// conventionally coming first, which most readers do not actually require;
// we still do it for Word/PowerPoint's own tooling to recognize the file
// quickly without a full directory scan.
func buildZip(order []string, files map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		content, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("ooxml: missing part %q", name)
		}
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// xmlEscape escapes text for use inside an XML element or attribute value.
func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}

const xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

// contentTypesXML and dotRelsXML are shared by docx and pptx: both package
// kinds need the package-level [Content_Types].xml and _rels/.rels, only
// the list of part-specific overrides differs.
func contentTypesXML(overrides []contentTypeOverride) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	b.WriteString(`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">`)
	b.WriteString(`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>`)
	b.WriteString(`<Default Extension="xml" ContentType="application/xml"/>`)
	b.WriteString(`<Default Extension="jpeg" ContentType="image/jpeg"/>`)
	for _, o := range overrides {
		fmt.Fprintf(&b, `<Override PartName="%s" ContentType="%s"/>`, o.Part, o.ContentType)
	}
	b.WriteString(`</Types>`)
	return b.Bytes()
}

type contentTypeOverride struct{ Part, ContentType string }

type relationship struct{ ID, Type, Target string }

func relsXML(rels []relationship) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	b.WriteString(`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for _, r := range rels {
		fmt.Fprintf(&b, `<Relationship Id="%s" Type="%s" Target="%s"/>`, r.ID, r.Type, r.Target)
	}
	b.WriteString(`</Relationships>`)
	return b.Bytes()
}

func docPropsCoreXML(title string) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	b.WriteString(`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" ` +
		`xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	fmt.Fprintf(&b, `<dc:title>%s</dc:title><dc:creator>Ziz</dc:creator><cp:lastModifiedBy>Ziz</cp:lastModifiedBy>`, xmlEscape(title))
	b.WriteString(`</cp:coreProperties>`)
	return b.Bytes()
}

func docPropsAppXML(application string) []byte {
	var b bytes.Buffer
	b.WriteString(xmlHeader)
	b.WriteString(`<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties">`)
	fmt.Fprintf(&b, `<Application>%s</Application>`, xmlEscape(application))
	b.WriteString(`</Properties>`)
	return b.Bytes()
}
