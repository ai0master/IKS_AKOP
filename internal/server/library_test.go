package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"akop/internal/library"
	"akop/internal/project"
)

func (e *env) uploadFile(path, filename, content string, fields map[string]string) (int, []byte) {
	e.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", filename)
	fw.Write([]byte(content))
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	mw.Close()
	return e.do("POST", path, buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()})
}

func TestLibraryAttachVersionsAndSync(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	code, b := e.uploadFile("/api/library/file", "Статут.pdf", "v1", map[string]string{"title": "Статут", "category": "Статут", "approvedAt": "2024-01-10"})
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var d struct{ Doc library.Doc }
	json.Unmarshal(b, &d)
	id := d.Doc.ID
	if d.Doc.Version != 1 {
		t.Fatalf("%+v", d.Doc)
	}
	// підключення до двох полів дає один доказ
	for _, c := range []string{"1.1", "1.2"} {
		if code := e.json("POST", "/api/library/"+id+"/attach", map[string]string{"code": c}, nil); code != 200 {
			t.Fatalf("attach %s: %d", c, code)
		}
	}
	pv := e.view()
	if len(pv.Project.Case.Evidence) != 1 || len(pv.Project.Case.Links) != 2 || pv.Project.Case.Evidence[0].LibraryID != id {
		t.Fatalf("%+v", pv.Project.Case)
	}
	evID := pv.Project.Case.Evidence[0].ID
	// нова версія в бібліотеці; доказ у справі лишається старим, поки не синхронізовано
	if code, b := e.uploadFile("/api/library/"+id+"/version", "Статут2.pdf", "v2", nil); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	if code, _ := e.uploadFile("/api/library/"+id+"/version", "Статут2.pdf", "v2", nil); code != 422 {
		t.Fatalf("той самий файл: %d", code)
	}
	if code, b := e.do("GET", "/api/evidence/"+evID+"/file", nil, nil); code != 200 || string(b) != "v1" {
		t.Fatalf("%d %s", code, b)
	}
	if code := e.json("POST", "/api/evidence/"+evID+"/sync", nil, nil); code != 200 {
		t.Fatal(code)
	}
	if code, b := e.do("GET", "/api/evidence/"+evID+"/file", nil, nil); code != 200 || string(b) != "v2" {
		t.Fatalf("після sync: %d %s", code, b)
	}
	if code, b := e.do("GET", "/api/evidence/"+evID+"/file?v=1", nil, nil); code != 200 || string(b) != "v1" {
		t.Fatalf("стара версія: %d %s", code, b)
	}
	ev := e.view().Project.Case.Evidence[0]
	if ev.Version != 2 || ev.LibVersion != 2 || len(ev.Versions) != 1 {
		t.Fatalf("%+v", ev)
	}
	// повторне підключення не дублює доказ
	e.json("POST", "/api/library/"+id+"/attach", map[string]string{"code": "1.3"}, nil)
	if n := len(e.view().Project.Case.Evidence); n != 1 {
		t.Fatalf("дубль доказу: %d", n)
	}
	// звичайна нова версія для не-бібліотечного доказу
	code, b = e.uploadFile("/api/evidence/file", "a.pdf", "A1", map[string]string{"title": "Власний", "code": "2.1"})
	if code != 200 {
		t.Fatal(code)
	}
	var pv2 projectView
	json.Unmarshal(b, &pv2)
	own := pv2.Project.Case.Evidence[len(pv2.Project.Case.Evidence)-1].ID
	if code, _ := e.uploadFile("/api/evidence/"+own+"/version", "a2.pdf", "A2", nil); code != 200 {
		t.Fatal(code)
	}
	if code, _ := e.uploadFile("/api/evidence/"+evID+"/version", "x.pdf", "X", nil); code != 422 {
		t.Fatalf("версію бібліотечного доказу додають у бібліотеці: %d", code)
	}
	// виконавець не підключає документ до чужого поля
	e.asRole(project.RoleExecutor, "Виконавець")
	if code := e.json("POST", "/api/library/"+id+"/attach", map[string]string{"code": "1.4"}, nil); code != 403 {
		t.Fatalf("виконавець: %d", code)
	}
	if code := e.json("POST", "/api/library/file", nil, nil); code != 403 {
		t.Fatalf("виконавець не веде бібліотеку: %d", code)
	}
}

func TestBP03DeleteGuards(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Текст"}, nil)
	e.json("POST", "/api/answers/1.1/ready", map[string]bool{"ready": true}, nil)
	_, b := e.uploadFile("/api/evidence/file", "a.pdf", "A", map[string]string{"title": "Док", "code": "1.1"})
	var pv projectView
	json.Unmarshal(b, &pv)
	id := pv.Project.Case.Evidence[0].ID
	// верифіковане поле: видалення доказу заборонено
	_ = e.st.Update(func(p *project.Project, now time.Time) error {
		p.Case.State = project.StateInternalAudit
		if err := p.Verify(e.st.FW, "1.1", true, "Аудитор", now); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	_ = e.st.Update(func(p *project.Project, now time.Time) error { p.Case.State = project.StateRevision; return nil })
	if code := e.json("DELETE", "/api/evidence/"+id, nil, nil); code != 423 && code != 409 && code != 422 {
		t.Fatalf("БП-03 для верифікованого поля: %d", code)
	}
	if len(e.view().Project.Case.Evidence) != 1 {
		t.Fatal("доказ видалено попри БП-03")
	}
	// зняли верифікацію — можна
	_ = e.st.Update(func(p *project.Project, now time.Time) error {
		p.Case.State = project.StateInternalAudit
		_ = p.Verify(e.st.FW, "1.1", false, "Аудитор", now)
		p.Case.State = project.StateRevision
		return nil
	})
	if code := e.json("DELETE", "/api/evidence/"+id, nil, nil); code != 200 {
		t.Fatalf("після зняття верифікації: %d", code)
	}
}

func TestPurposeFilesAndRequests(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	if code, _ := e.uploadFile("/api/evidence/file", "p.pdf", "P", map[string]string{"purpose": project.PurposeSubmissionProof}); code != 423 && code != 409 && code != 422 {
		t.Fatalf("підтвердження до подання: %d", code)
	}
	e.setState(project.StateExternalReview)
	if code, b := e.uploadFile("/api/evidence/file", "p.pdf", "P", map[string]string{"purpose": project.PurposeSubmissionProof}); code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	e.json("POST", "/api/requests", map[string]string{"date": "2027-05-10", "text": "Запит"}, nil)
	rid := e.view().Project.Case.Requests[0].ID
	if code, _ := e.uploadFile("/api/evidence/file", "r.pdf", "R", map[string]string{"purpose": project.PurposeEGResponse, "request": "нема"}); code != 422 {
		t.Fatalf("невідомий запит: %d", code)
	}
	code, b := e.uploadFile("/api/evidence/file", "r.pdf", "R", map[string]string{"purpose": project.PurposeEGResponse, "request": rid})
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var pv projectView
	json.Unmarshal(b, &pv)
	var fileID string
	for _, ev := range pv.Project.Case.Evidence {
		if ev.Request == rid {
			fileID = ev.ID
		}
	}
	// відповідь «файлом» дозволяє позначити запит відповіданим
	if code := e.json("PUT", "/api/requests/"+rid, map[string]string{"date": "2027-05-10", "text": "Запит", "status": "ANSWERED"}, nil); code != 200 {
		t.Fatalf("відповідь файлом: %d", code)
	}
	if code := e.json("DELETE", "/api/evidence/"+fileID, nil, nil); code != 200 {
		t.Fatalf("видалення файлу відповіді: %d", code)
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if code, _ := e.uploadFile("/api/evidence/file", "r.pdf", "R", map[string]string{"purpose": project.PurposeEGResponse, "request": rid}); code != 403 {
		t.Fatalf("виконавець: %d", code)
	}
}

func TestLinkCheck(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("POST", "/api/evidence/url", map[string]string{"title": "Живе", "url": "https://ok.example.edu.ua/a", "code": "1.1"}, nil)
	e.json("POST", "/api/evidence/url", map[string]string{"title": "Мертве", "url": "https://dead.example.edu.ua/b", "code": "1.1"}, nil)
	e.json("POST", "/api/library/url", map[string]string{"title": "Сайт ЗВО", "url": "https://univ.example.edu.ua/"}, nil)
	e.s.checkURL = func(_ context.Context, u string) (int, error) {
		switch u {
		case "https://dead.example.edu.ua/b":
			return 404, nil
		case "https://univ.example.edu.ua/":
			return 0, errors.New("no such host")
		}
		return 200, nil
	}
	var res struct {
		Checked, Broken int
		Items           []linkResult
	}
	if code := e.json("POST", "/api/links/check", map[string]any{}, &res); code != 200 || res.Checked != 3 || res.Broken != 2 {
		t.Fatalf("%d %+v", code, res)
	}
	got := map[string]project.Evidence{}
	for _, ev := range e.view().Project.Case.Evidence {
		got[ev.Title] = ev
	}
	if got["Живе"].CheckCode != 200 || got["Мертве"].CheckCode != 404 || got["Мертве"].CheckAt == "" {
		t.Fatalf("%+v", got)
	}
	var lib struct{ Docs []library.Doc }
	e.json("GET", "/api/library", nil, &lib)
	if len(lib.Docs) != 1 || lib.Docs[0].CheckError == "" {
		t.Fatalf("%+v", lib.Docs)
	}
}

// Перевірка посилань не має ходити на локальні адреси.
func TestLinkCheckBlocksLoopback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	defer srv.Close()
	if code, err := defaultCheckURL(context.Background(), srv.URL); err == nil {
		t.Fatalf("локальну адресу не заблоковано: %d", code)
	}
}
