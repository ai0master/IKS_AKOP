package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"akop/internal/project"
)

func TestPackageFiles(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Мета ОП\nдругий рядок"}, nil)
	_, b := e.uploadFile("/api/evidence/file", "Положення.pdf", "%PDF-1", map[string]string{"title": "Положення про \"ВЗЯО\"", "code": "1.1"})
	var pv projectView
	json.Unmarshal(b, &pv)
	e.json("POST", "/api/evidence/url", map[string]string{"title": "Сайт", "url": "https://x.edu.ua/", "code": "1.1"}, nil)
	e.uploadFile("/api/evidence/file", "Вільний.pdf", "%PDF-2", map[string]string{"title": "Вільний"})

	code, data := e.do("GET", "/api/package/evidence.zip", nil, nil)
	if code != 200 {
		t.Fatalf("%d %s", code, data)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
		if strings.HasSuffix(f.Name, ".pdf") && strings.Contains(f.Name, "1.1 ") {
			rc, _ := f.Open()
			c, _ := io.ReadAll(rc)
			rc.Close()
			if string(c) != "%PDF-1" {
				t.Fatalf("вміст %s: %q", f.Name, c)
			}
			if strings.ContainsAny(f.Name[strings.LastIndex(f.Name, "/")+1:], `"*?<>|:`) {
				t.Fatalf("небезпечне ім'я: %s", f.Name)
			}
		}
	}
	joined := strings.Join(names, "\n")
	for _, want := range []string{"Матриця доказів.xlsx", "Посилання.txt", "Критерій 1.", "/1.1/1.1 Положення про", "Без прив'язки до поля/Вільний.pdf"} {
		if !strings.Contains(joined, want) {
			t.Errorf("у ZIP немає %q:\n%s", want, joined)
		}
	}
	for _, name := range []string{"matrix.xlsx", "remarks.xlsx", "draft.docx"} {
		code, data := e.do("GET", "/api/package/"+name, nil, nil)
		if code != 200 || len(data) < 500 || !bytes.HasPrefix(data, []byte("PK")) {
			t.Fatalf("%s: %d, %d байт", name, code, len(data))
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "draft.docx" {
			for _, f := range zr.File {
				if f.Name == "word/document.xml" {
					rc, _ := f.Open()
					c, _ := io.ReadAll(rc)
					if !strings.Contains(string(c), "Мета ОП") || !strings.Contains(string(c), "не заповнено") {
						t.Fatal("у чернетці немає тексту поля або позначки про незаповнене")
					}
				}
			}
		}
	}
	if code, _ := e.do("GET", "/api/package/zzz", nil, nil); code != 404 {
		t.Fatalf("%d", code)
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if code, _ := e.do("GET", "/api/package/matrix.xlsx", nil, nil); code != 403 {
		t.Fatalf("виконавець: %d", code)
	}
}
