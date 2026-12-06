package sources

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

const maxDocXML = 60 << 20

// ExtractDOCX витягує текст із .docx: абзаци, заголовки (з позначкою «# »), таблиці (клітинки через « | »).
func ExtractDOCX(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: це не файл .docx (%v)", ErrInvalid, err)
	}
	var f *zip.File
	for _, x := range zr.File {
		if x.Name == "word/document.xml" {
			f = x
			break
		}
	}
	if f == nil {
		return "", fmt.Errorf("%w: у файлі немає word/document.xml", ErrInvalid)
	}
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	lr := &io.LimitedReader{R: rc, N: maxDocXML + 1}
	text, err := parseWordXML(lr)
	if lr.N <= 0 {
		return "", fmt.Errorf("%w: документ завеликий", ErrInvalid)
	}
	return text, err
}

type tableCtx struct {
	cells []string
	cur   []string // абзаци поточної клітинки
}

func parseWordXML(r io.Reader) (string, error) {
	dec := xml.NewDecoder(r)
	var out []string
	var para strings.Builder
	var heading bool
	var inT bool
	var tables []*tableCtx

	flushPara := func() {
		t := strings.TrimSpace(para.String())
		para.Reset()
		if t == "" {
			heading = false
			return
		}
		if heading {
			t = "# " + t
		}
		heading = false
		if n := len(tables); n > 0 {
			tables[n-1].cur = append(tables[n-1].cur, t)
			return
		}
		out = append(out, t)
	}

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("%w: пошкоджений XML документа", ErrInvalid)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "t":
				inT = true
			case "tab":
				para.WriteByte(' ')
			case "br", "cr":
				para.WriteByte(' ')
			case "pStyle":
				for _, a := range e.Attr {
					if a.Name.Local == "val" {
						v := strings.ToLower(a.Value)
						if strings.HasPrefix(v, "heading") || strings.HasPrefix(v, "заголов") || v == "title" {
							heading = true
						}
					}
				}
			case "tbl":
				tables = append(tables, &tableCtx{})
			}
		case xml.CharData:
			if inT {
				para.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inT = false
			case "p":
				flushPara()
			case "tc":
				if n := len(tables); n > 0 {
					t := tables[n-1]
					t.cells = append(t.cells, strings.Join(t.cur, " "))
					t.cur = nil
				}
			case "tr":
				if n := len(tables); n > 0 {
					t := tables[n-1]
					var keep []string
					for _, c := range t.cells {
						if strings.TrimSpace(c) != "" {
							keep = append(keep, c)
						}
					}
					t.cells = nil
					if len(keep) > 0 {
						line := strings.Join(keep, " | ")
						if n > 1 {
							tables[n-2].cur = append(tables[n-2].cur, line)
						} else {
							out = append(out, line)
						}
					}
				}
			case "tbl":
				if n := len(tables); n > 0 {
					tables = tables[:n-1]
				}
			}
		}
	}
	flushPara()
	return strings.Join(out, "\n"), nil
}
