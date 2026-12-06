package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"akop/internal/policy"
	"akop/internal/project"
	"akop/internal/store"
)

// who — поточний користувач: роль і ім'я. Пароля немає: роль — це режим роботи на цьому комп'ютері.
type who struct {
	Role   string
	Name   string
	Chosen bool
}

// label — підпис для журналу: «Гарант: Іваненко І.».
func (w who) label() string {
	if w.Name == "" {
		return policy.Label(w.Role)
	}
	return policy.Label(w.Role) + ": " + w.Name
}

func (s *Server) who() who {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !policy.Valid(s.set.Role) {
		// роль ще не обрано: до вибору працює як гарант (так було до появи ролей)
		return who{Role: project.RoleGuarantor, Name: s.set.UserName}
	}
	return who{Role: s.set.Role, Name: s.set.UserName, Chosen: true}
}

// reg реєструє маршрут із перевіркою прав за таблицею policy.Routes.
func (s *Server) reg(mux *http.ServeMux, pattern string, h http.HandlerFunc) {
	if !policy.Known(pattern) {
		panic("маршрут без правил доступу: " + pattern)
	}
	s.routes = append(s.routes, pattern)
	mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		me := s.who()
		if !policy.Allowed(me.Role, pattern) {
			s.audit(me, "DENIED", pattern, "роль не має права на цю дію")
			writeErr(w, http.StatusForbidden, fmt.Errorf("роль «%s» не має права на цю дію", policy.Label(me.Role)))
			return
		}
		s.St.SetActor(me.label())
		h(w, r)
	})
}

// deny повертає 403 і пише відмову в журнал безпеки.
func (s *Server) deny(w http.ResponseWriter, r *http.Request, why string) {
	me := s.who()
	s.audit(me, "DENIED", r.Method+" "+r.URL.Path, why)
	writeErr(w, http.StatusForbidden, errors.New(why))
}

// ---------- журнал безпеки ----------

type auditEvent struct {
	At     string `json:"at"`
	Role   string `json:"role"`
	Name   string `json:"name,omitempty"`
	Kind   string `json:"kind"` // DENIED, ROLE, SETTINGS
	Action string `json:"action"`
	Note   string `json:"note,omitempty"`
}

var auditMu sync.Mutex

func (s *Server) audit(me who, kind, action, note string) {
	ev := auditEvent{At: s.St.Now().UTC().Format(time.RFC3339), Role: me.Role, Name: me.Name, Kind: kind, Action: action, Note: note}
	b, _ := json.Marshal(ev)
	auditMu.Lock()
	defer auditMu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.St.Dir(), "audit.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

func (s *Server) getAudit(w http.ResponseWriter, r *http.Request) {
	auditMu.Lock()
	data, _ := os.ReadFile(filepath.Join(s.St.Dir(), "audit.jsonl"))
	auditMu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	out := []auditEvent{}
	for i := len(lines) - 1; i >= 0 && len(out) < 300; i-- {
		var ev auditEvent
		if lines[i] != "" && json.Unmarshal([]byte(lines[i]), &ev) == nil {
			out = append(out, ev)
		}
	}
	writeJSON(w, 200, map[string]any{"events": out})
}

// ---------- «Хто я» ----------

type transitionOpt struct {
	To       string   `json:"to"`
	Allowed  bool     `json:"allowed"`        // роль має право на цей перехід
	Blockers []string `json:"blockers"`       // що заважає зараз
	Auto     string   `json:"auto,omitempty"` // перехід виконує інша дія («submission», «approval», «decision»)
	Who      []string `json:"who"`            // ролі, яким це дозволено (короткі назви)
}

type meView struct {
	Role        string                `json:"role"`
	Name        string                `json:"name"`
	Chosen      bool                  `json:"chosen"`
	Label       string                `json:"label"`
	Roles       []policy.Role         `json:"roles"`
	Allow       []string              `json:"allow"`
	State       string                `json:"state,omitempty"`
	Editable    bool                  `json:"editable"`  // тексти й докази відкриті для змін у цьому стані
	MarksOpen   bool                  `json:"marksOpen"` // можна ставити «перенесено»
	Transitions []transitionOpt       `json:"transitions"`
	CanApprove  bool                  `json:"canApprove"` // поточний крок маршруту — для цієї ролі
	CurrentStep *project.ApprovalStep `json:"currentStep,omitempty"`
	MyTasks     int                   `json:"myTasks"` // поля, призначені цьому імені
}

func (s *Server) meView() meView {
	me := s.who()
	v := meView{Role: me.Role, Name: me.Name, Chosen: me.Chosen, Label: me.label(), Roles: policy.Roles, Allow: []string{}, Transitions: []transitionOpt{}}
	for _, pat := range policy.Patterns() {
		if policy.Allowed(me.Role, pat) {
			v.Allow = append(v.Allow, pat)
		}
	}
	p, err := s.St.Get()
	if err != nil {
		return v
	}
	v.State, v.Editable, v.MarksOpen = p.Case.State, p.ContentEditable(), p.MarksEditable()
	for _, to := range nextStates(p.Case.State) {
		o := transitionOpt{To: to, Allowed: policy.CanTransition(me.Role, p.Case.State, to), Blockers: []string{}, Who: []string{}}
		route := ""
		switch {
		case to == project.StateExternalReview:
			o.Auto, route = "submission", "POST /api/case/submission"
		case to == project.StatePost:
			o.Auto, route = "decision", "POST /api/case/decision"
		case p.Case.State == project.StateApprovalPending:
			o.Auto, route = "approval", "POST /api/approval/decide"
		}
		for _, r := range policy.Roles {
			if (route != "" && policy.Allowed(r.ID, route)) || (route == "" && policy.CanTransition(r.ID, p.Case.State, to)) {
				o.Who = append(o.Who, r.Short)
			}
		}
		if o.Auto == "" {
			o.Blockers = append(o.Blockers, p.Blockers(s.St.FW, to)...)
			if p.Case.State == project.StateReady && to == project.StateRevision && p.Case.Submission.Recorded {
				o.Blockers = append(o.Blockers, "подання вже зафіксовано")
			}
		}
		v.Transitions = append(v.Transitions, o)
	}
	if st := p.CurrentStep(); st != nil {
		c := *st
		v.CurrentStep = &c
		v.CanApprove = st.Role == me.Role && policy.Allowed(me.Role, "POST /api/approval/decide")
	}
	if me.Name != "" {
		for _, a := range p.Case.Answers {
			if project.SameName(a.Assignee, me.Name) {
				v.MyTasks++
			}
		}
	}
	return v
}

func nextStates(from string) []string {
	var out []string
	for _, to := range []string{
		project.StateSelfAssessment, project.StateInternalAudit, project.StateRevision, project.StateApprovalPending,
		project.StateReady, project.StateExternalReview, project.StatePost, project.StateArchived,
	} {
		tmp := project.Project{}
		tmp.Case.State = from
		if tmp.CanSetState(to) {
			out = append(out, to)
		}
	}
	return out
}

func (s *Server) getMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.meView())
}

func (s *Server) putMe(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Role string `json:"role"`
		Name string `json:"name"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !policy.Valid(b.Role) {
		fail(w, fmt.Errorf("%w: невідома роль", project.ErrInvalid))
		return
	}
	name := strings.Join(strings.Fields(b.Name), " ")
	if r := []rune(name); len(r) > project.MaxPersonName {
		name = string(r[:project.MaxPersonName])
	}
	if b.Role == project.RoleExecutor && name == "" {
		fail(w, fmt.Errorf("%w: для виконавця потрібне ім'я — за ним показуються призначені вам поля", project.ErrInvalid))
		return
	}
	s.mu.Lock()
	set := s.set
	set.Role, set.UserName = b.Role, name
	s.mu.Unlock()
	if err := s.persist(set); err != nil {
		fail(w, err)
		return
	}
	s.mu.Lock()
	s.set = set
	s.mu.Unlock()
	s.audit(who{Role: b.Role, Name: name}, "ROLE", "обрано роль", policy.Label(b.Role))
	writeJSON(w, 200, s.meView())
}

func (s *Server) persist(set Settings) error {
	b, _ := json.MarshalIndent(set, "", "  ")
	return os.WriteFile(s.path, b, 0o600)
}

// ---------- перевірки поля ----------

// canEditField: чи може поточний користувач змінювати текст і докази поля в поточному стані справи.
func (s *Server) canEditField(p *project.Project, me who, code string) bool {
	if !p.ContentEditable() {
		return false
	}
	return policy.CanEditField(me.Role, me.Name, p.Assignee(code), p.Case.State, len(p.OpenComments(code)) > 0)
}

// requireEdit пускає лише тих, хто може змінювати поле; інакше відповідає 403/422.
func (s *Server) requireEdit(w http.ResponseWriter, r *http.Request, code string) (*project.Project, bool) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return nil, false
	}
	me := s.who()
	if n, ok := s.St.FW.Node(code); !ok || n.Kind != "FIELD" || (n.PhDOnly && !strings.EqualFold(p.Program.Level, "PhD")) {
		fail(w, project.ErrUnknownField)
		return nil, false
	}
	if !p.ContentEditable() {
		fail(w, fmt.Errorf("%w: у стані «%s» тексти й докази змінювати не можна (БП-06)", project.ErrLocked, stateLabel(p.Case.State)))
		return nil, false
	}
	if !s.canEditField(p, me, code) {
		why := "це поле вам не призначено"
		if me.Role == project.RoleExecutor && p.Case.State == project.StateRevision {
			why = "у цьому полі немає відкритих зауважень — воно не повернуто вам на доопрацювання"
		}
		s.deny(w, r, why)
		return nil, false
	}
	return p, true
}

// requireContentOpen: для дій без прив'язки до одного поля (докази без поля, факти тощо).
func (s *Server) requireContentOpen(w http.ResponseWriter) (*project.Project, bool) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return nil, false
	}
	if !p.ContentEditable() {
		fail(w, fmt.Errorf("%w: у стані «%s» тексти й докази змінювати не можна (БП-06)", project.ErrLocked, stateLabel(p.Case.State)))
		return nil, false
	}
	return p, true
}

func stateLabel(st string) string {
	return map[string]string{
		project.StateDraft: "Чернетка", project.StateSelfAssessment: "Самооцінювання", project.StateInternalAudit: "Внутрішня перевірка",
		project.StateRevision: "Потрібне доопрацювання", project.StateApprovalPending: "Очікує затвердження",
		project.StateReady: "Готово до подання", project.StateExternalReview: "Зовнішня експертиза",
		project.StatePost: "Після акредитації", project.StateArchived: "Архів",
	}[st]
}

// ---------- призначення, верифікація ----------

func (s *Server) setAssignee(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if _, ok := s.requireContentOpen(w); !ok {
		return
	}
	code := r.PathValue("code")
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.Assign(s.St.FW, code, b.Name, now) }); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

func (s *Server) verifyAnswer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !s.requireAssignedAuditor(w, r) {
		return
	}
	me := s.who()
	code := r.PathValue("code")
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		return p.Verify(s.St.FW, code, b.On, me.label(), now)
	}); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

// ---------- стан справи ----------

func (s *Server) setState(w http.ResponseWriter, r *http.Request) {
	var b struct {
		To     string `json:"to"`
		Reason string `json:"reason"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	cur, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	me := s.who()
	switch {
	case !cur.CanSetState(b.To):
		fail(w, fmt.Errorf("%w: %s → %s", project.ErrTransition, cur.Case.State, b.To))
		return
	case b.To == project.StateExternalReview:
		fail(w, fmt.Errorf("%w: перехід виконує фіксація подання", project.ErrTransition))
		return
	case b.To == project.StatePost:
		fail(w, fmt.Errorf("%w: перехід виконує внесення рішення про акредитацію", project.ErrTransition))
		return
	case cur.Case.State == project.StateApprovalPending:
		fail(w, fmt.Errorf("%w: перехід виконує погодження маршруту", project.ErrTransition))
		return
	}
	if !policy.CanTransition(me.Role, cur.Case.State, b.To) {
		if cur.CanSetState(b.To) {
			s.deny(w, r, fmt.Sprintf("роль «%s» не може виконати перехід «%s» → «%s»", policy.Label(me.Role), stateLabel(cur.Case.State), stateLabel(b.To)))
			return
		}
		fail(w, fmt.Errorf("%w: %s → %s", project.ErrTransition, cur.Case.State, b.To))
		return
	}
	if cur.CanSetState(b.To) {
		clone := *cur
		if bl := clone.Blockers(s.St.FW, b.To); len(bl) == 0 {
			// знімок стану до переходу, щоб можна було порівняти й повернути поля
			_, _ = s.St.CreateSnapshot("Перед переходом: "+cur.Case.State+" → "+b.To, store.SnapState)
		}
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.Advance(s.St.FW, b.To, b.Reason, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) recordSubmission(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ref string `json:"ref"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.RecordSubmission(s.St.FW, b.Ref, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) recordPublication(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL string `json:"url"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.RecordPublication(b.URL, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) recordDecision(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.RecordDecision(b.Text, now) }); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) decideApproval(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Approve bool   `json:"approve"`
		Comment string `json:"comment"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	me := s.who()
	var newState string
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		st, err := p.DecideApproval(me.Role, me.label(), b.Approve, b.Comment, now)
		newState = st
		return err
	})
	if err != nil {
		if errors.Is(err, project.ErrInvalid) && strings.Contains(err.Error(), "інша роль") {
			s.deny(w, r, err.Error())
			return
		}
		fail(w, err)
		return
	}
	if newState == project.StateReady {
		// БП-06: незмінний знімок справи, що йде на подання
		_, _ = s.St.CreateSnapshot("Знімок для подання (БП-06)", store.SnapManual)
	}
	s.getProject(w, r)
}

// ---------- зауваження ----------

var cSeq uint64
var cMu sync.Mutex

func newCommentID() string {
	cMu.Lock()
	defer cMu.Unlock()
	cSeq++
	return fmt.Sprintf("c%d-%d", time.Now().UnixNano()/1e6, cSeq)
}

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	me := s.who()
	out := []project.Comment{}
	for _, c := range p.Case.Comments {
		if code := r.URL.Query().Get("code"); code != "" && c.Code != code {
			continue
		}
		if me.Role == project.RoleExecutor && !project.SameName(p.Assignee(c.Code), me.Name) {
			continue
		}
		out = append(out, c)
	}
	writeJSON(w, 200, map[string]any{"comments": out})
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code     string `json:"code"`
		Kind     string `json:"kind"`
		Severity string `json:"severity"`
		Text     string `json:"text"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	me := s.who()
	if b.Kind == "" {
		b.Kind = project.CommentPlain
	}
	if b.Kind != project.CommentPlain {
		switch me.Role {
		case project.RoleAdmin, project.RoleQuality, project.RoleGuarantor, project.RoleAuditor:
		default:
			s.deny(w, r, "зауваження з типом і критичністю додають аудитор, гарант і координатор; решта залишає звичайні коментарі")
			return
		}
		if !s.requireAssignedAuditor(w, r) {
			return
		}
	}
	if me.Role == project.RoleExecutor {
		if p, err := s.St.Get(); err == nil && !project.SameName(p.Assignee(b.Code), me.Name) {
			s.deny(w, r, "коментувати можна лише призначені вам поля")
			return
		}
	}
	var created project.Comment
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		c, err := p.AddComment(s.St.FW, newCommentID(), b.Code, b.Kind, b.Severity, b.Text, me.Name, me.Role, now)
		if c != nil {
			created = *c
		}
		return err
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"comment": created})
}

func (s *Server) updateComment(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Status     string `json:"status"`
		Resolution string `json:"resolution"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	me := s.who()
	id := r.PathValue("id")
	cur, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	c := cur.FindComment(id)
	if c == nil {
		fail(w, fmt.Errorf("%w: зауваження не знайдено", project.ErrInvalid))
		return
	}
	author := c.Role == me.Role && project.SameName(c.Author, me.Name)
	switch {
	case b.Status == project.CommentOpen:
		if !(author || me.Role == project.RoleAuditor || me.Role == project.RoleQuality || me.Role == project.RoleAdmin) {
			s.deny(w, r, "знову відкрити зауваження може аудитор, його автор або координатор")
			return
		}
	default:
		if !(author || me.Role == project.RoleGuarantor || me.Role == project.RoleQuality || me.Role == project.RoleAdmin) {
			s.deny(w, r, "закрити зауваження може автор або гарант")
			return
		}
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		return p.SetCommentStatus(id, b.Status, b.Resolution, me.label(), now)
	}); err != nil {
		fail(w, err)
		return
	}
	s.listComments(w, r)
}

// requireEvidenceTarget: куди можна додати доказ. Виконавець — лише до призначеного йому поля.
func (s *Server) requireEvidenceTarget(w http.ResponseWriter, r *http.Request, code string) bool {
	if code != "" {
		if _, ok := s.node(code); !ok {
			fail(w, project.ErrUnknownField)
			return false
		}
		_, ok := s.requireEdit(w, r, code)
		return ok
	}
	if _, ok := s.requireContentOpen(w); !ok {
		return false
	}
	if s.who().Role == project.RoleExecutor {
		s.deny(w, r, "виконавець додає докази лише до призначених йому полів: оберіть поле")
		return false
	}
	return true
}

// putLang зберігає мову інтерфейсу ("uk" або "en"). Це налаштування вигляду, а не даних справи, тож доступне всім ролям.
func (s *Server) putLang(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Lang string `json:"lang"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if b.Lang != "uk" && b.Lang != "en" {
		fail(w, fmt.Errorf("%w: підтримуються мови uk та en", project.ErrInvalid))
		return
	}
	s.mu.Lock()
	set := s.set
	set.Lang = b.Lang
	s.mu.Unlock()
	if err := s.saveSettings(set); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]string{"lang": b.Lang})
}
