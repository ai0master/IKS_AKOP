package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func docxWithTable(rows [][]string) []byte {
	var sb strings.Builder
	sb.WriteString(`<w:tbl>`)
	for _, r := range rows {
		sb.WriteString(`<w:tr>`)
		for _, c := range r {
			sb.WriteString(`<w:tc><w:p><w:r><w:t>` + c + `</w:t></w:r></w:p></w:tc>`)
		}
		sb.WriteString(`</w:tr>`)
	}
	sb.WriteString(`</w:tbl>`)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Вступ</w:t></w:r></w:p>` + sb.String() + `</w:body></w:document>`))
	_ = zw.Close()
	return buf.Bytes()
}

func (e *env) raw(method, path string, body []byte, out any) int {
	e.t.Helper()
	code, b := e.do(method, path, body, nil)
	if out != nil {
		if err := jsonUnmarshal(b, out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	return code
}

func TestMatrixFlow(t *testing.T) {
	e := newEnv(t)
	if c := e.json("GET", "/api/matrix", nil, nil); c != 409 {
		t.Fatalf("без проєкту: %d", c)
	}
	e.json("POST", "/api/project", map[string]string{"name": "КН", "level": "B", "edboId": "1"}, nil)

	docx := docxWithTable([][]string{
		{"Код", "Компонент", "Кредити ЄКТС", "ПРН 1", "ПРН 2", "ПРН 3"},
		{"ОК 1", "Бази даних", "5", "+", "+", ""},
		{"ОК 2", "Алгоритми", "6", "", "", "+"},
		{"ВК 1", "Машинне навчання", "4", "+", "", ""},
	})
	var parsed struct {
		Candidates []struct {
			Index      int `json:"index"`
			Components int `json:"components"`
			Outcomes   int `json:"outcomes"`
		} `json:"candidates"`
	}
	if c := e.raw("POST", "/api/matrix/parse?name=op.docx", docx, &parsed); c != 200 || len(parsed.Candidates) != 1 || parsed.Candidates[0].Components != 3 || parsed.Candidates[0].Outcomes != 3 {
		t.Fatalf("parse: %d %+v", c, parsed)
	}
	if c := e.raw("POST", "/api/matrix/import?name=op.docx&pick=7", docx, nil); c != 422 {
		t.Fatalf("неіснуючий pick: %d", c)
	}
	if c := e.raw("POST", "/api/matrix/import?name=x.docx", []byte("не docx"), nil); c != 422 {
		t.Fatalf("не docx: %d", c)
	}
	var imp struct {
		View matrixView `json:"view"`
	}
	if c := e.raw("POST", "/api/matrix/import?name=op.docx", docx, &imp); c != 200 {
		t.Fatalf("import: %d", c)
	}
	v := imp.View
	if len(v.Matrix.Components) != 3 || v.Matrix.Components[2].Elective != true || v.Report.Components != 3 {
		t.Fatalf("%+v", v.Matrix)
	}
	// ПРН 2 і 3 покрито, всі покрито → без MATRIX_UNCOVERED
	for _, f := range v.Report.Findings {
		if f.Code == "MATRIX_UNCOVERED" {
			t.Fatalf("%+v", f)
		}
	}

	// джерела: РПНД для ОК 1 (збігається за ПРН не повністю) і ОК 2
	e.json("POST", "/api/sources/text", map[string]string{"name": "РПНД ОК 1 Бази даних.txt", "kind": "txt",
		"text": "Робоча програма навчальної дисципліни ОК 1 «Бази даних»\nПРН 1, ПРН 2, ПРН 3\nРекомендована література\n1. Дейт К. Введение в системы баз данных. М.: Вильямс, 2005.\n"}, nil)
	e.json("POST", "/api/sources/text", map[string]string{"name": "РПНД ОК 2 Алгоритми.txt", "kind": "txt",
		"text": "Робоча програма ОК 2 Алгоритми\nРезультати навчання: ПРН 3.\nЛітература\n1. Кормен Т. Алгоритми. Діалектика, 2019.\n"}, nil)
	var sc struct {
		View    matrixView `json:"view"`
		Scanned int        `json:"scanned"`
	}
	if c := e.json("POST", "/api/matrix/scan", nil, &sc); c != 200 || sc.Scanned != 2 {
		t.Fatalf("scan: %d %+v", c, sc.Scanned)
	}
	got := map[string]int{}
	for _, f := range sc.View.Report.Findings {
		got[f.Code]++
	}
	if got["MATRIX_MISMATCH"] != 1 || got["MATRIX_RU_LITERATURE"] != 1 || got["MATRIX_NO_RPND"] != 1 {
		t.Fatalf("знахідки: %v", got)
	}
	// ручне виправлення: РПНД ОК 1 насправді називає ПРН 1, 2 → розбіжності немає
	if c := e.json("PUT", "/api/matrix/components/%D0%9E%D0%9A1", map[string]any{"declared": "1, 2", "elective": true, "credits": 5}, nil); c != 200 {
		t.Fatalf("update: %d", c)
	}
	if c := e.json("PUT", "/api/matrix/components/%D0%9E%D0%9A1", map[string]any{"declared": "x"}, nil); c != 422 {
		t.Fatalf("некоректний список: %d", c)
	}
	if c := e.json("PUT", "/api/matrix/components/%D0%9E%D0%9A1", map[string]any{"docId": "нема"}, nil); c != 422 {
		t.Fatalf("невідомий файл: %d", c)
	}
	if c := e.json("PUT", "/api/matrix/components/NOPE", map[string]any{"elective": true}, nil); c != 422 {
		t.Fatalf("невідомий компонент: %d", c)
	}
	var mv matrixView
	e.json("GET", "/api/matrix", nil, &mv)
	for _, f := range mv.Report.Findings {
		if f.Code == "MATRIX_MISMATCH" {
			t.Fatalf("розбіжність мала зникнути: %+v", f)
		}
	}

	// знахідки матриці потрапляють у перевірку готовності
	var rep struct {
		Issues []struct {
			Code string `json:"code"`
			Tab  string `json:"tab"`
		} `json:"issues"`
	}
	e.json("GET", "/api/readiness", nil, &rep)
	found := false
	for _, i := range rep.Issues {
		if i.Code == "MATRIX_RU_LITERATURE" && i.Tab == "matrix" {
			found = true
		}
	}
	if !found {
		t.Fatalf("матриця не потрапила в готовність: %+v", rep.Issues[:3])
	}

	// CSV у Windows-1251 (Excel): «Назва;1;2;3 / ОК 9;+;;»
	cp := []byte("Код;Назва;1;2;3\n")
	cp = append(cp, 0xCE, 0xCA, ' ', '9', ';', 0xCC, 0xE5, 0xF0, 0xE5, 0xE6, 0xB3, ';', '+', ';', ';', '+', '\n') // «ОК 9;Мережі;+;;+»
	if c := e.raw("POST", "/api/matrix/import?name=m.csv", cp, &imp); c != 200 || len(imp.View.Matrix.Components) != 1 || imp.View.Matrix.Components[0].Name != "Мережі" || imp.View.Matrix.Components[0].Code != "ОК9" {
		t.Fatalf("cp1251: %d %+v", c, imp.View.Matrix.Components)
	}
	if c := e.json("DELETE", "/api/matrix", nil, &mv); c != 200 || len(mv.Matrix.Components) != 0 {
		t.Fatalf("delete: %d", c)
	}
	if c := e.json("POST", "/api/matrix/scan", nil, nil); c != 422 {
		t.Fatalf("scan без матриці: %d", c)
	}
	_ = http.StatusOK
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
