// Package report будує прості .docx без зовнішніх залежностей (archive/zip + Open XML).
package report

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"strings"
)

// Doc — документ із послідовності блоків.
type Doc struct{ blocks []string }

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func runs(text string, bold bool, size int) string {
	var sb strings.Builder
	for i, part := range strings.Split(text, "\n") {
		if i > 0 {
			sb.WriteString(`<w:r><w:br/></w:r>`)
		}
		rpr := ""
		if bold || size > 0 {
			rpr = "<w:rPr>"
			if bold {
				rpr += "<w:b/>"
			}
			if size > 0 {
				rpr += `<w:sz w:val="` + itoa(size) + `"/>`
			}
			rpr += "</w:rPr>"
		}
		sb.WriteString(`<w:r>` + rpr + `<w:t xml:space="preserve">` + esc(part) + `</w:t></w:r>`)
	}
	return sb.String()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for n > 0 {
		d = append([]byte{byte('0' + n%10)}, d...)
		n /= 10
	}
	return string(d)
}

// Title — заголовок документа.
func (d *Doc) Title(s string) {
	d.blocks = append(d.blocks, `<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr>`+runs(s, false, 0)+`</w:p>`)
}

// Heading — заголовок розділу (рівень 1 або 2).
func (d *Doc) Heading(level int, s string) {
	st := "Heading1"
	if level == 2 {
		st = "Heading2"
	}
	d.blocks = append(d.blocks, `<w:p><w:pPr><w:pStyle w:val="`+st+`"/></w:pPr>`+runs(s, false, 0)+`</w:p>`)
}

// Para — абзац; bold — напівжирний.
func (d *Doc) Para(s string, bold bool) {
	d.blocks = append(d.blocks, `<w:p>`+runs(s, bold, 0)+`</w:p>`)
}

// Table — таблиця з рядком заголовка; widths — частки ширини (twips, сума ≈ 9600).
func (d *Doc) Table(widths []int, rows [][]string) {
	var sb strings.Builder
	sb.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/><w:tblBorders>`)
	for _, e := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		sb.WriteString(`<w:` + e + ` w:val="single" w:sz="4" w:space="0" w:color="999999"/>`)
	}
	sb.WriteString(`</w:tblBorders><w:tblCellMar><w:left w:w="80" w:type="dxa"/><w:right w:w="80" w:type="dxa"/></w:tblCellMar></w:tblPr><w:tblGrid>`)
	for _, w := range widths {
		sb.WriteString(`<w:gridCol w:w="` + itoa(w) + `"/>`)
	}
	sb.WriteString(`</w:tblGrid>`)
	for ri, row := range rows {
		sb.WriteString(`<w:tr>`)
		if ri == 0 {
			sb.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
		}
		for ci, cell := range row {
			w := 1000
			if ci < len(widths) {
				w = widths[ci]
			}
			shade := ""
			if ri == 0 {
				shade = `<w:shd w:val="clear" w:color="auto" w:fill="E8EEF4"/>`
			}
			sb.WriteString(`<w:tc><w:tcPr><w:tcW w:w="` + itoa(w) + `" w:type="dxa"/>` + shade + `</w:tcPr><w:p>` + runs(cell, ri == 0, 20) + `</w:p></w:tc>`)
		}
		sb.WriteString(`</w:tr>`)
	}
	sb.WriteString(`</w:tbl><w:p/>`)
	d.blocks = append(d.blocks, sb.String())
}

const styles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:cs="Calibri"/><w:sz w:val="22"/><w:lang w:val="uk-UA"/></w:rPr></w:rPrDefault><w:pPrDefault><w:pPr><w:spacing w:after="100"/></w:pPr></w:pPrDefault></w:docDefaults>
<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>
<w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:pPr><w:spacing w:after="200"/></w:pPr><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="280" w:after="100"/><w:outlineLvl w:val="0"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/></w:rPr></w:style>
<w:style w:type="paragraph" w:styleId="Heading2"><w:name w:val="heading 2"/><w:basedOn w:val="Normal"/><w:pPr><w:keepNext/><w:spacing w:before="200" w:after="80"/><w:outlineLvl w:val="1"/></w:pPr><w:rPr><w:b/><w:sz w:val="24"/></w:rPr></w:style>
</w:styles>`

// Bytes збирає .docx.
func (d *Doc) Bytes() ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write([]byte(body))
		return err
	}
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + strings.Join(d.blocks, "") +
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1000" w:right="1000" w:bottom="1000" w:left="1000" w:header="500" w:footer="500" w:gutter="0"/></w:sectPr></w:body></w:document>`
	files := []struct{ n, b string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`},
		{"word/_rels/document.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"word/styles.xml", styles},
		{"word/document.xml", doc},
	}
	for _, f := range files {
		if err := add(f.n, f.b); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
