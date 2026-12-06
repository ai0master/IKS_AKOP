package sources

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Table — таблиця з документа: рядки клітинок. Порожні клітинки зберігаються (на відміну від ExtractDOCX),
// об'єднані по горизонталі клітинки (gridSpan) розгортаються порожніми.
type Table [][]string

// ExtractDOCXTables повертає таблиці верхнього рівня з .docx у порядку появи. Вкладені таблиці
// входять текстом у клітинку-власницю.
func ExtractDOCXTables(data []byte) ([]Table, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: це не файл .docx (%v)", ErrInvalid, err)
	}
	var f *zip.File
	for _, x := range zr.File {
		if x.Name == "word/document.xml" {
			f = x
			break
		}
	}
	if f == nil {
		return nil, fmt.Errorf("%w: у файлі немає word/document.xml", ErrInvalid)
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	lr := &io.LimitedReader{R: rc, N: maxDocXML + 1}
	dec := xml.NewDecoder(lr)

	var (
		out    []Table
		depth  int // глибина вкладення w:tbl
		cur    Table
		row    []string
		cell   strings.Builder
		cellOK bool // чи ми всередині клітинки верхньої таблиці
		inT    bool
		span   = 1
	)
	flushCell := func() {
		t := strings.TrimSpace(strings.Join(strings.Fields(cell.String()), " "))
		row = append(row, t)
		for i := 1; i < span; i++ {
			row = append(row, "")
		}
		cell.Reset()
		span = 1
	}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: пошкоджений XML документа", ErrInvalid)
		}
		switch e := tok.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "tbl":
				depth++
				if depth == 1 {
					cur = nil
				}
			case "tr":
				if depth == 1 {
					row = nil
				}
			case "tc":
				if depth == 1 {
					cellOK = true
					cell.Reset()
					span = 1
				}
			case "gridSpan":
				if depth == 1 && cellOK {
					for _, a := range e.Attr {
						if a.Name.Local == "val" {
							if n, err := strconv.Atoi(a.Value); err == nil && n > 1 && n < 100 {
								span = n
							}
						}
					}
				}
			case "t":
				inT = true
			case "tab", "br", "cr":
				if cellOK {
					cell.WriteByte(' ')
				}
			}
		case xml.CharData:
			if inT && cellOK {
				cell.Write(e)
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inT = false
			case "p":
				if cellOK {
					cell.WriteByte(' ')
				}
			case "tc":
				if depth == 1 {
					flushCell()
					cellOK = false
				}
			case "tr":
				if depth == 1 {
					cur = append(cur, row)
					row = nil
				}
			case "tbl":
				if depth == 1 {
					out = append(out, cur)
					cur = nil
				}
				if depth > 0 {
					depth--
				}
			}
		}
	}
	if lr.N <= 0 {
		return nil, fmt.Errorf("%w: документ завеликий", ErrInvalid)
	}
	return out, nil
}
