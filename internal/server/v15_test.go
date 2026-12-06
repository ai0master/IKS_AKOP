package server

import (
	"strings"
	"testing"
	"time"

	"akop/internal/project"
)

func (e *env) newProject() {
	e.t.Helper()
	if c := e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil); c != 200 {
		e.t.Fatalf("project: %d", c)
	}
}

func TestPassportAndKeyDatesOverAPI(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	body := map[string]any{
		"passport": map[string]string{"accrType": "REGULAR", "year": "2026/2027", "department": "Кафедра ІПЗ"},
		"dates":    map[string]string{"kd-fill": "2027-02-10", "kd-submit": "2027-04-01"},
	}
	if c := e.json("PUT", "/api/passport", body, nil); c != 200 {
		t.Fatal(c)
	}
	v := e.view()
	if v.Project.Case.Passport.Department != "Кафедра ІПЗ" || v.KeyDates["kd-fill"] != "2027-02-10" {
		t.Fatalf("%+v %v", v.Project.Case.Passport, v.KeyDates)
	}
	var cal struct {
		Events []struct{ UID, Title, Date string }
	}
	e.json("GET", "/api/calendar", nil, &cal)
	found := false
	for _, ev := range cal.Events {
		found = found || (strings.Contains(ev.Title, "ЄДЕБО") && ev.Date == "2027-02-03")
	}
	if !found {
		t.Fatalf("у календарі немає нагадування про ЄДЕБО: %+v", cal.Events)
	}
	body["dates"] = map[string]string{"kd-fill": "2027-05-10", "kd-submit": "2027-04-01"}
	if c := e.json("PUT", "/api/passport", body, nil); c != 422 {
		t.Fatalf("порядок дат: %d", c)
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if c := e.json("PUT", "/api/passport", body, nil); c != 403 {
		t.Fatalf("виконавець не змінює паспорт: %d", c)
	}
}

func TestAuditorAssignmentAndScores(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.fillAll(true)
	e.json("POST", "/api/auditors", map[string]any{"name": "Іваненко І.І.", "on": true}, nil)
	e.step(project.StateSelfAssessment, 200)
	e.step(project.StateInternalAudit, 200)

	e.asRole(project.RoleAuditor, "Сидоренко С.С.")
	if c := e.json("POST", "/api/answers/1.1/verify", map[string]bool{"on": true}, nil); c != 403 {
		t.Fatalf("непризначений аудитор не верифікує: %d", c)
	}
	if c := e.json("PUT", "/api/scores/1", map[string]string{"level": "B", "risk": "LOW"}, nil); c != 403 {
		t.Fatalf("непризначений аудитор не оцінює: %d", c)
	}
	e.asRole(project.RoleAuditor, "іваненко і.і.")
	if c := e.json("POST", "/api/answers/1.1/verify", map[string]bool{"on": true}, nil); c != 200 {
		t.Fatalf("призначений аудитор: %d", c)
	}
	if c := e.json("PUT", "/api/scores/1", map[string]string{"level": "B", "risk": "LOW", "note": "Добре"}, nil); c != 200 {
		t.Fatalf("оцінка: %d", c)
	}
	if c := e.json("PUT", "/api/scores/1", map[string]string{"level": "G"}, nil); c != 422 {
		t.Fatalf("некоректний рівень: %d", c)
	}
	if sc := e.view().Project.Case.Scores; len(sc) != 1 || sc[0].Level != "B" {
		t.Fatalf("%+v", sc)
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if c := e.json("PUT", "/api/scores/1", map[string]string{"level": "A"}, nil); c != 403 {
		t.Fatalf("виконавець: %d", c)
	}
}

func TestSubmitHistoryDiffRestore(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Перша редакція тексту"}, nil)
	// наступна правка пізніше за 10 хв: емулюємо запис напряму
	_ = e.st.Update(func(p *project.Project, now time.Time) error {
		return p.SetText(e.st.FW, "1.1", "Друга редакція тексту", now.Add(time.Hour))
	})
	var h struct {
		Versions []versionView `json:"versions"`
	}
	e.json("GET", "/api/answers/1.1/history", nil, &h)
	if len(h.Versions) != 2 || h.Versions[0].Text != "Друга редакція тексту" || !h.Versions[0].Current {
		t.Fatalf("%+v", h.Versions)
	}
	var d struct {
		Segments []struct{ Op, Text string }
		Added    int
		Removed  int
	}
	if c := e.json("GET", "/api/answers/1.1/diff?from="+h.Versions[1].At+"&to=current", nil, &d); c != 200 || d.Added == 0 || d.Removed == 0 {
		t.Fatalf("%d %+v", c, d)
	}
	if c := e.json("GET", "/api/answers/1.1/diff?from=нема&to=current", nil, nil); c != 422 {
		t.Fatalf("невідома версія: %d", c)
	}
	if c := e.json("POST", "/api/answers/1.1/restore", map[string]string{"at": h.Versions[1].At}, nil); c != 200 {
		t.Fatal(c)
	}
	if got := e.view().Answers["1.1"].Text; got != "Перша редакція тексту" {
		t.Fatalf("відновлено: %q", got)
	}
	// подання гаранту
	var av struct{ Answer answerView }
	if c := e.json("POST", "/api/answers/1.1/submit", map[string]bool{"on": true}, &av); c != 200 || av.Answer.State != project.FSSubmitted {
		t.Fatalf("%d %+v", c, av.Answer)
	}
	av = struct{ Answer answerView }{}
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Зміна після подання"}, &av)
	if av.Answer.State != project.FSInProgress || av.Answer.SubmittedAt != "" {
		t.Fatalf("зміна має скасувати подання: %+v", av.Answer)
	}
	// виконавець не бачить історії чужих полів
	e.asRole(project.RoleExecutor, "Виконавець")
	if c := e.json("GET", "/api/answers/1.1/history", nil, nil); c != 403 {
		t.Fatalf("історія чужого поля: %d", c)
	}
	if raw := e.view().Project.Case.Answers; len(raw) > 0 {
		for _, a := range raw {
			if a.Code == "1.1" && (a.Text != "" || len(a.History) > 0) {
				t.Fatal("історія прихованого поля потрапила виконавцю")
			}
		}
	}
}

func TestExpertRequestsOverAPI(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	rq := map[string]string{"date": "2027-05-10", "code": "1", "text": "Надайте силабус", "due": "2027-05-15", "responsible": "Петренко П."}
	if c := e.json("POST", "/api/requests", rq, nil); c != 423 && c != 409 && c != 422 {
		t.Fatalf("до експертизи запит не реєструється: %d", c)
	}
	e.setState(project.StateExternalReview)
	if c := e.json("POST", "/api/requests", rq, nil); c != 200 {
		t.Fatal(c)
	}
	v := e.view()
	if len(v.Project.Case.Requests) != 1 {
		t.Fatalf("%+v", v.Project.Case.Requests)
	}
	id := v.Project.Case.Requests[0].ID
	rq["response"], rq["status"] = "Надіслано", "ANSWERED"
	if c := e.json("PUT", "/api/requests/"+id, rq, nil); c != 200 {
		t.Fatal(c)
	}
	if c := e.json("DELETE", "/api/requests/"+id, nil, nil); c != 200 {
		t.Fatal(c)
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if c := e.json("POST", "/api/requests", rq, nil); c != 403 {
		t.Fatalf("виконавець: %d", c)
	}
}

func TestLangSetting(t *testing.T) {
	e := newEnv(t)
	var ab map[string]string
	e.json("GET", "/api/about", nil, &ab)
	if ab["lang"] != "uk" {
		t.Fatalf("типово uk: %v", ab)
	}
	if c := e.json("PUT", "/api/lang", map[string]string{"lang": "de"}, nil); c != 422 {
		t.Fatalf("невідома мова: %d", c)
	}
	e.asRole(project.RoleExpert, "Експерт")
	if c := e.json("PUT", "/api/lang", map[string]string{"lang": "en"}, nil); c != 200 {
		t.Fatalf("мова для будь-якої ролі: %d", c)
	}
	ab = nil
	e.json("GET", "/api/about", nil, &ab)
	if ab["lang"] != "en" {
		t.Fatalf("%v", ab)
	}
	// мова не губиться при збереженні локального профілю
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/settings", map[string]any{"provider": "openai", "baseUrl": "http://127.0.0.1:1337/v1", "model": "m"}, nil)
	ab = nil
	e.json("GET", "/api/about", nil, &ab)
	if ab["lang"] != "en" {
		t.Fatalf("мова загублена: %v", ab)
	}
}

func TestGuideAndPrompt(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	var g struct {
		Field string `json:"field"`
		Subs  []struct {
			ID        string `json:"id"`
			Drawbacks []struct {
				Code string `json:"code"`
			} `json:"drawbacks"`
		} `json:"subs"`
	}
	if c := e.json("GET", "/api/guide/5.6", nil, &g); c != 200 || len(g.Subs) != 1 || g.Subs[0].ID != "5.3" || len(g.Subs[0].Drawbacks) != 2 {
		t.Fatalf("guide 5.6: %d %+v", c, g)
	}
	if c := e.json("GET", "/api/guide/9.9", nil, nil); c != 404 {
		t.Fatalf("невідоме поле: %d", c)
	}
	var pr map[string]string
	if c := e.json("GET", "/api/prompt/5.6?kind=outline", nil, &pr); c != 200 || !strings.Contains(pr["text"], "5.3.1") && !strings.Contains(pr["text"], "ОРІЄНТИРИ НАЗЯВО") {
		t.Fatalf("outline prompt: %d %v", c, pr)
	}
	if c := e.json("GET", "/api/prompt/5.6?kind=review", nil, nil); c != 422 {
		t.Fatalf("review порожнього тексту має бути 422: %d", c)
	}
	e.json("PUT", "/api/answers/5.6", map[string]string{"text": "Конфлікт інтересів розглядає комісія."}, nil)
	pr = nil
	if c := e.json("GET", "/api/prompt/5.6?kind=review", nil, &pr); c != 200 || !strings.Contains(pr["text"], "Конфлікт інтересів розглядає комісія") || !strings.Contains(pr["text"], "5.3.2") {
		t.Fatalf("review prompt: %d", c)
	}
	if c := e.json("GET", "/api/prompt/5.6?kind=x", nil, nil); c != 422 {
		t.Fatalf("невідомий kind: %d", c)
	}
	// експерт бачить орієнтири, але не отримує текст неверифікованого поля
	e.asRole(project.RoleExpert, "Експерт")
	if c := e.json("GET", "/api/guide/5.6", nil, nil); c != 200 {
		t.Fatalf("експерт має бачити орієнтири: %d", c)
	}
	if c := e.json("GET", "/api/prompt/5.6?kind=outline", nil, nil); c != 403 {
		t.Fatalf("експерту промпти заборонені: %d", c)
	}
}
