package server

import (
	"encoding/json"
	"strings"
	"testing"

	"akop/internal/policy"
	"akop/internal/project"
)

// Кожен маршрут має правила, а кожне правило — маршрут.
func TestPolicyCoversAllRoutes(t *testing.T) {
	e := newEnv(t)
	got := map[string]bool{}
	for _, r := range e.s.routes {
		got[r] = true
		if !policy.Known(r) {
			t.Errorf("маршрут без правил: %s", r)
		}
	}
	for _, p := range policy.Patterns() {
		if !got[p] {
			t.Errorf("правило без маршруту: %s", p)
		}
	}
}

// Зовнішній експерт нічого не змінює; адмін не змінює змісту й не погоджує.
func TestPolicyInvariants(t *testing.T) {
	for _, p := range policy.Patterns() {
		write := !strings.HasPrefix(p, "GET ")
		if write && policy.Allowed(project.RoleExpert, p) && p != "PUT /api/me" && p != "PUT /api/lang" && !strings.HasPrefix(p, "POST /api/import") {
			t.Errorf("експерт має право запису: %s", p)
		}
	}
	if policy.Allowed(project.RoleAdmin, "POST /api/approval/decide") {
		t.Error("адмін не погоджує")
	}
	if policy.Allowed(project.RoleAuditor, "PUT /api/answers/{code}") {
		t.Error("аудитор не редагує тексти")
	}
	for k, v := range policy.Transitions {
		if v == "" || strings.ContainsAny(v, "X") {
			t.Errorf("перехід %s: %q", k, v)
		}
	}
}

func (e *env) fillAll(ready bool) {
	e.t.Helper()
	for _, n := range e.s.St.FW.Fields("B") {
		txt := "Текст поля " + n.Code
		switch n.FieldType {
		case "NUMERIC":
			txt = "60"
		case "URL":
			txt = "https://example.edu.ua/" + n.Code
		}
		if c := e.json("PUT", "/api/answers/"+n.Code, map[string]string{"text": txt}, nil); c != 200 {
			e.t.Fatalf("%s: %d", n.Code, c)
		}
		if ready {
			if c := e.json("POST", "/api/answers/"+n.Code+"/ready", map[string]bool{"ready": true}, nil); c != 200 {
				e.t.Fatalf("ready %s: %d", n.Code, c)
			}
		}
	}
}

func (e *env) me() meView {
	e.t.Helper()
	var m meView
	e.json("GET", "/api/me", nil, &m)
	return m
}

func (e *env) view() projectView {
	e.t.Helper()
	var v projectView
	e.json("GET", "/api/project", nil, &v)
	return v
}

func (e *env) state() string { return e.view().Project.Case.State }

func (e *env) step(to string, want int) {
	e.t.Helper()
	if c := e.json("POST", "/api/case/state", map[string]string{"to": to}, nil); c != want {
		e.t.Fatalf("→ %s: %d (очікували %d), стан %s", to, c, want, e.state())
	}
}

func TestRolesWorkflow(t *testing.T) {
	e := newEnv(t)
	if m := e.me(); m.Chosen || m.Role != project.RoleGuarantor {
		t.Fatalf("до вибору роль має бути гарантом: %+v", m)
	}
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)
	e.fillAll(true)
	if c := e.json("PUT", "/api/answers/1.1/assignee", map[string]string{"name": "Петренко П."}, nil); c != 200 {
		t.Fatalf("призначення: %d", c)
	}

	// --- виконавець у чернетці: лише своє поле ---
	e.asRole(project.RoleExecutor, "петренко п.")
	if c := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Правка виконавця"}, nil); c != 200 {
		t.Fatalf("своє поле: %d", c)
	}
	if c := e.json("PUT", "/api/answers/1.2", map[string]string{"text": "чуже"}, nil); c != 403 {
		t.Fatalf("чуже поле: %d", c)
	}
	v := e.view()
	if !v.Answers["1.2"].Hidden || v.Answers["1.2"].Text != "" || v.Answers["1.1"].Hidden || !v.Answers["1.1"].CanEdit {
		t.Fatalf("видимість для виконавця: %+v / %+v", v.Answers["1.1"], v.Answers["1.2"])
	}
	for _, a := range v.Project.Case.Answers {
		if a.Code == "1.2" && a.Text != "" {
			t.Fatal("текст чужого поля потрапив у проєкт для виконавця")
		}
	}
	if m := e.me(); m.MyTasks != 1 {
		t.Fatalf("мої задачі: %d", m.MyTasks)
	}
	if c := e.json("POST", "/api/case/state", map[string]string{"to": project.StateSelfAssessment}, nil); c != 403 {
		t.Fatalf("виконавець не веде справу: %d", c)
	}
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	e.json("POST", "/api/answers/1.1/ready", map[string]bool{"ready": true}, nil)
	e.step(project.StateSelfAssessment, 200)

	// --- експерт: лише читання верифікованого ---
	e.asRole(project.RoleExpert, "Експерт")
	if v := e.view(); !v.Answers["1.1"].Hidden {
		t.Fatal("експерт не бачить неверифікованого")
	}
	if c := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "x"}, nil); c != 403 {
		t.Fatalf("експерт пише: %d", c)
	}
	if c := e.json("POST", "/api/comments", map[string]string{"code": "1.1", "text": "x"}, nil); c != 403 {
		t.Fatalf("експерт коментує: %d", c)
	}

	// --- перевірка: умови переходів ---
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	e.step(project.StateInternalAudit, 200)
	if c := e.json("PUT", "/api/answers/1.2", map[string]string{"text": "ще правка"}, nil); c != 422 {
		t.Fatalf("гарант під час аудиту: %d", c)
	}
	e.step(project.StateApprovalPending, 422) // БП-01: нічого не верифіковано

	e.asRole(project.RoleAuditor, "Аудитор А.")
	if c := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "x"}, nil); c != 403 {
		t.Fatalf("аудитор редагує: %d", c)
	}
	if c := e.json("POST", "/api/comments", map[string]string{"code": "1.1", "kind": project.CommentIncomplete, "severity": project.SevCritical, "text": "Не розкрито зв'язок із ПРН"}, nil); c != 200 {
		t.Fatalf("зауваження: %d", c)
	}
	if c := e.json("POST", "/api/answers/1.1/verify", map[string]bool{"on": true}, nil); c != 422 {
		t.Fatalf("верифікація з відкритим зауваженням: %d", c)
	}
	e.step(project.StateRevision, 200)
	if v := e.view(); v.Answers["1.1"].Status.Ready {
		t.Fatal("поле із зауваженням має повернутись у роботу")
	}

	// --- доопрацювання: виконавець правлячи лише поле із зауваженням ---
	e.asRole(project.RoleExecutor, "Петренко П.")
	if c := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Доопрацьований текст"}, nil); c != 200 {
		t.Fatalf("доопрацювання: %d", c)
	}
	e.json("POST", "/api/answers/1.1/ready", map[string]bool{"ready": true}, nil)
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	var cl struct{ Comments []project.Comment }
	e.json("GET", "/api/comments?code=1.1", nil, &cl)
	if len(cl.Comments) != 1 {
		t.Fatalf("%+v", cl)
	}
	if c := e.json("PUT", "/api/comments/"+cl.Comments[0].ID, map[string]string{"status": project.CommentWontFix}, nil); c != 422 {
		t.Fatalf("WONT_FIX без обґрунтування: %d", c)
	}
	if c := e.json("PUT", "/api/comments/"+cl.Comments[0].ID, map[string]string{"status": project.CommentResolved, "resolution": "Додано"}, nil); c != 200 {
		t.Fatalf("закриття: %d", c)
	}
	e.step(project.StateInternalAudit, 200)

	// --- верифікація всіх полів, погодження ---
	e.asRole(project.RoleAuditor, "Аудитор А.")
	for _, n := range e.s.St.FW.Fields("B") {
		if c := e.json("POST", "/api/answers/"+n.Code+"/verify", map[string]bool{"on": true}, nil); c != 200 {
			t.Fatalf("verify %s: %d", n.Code, c)
		}
	}
	e.asRole(project.RoleExpert, "Експерт")
	if v := e.view(); v.Answers["1.1"].Hidden || v.Answers["1.1"].Text != "Доопрацьований текст" {
		t.Fatal("експерт має бачити верифіковане")
	}
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	e.step(project.StateApprovalPending, 200)
	if c := e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil); c != 403 {
		t.Fatalf("гарант не погоджує: %d", c)
	}
	e.asRole(project.RoleQuality, "Якість")
	if c := e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil); c != 403 {
		t.Fatalf("крок 1 — не для координатора: %d", c)
	}
	e.asRole(project.RoleHead, "Завкафедри")
	if c := e.json("POST", "/api/approval/decide", map[string]any{"approve": false}, nil); c != 422 {
		t.Fatalf("відхилення без коментаря: %d", c)
	}
	e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil) // 1
	e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil) // 2
	e.asRole(project.RoleQuality, "Якість")
	e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil) // 3
	e.asRole(project.RoleHead, "Проректор")
	if e.state() != project.StateApprovalPending {
		t.Fatal(e.state())
	}
	e.json("POST", "/api/approval/decide", map[string]any{"approve": true}, nil) // 4
	if e.state() != project.StateReady {
		t.Fatalf("після всіх кроків: %s", e.state())
	}
	snaps := e.s.St.ListSnapshots()
	found := false
	for _, sn := range snaps {
		found = found || strings.Contains(sn.Name, "БП-06")
	}
	if !found {
		t.Fatal("знімок для подання не створено")
	}

	// --- БП-06 і подання ---
	e.asRole(project.RoleGuarantor, "Іваненко І.")
	if c := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "пізня правка"}, nil); c != 422 {
		t.Fatalf("після затвердження: %d", c)
	}
	e.step(project.StateExternalReview, 422) // лише через подання
	if c := e.json("POST", "/api/case/submission", map[string]string{"ref": "№1"}, nil); c != 422 {
		t.Fatalf("БП-09: %d", c)
	}
	for _, n := range e.s.St.FW.Fields("B") {
		if c := e.json("POST", "/api/answers/"+n.Code+"/mark", map[string]bool{"on": true}, nil); c != 200 {
			t.Fatalf("mark %s: %d", n.Code, c)
		}
	}
	if c := e.json("POST", "/api/case/submission", map[string]string{"ref": "№1"}, nil); c != 200 {
		t.Fatalf("подання: %d", c)
	}
	if e.state() != project.StateExternalReview {
		t.Fatal(e.state())
	}
	if c := e.json("POST", "/api/case/publication", map[string]string{"url": "https://example.edu.ua/vs"}, nil); c != 200 {
		t.Fatalf("публікація: %d", c)
	}
	if c := e.json("POST", "/api/case/decision", map[string]string{"text": "Акредитувати"}, nil); c != 403 {
		t.Fatalf("гарант не вносить рішення: %d", c)
	}
	e.asRole(project.RoleQuality, "Якість")
	if c := e.json("POST", "/api/case/decision", map[string]string{"text": "Акредитувати на 5 років"}, nil); c != 200 {
		t.Fatalf("рішення: %d", c)
	}
	e.step(project.StateArchived, 200)

	// --- журнал безпеки: лише адмін ---
	if c := e.json("GET", "/api/audit", nil, nil); c != 403 {
		t.Fatalf("журнал безпеки: %d", c)
	}
	e.asRole(project.RoleAdmin, "Адмін")
	var au struct{ Events []auditEvent }
	e.json("GET", "/api/audit", nil, &au)
	denied := 0
	for _, ev := range au.Events {
		if ev.Kind == "DENIED" {
			denied++
		}
	}
	if denied < 5 {
		t.Fatalf("відмови мають фіксуватися: %d", denied)
	}
	// у журналі справи є виконавець дії
	var by int
	for _, l := range e.view().Project.Case.Log {
		if strings.Contains(l.By, "Гарант") || strings.Contains(l.By, "Аудитор") {
			by++
		}
	}
	if by == 0 {
		t.Fatal("журнал справи не фіксує, хто виконав дію")
	}
	b, _ := json.Marshal(e.me())
	if !strings.Contains(string(b), "allow") {
		t.Fatal("me без allow")
	}
}

func TestExecutorNeedsName(t *testing.T) {
	e := newEnv(t)
	if c := e.json("PUT", "/api/me", map[string]string{"role": project.RoleExecutor, "name": " "}, nil); c != 422 {
		t.Fatalf("виконавець без імені: %d", c)
	}
	if c := e.json("PUT", "/api/me", map[string]string{"role": "BOSS", "name": "x"}, nil); c != 422 {
		t.Fatalf("невідома роль: %d", c)
	}
}

func TestRoleChoicePersists(t *testing.T) {
	e := newEnv(t)
	e.asRole(project.RoleAuditor, "Аудитор")
	s2 := New(e.st, e.s.UI, "test")
	if w := s2.who(); w.Role != project.RoleAuditor || w.Name != "Аудитор" || !w.Chosen {
		t.Fatalf("%+v", w)
	}
}
