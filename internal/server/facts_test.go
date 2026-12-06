package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (e *env) addEvidence(name string, data []byte, code string) (int, projectView) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", name)
	fw.Write(data)
	mw.WriteField("title", name)
	mw.WriteField("code", code)
	mw.Close()
	c, b := e.do("POST", "/api/evidence/file", buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()})
	var pv projectView
	json.Unmarshal(b, &pv)
	return c, pv
}

func TestFactsFlow(t *testing.T) {
	reply := `{"verdict":"SUPPORTS","quote":"опитано 12 компаній-партнерів","note":"числа збігаються","used":1}`
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": reply}}}})
		}
	}))
	defer llmSrv.Close()
	e := newEnv(t)
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL + "/v1", "model": "m"}, nil)

	// формати: дозволено лише перелічені
	if c, _ := e.addEvidence("virus.exe", []byte("MZ"), ""); c != 422 {
		t.Fatalf(".exe: %d", c)
	}
	docx := docxBytes("# Звіт про опитування", "У 2024 році опитано 12 компаній-партнерів, зокрема ТОВ «Софтсервіс».")
	c, pv := e.addEvidence("Звіт.docx", docx, "1.3.2")
	if c != 200 || len(pv.Project.Case.Evidence) != 1 {
		t.Fatalf("%d %+v", c, pv.Project.Case)
	}
	evID := pv.Project.Case.Evidence[0].ID

	// картка факту: валідація
	if code := e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": evID, "claim": "  "}, nil); code != 422 {
		t.Fatalf("порожнє твердження: %d", code)
	}
	if code := e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": "нема", "claim": "x"}, nil); code != 422 {
		t.Fatalf("невідомий доказ: %d", code)
	}
	if code := e.json("POST", "/api/facts", map[string]any{"code": "99", "evidence": evID, "claim": "x"}, nil); code != 404 {
		t.Fatalf("невідоме поле: %d", code)
	}
	if code := e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": evID, "claim": strings.Repeat("я", 401)}, nil); code != 422 {
		t.Fatalf("задовге твердження: %d", code)
	}
	if code := e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": evID, "claim": "Щороку опитується 12 роботодавців"}, &pv); code != 200 || len(pv.Project.Case.Facts) != 1 {
		t.Fatalf("%d %+v", code, pv.Project.Case.Facts)
	}
	fid := pv.Project.Case.Facts[0].ID

	// перевірка DOCX: текст береться з файлу, цитата підтверджується, місце не вигадується (у DOCX немає сторінок)
	if code := e.json("POST", "/api/ai/factcheck", map[string]any{"id": fid}, &pv); code != 200 {
		t.Fatalf("factcheck: %d", code)
	}
	f := pv.Project.Case.Facts[0]
	if f.Verdict != "SUPPORTS" || f.Quote == "" || f.CheckedBy != "m" || f.Locator != "" {
		t.Fatalf("%+v", f)
	}
	// позначка людини; зміна твердження скидає результат
	e.json("PUT", "/api/facts/"+fid, map[string]any{"verified": true}, &pv)
	if !pv.Project.Case.Facts[0].Verified {
		t.Fatal("verified не збережено")
	}
	var pv2 projectView // свіжа змінна: Unmarshal не обнуляє поля, яких немає у відповіді (omitempty)
	e.json("PUT", "/api/facts/"+fid, map[string]any{"claim": "Щороку опитується 15 роботодавців"}, &pv2)
	f = pv2.Project.Case.Facts[0]
	if f.Verified || f.Verdict != "" || f.Quote != "" {
		t.Fatalf("після зміни твердження результати мають скинутись: %+v", f)
	}

	// PDF: без тексту — 409 needText; після PUT тексту з браузера перевірка проходить, сторінка підставляється в «місце»
	pv = projectView{}
	c, pv = e.addEvidence("Положення.pdf", []byte("%PDF-1.4 fake"), "1.3.2")
	pdfID := pv.Project.Case.Evidence[1].ID
	e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": pdfID, "claim": "Опитано 12 компаній-партнерів"}, &pv)
	pfid := pv.Project.Case.Facts[1].ID
	var need struct {
		NeedText bool
		Evidence string
	}
	if code := e.json("POST", "/api/ai/factcheck", map[string]any{"id": pfid}, &need); code != 409 || !need.NeedText || need.Evidence != pdfID {
		t.Fatalf("очікував 409 needText: %d %+v", code, need)
	}
	if code := e.json("PUT", "/api/evidence/"+pdfID+"/text", map[string]any{"text": " "}, nil); code != 422 {
		t.Fatalf("порожній текст PDF: %d", code)
	}
	e.json("PUT", "/api/evidence/"+pdfID+"/text", map[string]any{"text": "[с. 1]\nВступ до положення про опитування.\n[с. 7]\nУ 2024 році опитано 12 компаній-партнерів, зокрема ТОВ «Софтсервіс»."}, nil)
	if code := e.json("POST", "/api/ai/factcheck", map[string]any{"id": pfid}, &pv); code != 200 {
		t.Fatalf("pdf factcheck: %d", code)
	}
	if f := pv.Project.Case.Facts[1]; f.Verdict != "SUPPORTS" || f.Locator != "с. 7" {
		t.Fatalf("місце має підставитись зі сторінки: %+v", f)
	}

	// зображення й посилання автоматично не перевіряються
	c, pv = e.addEvidence("скан.jpg", []byte("\xff\xd8\xff"), "1.3.2")
	imgID := pv.Project.Case.Evidence[2].ID
	e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": imgID, "claim": "Є наказ"}, &pv)
	ifid := pv.Project.Case.Facts[2].ID
	if code := e.json("POST", "/api/ai/factcheck", map[string]any{"id": ifid}, nil); code != 422 {
		t.Fatalf("зображення: %d", code)
	}
	e.json("POST", "/api/evidence/url", map[string]any{"Title": "Сайт", "URL": "https://example.org/p", "Code": "1.3.2"}, &pv)
	urlID := pv.Project.Case.Evidence[3].ID
	e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": urlID, "claim": "Опубліковано"}, &pv)
	if code := e.json("POST", "/api/ai/factcheck", map[string]any{"id": pv.Project.Case.Facts[3].ID}, nil); code != 422 {
		t.Fatalf("посилання: %d", code)
	}

	// відв'язування доказу від поля прибирає його факти; видалення доказу — теж
	e.json("POST", "/api/evidence/"+imgID+"/link", map[string]any{"code": "1.3.2", "on": false}, &pv)
	if len(pv.Project.Case.Facts) != 3 {
		t.Fatalf("факти після відв'язування: %d", len(pv.Project.Case.Facts))
	}
	e.json("DELETE", "/api/evidence/"+pdfID, nil, &pv)
	if len(pv.Project.Case.Facts) != 2 {
		t.Fatalf("факти після видалення доказу: %d", len(pv.Project.Case.Facts))
	}
	e.json("DELETE", "/api/facts/"+fid, nil, &pv)
	if len(pv.Project.Case.Facts) != 1 {
		t.Fatalf("видалення факту: %d", len(pv.Project.Case.Facts))
	}
	if code := e.json("DELETE", "/api/facts/"+fid, nil, nil); code != 422 {
		t.Fatalf("повторне видалення: %d", code)
	}
}
