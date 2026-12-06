package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"akop/internal/diff"
	"akop/internal/project"
)

// ---------- паспорт ОП і ключові дати ----------

// putPassport — PUT /api/passport {passport:{…}, dates:{kd-fill:"РРРР-ММ-ДД",…}}.
func (s *Server) putPassport(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Passport project.Passport  `json:"passport"`
		Dates    map[string]string `json:"dates"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		if err := p.SetPassport(b.Passport, now); err != nil {
			return err
		}
		if b.Dates != nil {
			return p.SetKeyDates(b.Dates, now)
		}
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// ---------- аудитори та оцінки ----------

// requireAssignedAuditor: якщо в справі призначено аудиторів, роль «Аудитор» має бути серед них.
func (s *Server) requireAssignedAuditor(w http.ResponseWriter, r *http.Request) bool {
	me := s.who()
	if me.Role != project.RoleAuditor {
		return true
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return false
	}
	if len(p.ActiveAuditors()) > 0 && !p.IsAuditor(me.Name) {
		s.deny(w, r, "вас не призначено аудитором цієї справи: вкажіть своє ім'я в налаштуваннях або попросіть гаранта призначити вас")
		return false
	}
	return true
}

// setAuditor — POST /api/auditors {name,on}.
func (s *Server) setAuditor(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
		On   bool   `json:"on"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.SetAuditor(b.Name, b.On, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// putScore — PUT /api/scores/{section} {level,risk,note}: оцінка критерію під час внутрішнього аудиту.
func (s *Server) putScore(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Level string `json:"level"`
		Risk  string `json:"risk"`
		Note  string `json:"note"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !s.requireAssignedAuditor(w, r) {
		return
	}
	me := s.who()
	sec := r.PathValue("section")
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		return p.SetScore(s.St.FW, sec, b.Level, b.Risk, b.Note, me.label(), now)
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// ---------- запити експертної групи ----------

type requestBody struct {
	Date        string `json:"date"`
	Code        string `json:"code"`
	Responsible string `json:"responsible"`
	Due         string `json:"due"`
	Text        string `json:"text"`
	Response    string `json:"response"`
	Status      string `json:"status"`
}

func (b requestBody) input() project.RequestInput {
	return project.RequestInput{Date: b.Date, Code: b.Code, Responsible: b.Responsible, Due: b.Due, Text: b.Text, Response: b.Response, Status: b.Status}
}

// addRequest — POST /api/requests.
func (s *Server) addRequest(w http.ResponseWriter, r *http.Request) {
	var b requestBody
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		_, err := p.AddRequest(s.St.FW, newRequestID(), b.input(), now)
		return err
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// updateRequest — PUT /api/requests/{id}.
func (s *Server) updateRequest(w http.ResponseWriter, r *http.Request) {
	var b requestBody
	if !readJSON(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.UpdateRequest(s.St.FW, id, b.input(), now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// deleteRequest — DELETE /api/requests/{id}.
func (s *Server) deleteRequest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.DeleteRequest(id, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func newRequestID() string { return "rq" + strings.TrimPrefix(newEvID(), "e") }

// ---------- подання гаранту, історія та порівняння версій ----------

// submitAnswer — POST /api/answers/{code}/submit {on}: виконавець передає текст гаранту.
func (s *Server) submitAnswer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	if _, ok := s.requireEdit(w, r, code); !ok {
		return
	}
	me := s.who()
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		return p.Submit(s.St.FW, code, b.On, me.label(), now)
	}); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

// fieldVisible: чи бачить поточна роль текст поля (як у s.view).
func (s *Server) fieldVisible(p *project.Project, me who, code string) bool {
	switch me.Role {
	case project.RoleExecutor:
		return project.SameName(p.Assignee(code), me.Name)
	case project.RoleExpert:
		return p.IsVerified(code)
	}
	return true
}

type versionView struct {
	At      string `json:"at"`
	By      string `json:"by,omitempty"`
	Chars   int    `json:"chars"`
	Text    string `json:"text"`
	Current bool   `json:"current"`
}

// answerHistory — GET /api/answers/{code}/history: версії тексту від найновішої.
func (s *Server) answerHistory(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if _, ok := s.node(code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	if !s.fieldVisible(p, s.who(), code) {
		s.deny(w, r, "історія цього поля вам недоступна")
		return
	}
	cur := p.Text(code)
	out := []versionView{}
	for i, v := range p.History(code) {
		out = append(out, versionView{At: v.At, By: v.By, Chars: len([]rune(v.Text)), Text: v.Text, Current: i == 0 && v.Text == cur})
	}
	writeJSON(w, 200, map[string]any{"code": code, "versions": out})
}

// answerDiff — GET /api/answers/{code}/diff?from=<at>&to=<at|current>.
func (s *Server) answerDiff(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if _, ok := s.node(code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	if !s.fieldVisible(p, s.who(), code) {
		s.deny(w, r, "історія цього поля вам недоступна")
		return
	}
	pick := func(at string) (string, bool) {
		if at == "" || at == "current" {
			return p.Text(code), true
		}
		for _, v := range p.History(code) {
			if v.At == at {
				return v.Text, true
			}
		}
		return "", false
	}
	a, ok1 := pick(r.URL.Query().Get("from"))
	b, ok2 := pick(r.URL.Query().Get("to"))
	if !ok1 || !ok2 {
		fail(w, fmt.Errorf("%w: версію не знайдено (вона могла випасти з обмеженої історії)", project.ErrInvalid))
		return
	}
	segs := diff.Words(a, b)
	add, del := diff.Stat(segs)
	writeJSON(w, 200, map[string]any{"segments": segs, "added": add, "removed": del})
}

// restoreAnswer — POST /api/answers/{code}/restore {at}: повертає старий текст як нову версію.
func (s *Server) restoreAnswer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		At string `json:"at"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	if _, ok := s.requireEdit(w, r, code); !ok {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		for _, v := range p.History(code) {
			if v.At == b.At {
				return p.SetText(s.St.FW, code, v.Text, now)
			}
		}
		return fmt.Errorf("%w: версію не знайдено", project.ErrInvalid)
	}); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

// attachName формує ім'я файлу для завантаження.
func attachName(name string) string { return "attachment; filename*=UTF-8''" + url.PathEscape(name) }
