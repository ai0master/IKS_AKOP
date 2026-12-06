package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func docxBytes(paras ...string) []byte {
	var body strings.Builder
	for _, p := range paras {
		if strings.HasPrefix(p, "# ") {
			body.WriteString(`<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>` + p[2:] + `</w:t></w:r></w:p>`)
		} else {
			body.WriteString(`<w:p><w:r><w:t>` + p + `</w:t></w:r></w:p>`)
		}
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() + `</w:body></w:document>`))
	zw.Close()
	return buf.Bytes()
}

func (e *env) upload(name string, data []byte) (int, []byte) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.Close()
	return e.do("POST", "/api/sources/file", buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()})
}

func TestSourcesAndDraft(t *testing.T) {
	var lastUser string
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/chat/completions":
			var req struct {
				Messages []struct{ Role, Content string }
			}
			json.NewDecoder(r.Body).Decode(&req)
			for _, m := range req.Messages {
				if m.Role == "user" {
					lastUser = m.Content
				}
			}
			content := `{"found":true,"draft":"Опитування роботодавців проводиться щороку.","missing":["назви компаній"],"used":[1]}`
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer llmSrv.Close()
	e := newEnv(t)
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL + "/v1", "model": "m"}, nil)

	if code, b := e.do("GET", "/api/sources", nil, nil); code != 200 || !strings.Contains(string(b), `"docs":[]`) {
		t.Fatalf("порожній список має бути [], а не null: %d %s", code, b)
	}
	// без файлів чернетка не складається
	if code := e.json("POST", "/api/ai/draft", map[string]any{"code": "1.3.2"}, nil); code != 422 {
		t.Fatalf("без джерел: %d", code)
	}
	doc := docxBytes("# Потреби роботодавців", "Опитування роботодавців проводиться щороку, у ньому беруть участь компанії-партнери.", "# Бібліотека", "Фонд бібліотеки налічує понад десять тисяч видань.")
	code, b := e.upload("ОП.docx", doc)
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var up struct {
		Doc   struct{ ID, Name, Kind string }
		Added bool
	}
	json.Unmarshal(b, &up)
	if !up.Added || up.Doc.Kind != "docx" || up.Doc.Name != "ОП.docx" {
		t.Fatalf("%+v", up)
	}
	// той самий файл удруге — без дубля
	code, b = e.upload("копія.docx", doc)
	json.Unmarshal(b, &up)
	if code != 200 || up.Added {
		t.Fatalf("дубль: %d %+v", code, up)
	}
	// PDF, розібраний у браузері
	if code := e.json("POST", "/api/sources/text", map[string]string{"name": "Навчальний план.pdf", "kind": "pdf", "text": "Практика триває чотири тижні. Кваліфікаційна робота захищається у випускному семестрі."}, nil); code != 200 {
		t.Fatalf("pdf-текст: %d", code)
	}
	if code := e.json("POST", "/api/sources/text", map[string]string{"name": "скан.pdf", "kind": "pdf", "text": "  "}, nil); code != 422 {
		t.Fatalf("порожній pdf: %d", code)
	}
	if code, _ := e.upload("старий.doc", []byte("x")); code != 422 {
		t.Fatalf(".doc: %d", code)
	}
	if code, _ := e.upload("зламаний.docx", []byte("не zip")); code != 422 {
		t.Fatalf("битий docx: %d", code)
	}
	var list struct {
		Docs       []struct{ ID, Name string }
		TotalChars int
	}
	e.json("GET", "/api/sources", nil, &list)
	if len(list.Docs) != 2 || list.TotalChars == 0 {
		t.Fatalf("%+v", list)
	}

	// чернетка: у запит до моделі потрапив уривок про роботодавців, але не про бібліотеку
	var dr struct {
		Found   bool
		NoMatch bool
		Text    string
		Missing []string
		Sources []struct {
			N       int
			Doc     string
			Heading string
		}
	}
	if code := e.json("POST", "/api/ai/draft", map[string]any{"code": "1.3.2"}, &dr); code != 200 {
		t.Fatalf("draft: %d", code)
	}
	if !dr.Found || dr.Text == "" || len(dr.Sources) != 1 || dr.Sources[0].Doc != "ОП.docx" || dr.Sources[0].Heading != "Потреби роботодавців" {
		t.Fatalf("%+v", dr)
	}
	if !strings.Contains(lastUser, "Опитування роботодавців") || strings.Contains(lastUser, "Фонд бібліотеки") {
		t.Fatalf("у запит потрапили не ті уривки:\n%s", lastUser)
	}
	// відповідь не записана в поле автоматично
	var pv projectView
	e.json("GET", "/api/project", nil, &pv)
	if pv.Answers["1.3.2"].Text != "" {
		t.Fatal("чернетка не повинна зберігатися без дії користувача")
	}
	// немає збігів → модель не викликається
	lastUser = ""
	e.json("POST", "/api/ai/draft", map[string]any{"code": "1.5"}, &dr) // «тенденції розвитку науки»
	if dr.Found || !dr.NoMatch || lastUser != "" {
		t.Fatalf("очікував noMatch без виклику моделі: %+v (%q)", dr, lastUser)
	}
	// числові поля та невідомі коди
	if code := e.json("POST", "/api/ai/draft", map[string]any{"code": "99"}, nil); code != 404 {
		t.Fatalf("невідомий код: %d", code)
	}
	// видалення
	e.json("DELETE", "/api/sources/"+list.Docs[0].ID, nil, &list)
	if len(list.Docs) != 1 {
		t.Fatalf("%+v", list)
	}
	if code := e.json("DELETE", "/api/sources/nope", nil, nil); code != 422 {
		t.Fatalf("видалення неіснуючого: %d", code)
	}
	// CSRF-захист діє й тут
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/sources/text", strings.NewReader(`{}`))
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("без X-Akop: %d", resp.StatusCode)
	}
}
