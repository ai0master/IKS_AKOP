package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

func TestColAndName(t *testing.T) {
	for i, w := range map[int]string{0: "A", 25: "Z", 26: "AA", 701: "ZZ", 702: "AAA"} {
		if Col(i) != w {
			t.Fatalf("Col(%d)=%s, очікувалось %s", i, Col(i), w)
		}
	}
	if n := SheetName(strings.Repeat("я", 40) + "/"); len([]rune(n)) != 31 {
		t.Fatal(n)
	}
}

func TestBookIsValidZipWithWellFormedXML(t *testing.T) {
	data, err := Book{Sheets: []Sheet{
		{Name: "Докази", Widths: []float64{10, 40}, Rows: [][]any{{"Код", "Назва"}, {"1.1", "A & B <c> \x01 \"q\""}, {2, 3.5}, {true, nil}}},
		{Name: "Докази"},
	}}.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		var v struct{}
		if err := xml.Unmarshal(b, &v); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		if f.Name == "xl/workbook.xml" && !strings.Contains(string(b), `name="Докази (2)"`) {
			t.Fatalf("дубль назви аркуша не розведено: %s", b)
		}
		if f.Name == "xl/worksheets/sheet1.xml" && strings.Contains(string(b), "\x01") {
			t.Fatal("керівний символ потрапив у XML")
		}
	}
	for _, n := range []string{"[Content_Types].xml", "xl/workbook.xml", "xl/worksheets/sheet1.xml", "xl/worksheets/sheet2.xml", "xl/styles.xml"} {
		if !names[n] {
			t.Fatalf("немає %s", n)
		}
	}
}
