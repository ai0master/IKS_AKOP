package project

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"akop/internal/framework"
)

// Ролі користувачів (доки 11 і 17 пакета вимог). Тут лише ідентифікатори: права описано в пакеті policy.
const (
	RoleAdmin     = "ADMIN"
	RoleQuality   = "QUALITY"   // координатор якості
	RoleHead      = "HEAD"      // керівник підрозділу
	RoleGuarantor = "GUARANTOR" // гарант ОП
	RoleExecutor  = "EXECUTOR"  // виконавець (НПП, працівник підрозділу)
	RoleAuditor   = "AUDITOR"   // внутрішній аудитор
	RoleExpert    = "EXPERT"    // зовнішній експерт (лише читання)
)

// Типи й рівні зауважень внутрішнього аудиту.
const (
	CommentMissingEvidence = "MISSING_EVIDENCE"
	CommentOutdated        = "OUTDATED"
	CommentIncomplete      = "INCOMPLETE"
	CommentTechnical       = "TECHNICAL"
	CommentPlain           = "COMMENT"

	SevInfo     = "INFO"
	SevMinor    = "MINOR"
	SevCritical = "CRITICAL"

	CommentOpen     = "OPEN"
	CommentResolved = "RESOLVED"
	CommentWontFix  = "WONT_FIX"
)

// Обмеження коментарів.
const (
	MaxCommentText   = 3000
	MaxCommentAnswer = 2000
	MaxPersonName    = 120
)

// Comment — зауваження або коментар до поля форми (внутрішній аудит, обговорення гаранта з виконавцем).
type Comment struct {
	ID         string `xml:"id,attr" json:"id"`
	Code       string `xml:"code,attr" json:"code"` // код поля
	Kind       string `xml:"kind,attr" json:"kind"`
	Severity   string `xml:"severity,attr" json:"severity"`
	Status     string `xml:"status,attr" json:"status"`
	Author     string `xml:"author,attr" json:"author"`
	Role       string `xml:"role,attr" json:"role"`
	CreatedAt  string `xml:"createdAt,attr" json:"createdAt"`
	UpdatedAt  string `xml:"updatedAt,attr" json:"updatedAt"`
	ClosedBy   string `xml:"closedBy,attr,omitempty" json:"closedBy,omitempty"`
	Text       string `xml:"text" json:"text"`
	Resolution string `xml:"resolution,omitempty" json:"resolution,omitempty"` // відповідь виконавця/гаранта
}

// ApprovalStep — крок внутрішнього маршруту погодження.
type ApprovalStep struct {
	N       int    `xml:"n,attr" json:"n"`
	Title   string `xml:"title,attr" json:"title"`
	Role    string `xml:"role,attr" json:"role"` // роль, яка може вирішити крок
	Status  string `xml:"status,attr" json:"status"`
	By      string `xml:"by,attr,omitempty" json:"by,omitempty"`
	At      string `xml:"at,attr,omitempty" json:"at,omitempty"`
	Comment string `xml:"comment,omitempty" json:"comment,omitempty"`
}

// Стани кроку погодження.
const (
	StepPending  = "PENDING"
	StepApproved = "APPROVED"
	StepRejected = "REJECTED"
)

// Approval — маршрут погодження поточного кола.
type Approval struct {
	Round int            `xml:"round,attr" json:"round"`
	Steps []ApprovalStep `xml:"steps>step" json:"steps"`
}

// Decision — рішення про акредитацію (вносить координатор після зовнішньої експертизи).
type Decision struct {
	Recorded bool   `xml:"recorded,attr" json:"recorded"`
	At       string `xml:"at,attr,omitempty" json:"at,omitempty"`
	Text     string `xml:"text,omitempty" json:"text,omitempty"`
}

// Publication — фіксація оприлюднення ВС на сайті ЗВО (БП-07).
type Publication struct {
	Recorded bool   `xml:"recorded,attr" json:"recorded"`
	At       string `xml:"at,attr,omitempty" json:"at,omitempty"`
	URL      string `xml:"url,attr,omitempty" json:"url,omitempty"`
}

// Помилки робочого процесу.
var (
	ErrBlocked = fmt.Errorf("перехід заблоковано")
	ErrLocked  = fmt.Errorf("зміни заборонені у цьому стані справи")
)

// defaultRoute — типовий маршрут погодження (док. 11, крок 3).
var defaultRoute = []ApprovalStep{
	{N: 1, Title: "Завідувач кафедри", Role: RoleHead},
	{N: 2, Title: "Декан факультету", Role: RoleHead},
	{N: 3, Title: "Відділ якості", Role: RoleQuality},
	{N: 4, Title: "Проректор", Role: RoleHead},
}

// ContentEditable: чи можна змінювати тексти й докази (БП-06: після затвердження — ні).
func (p *Project) ContentEditable() bool {
	switch p.Case.State {
	case StateDraft, StateSelfAssessment, StateRevision:
		return true
	}
	return false
}

// MarksEditable: чи можна ставити позначки «перенесено» (від готовності до подання й до фіксації подання).
func (p *Project) MarksEditable() bool {
	return p.Case.State == StateReady && !p.Case.Submission.Recorded
}

// OpenComments повертає відкриті зауваження до поля (code=="" — усі).
func (p *Project) OpenComments(code string) []Comment {
	var out []Comment
	for _, c := range p.Case.Comments {
		if c.Status == CommentOpen && (code == "" || c.Code == code) && c.Kind != CommentPlain {
			out = append(out, c)
		}
	}
	return out
}

// IsVerified: текст поля верифіковано аудитором і з того часу не змінювався.
func (p *Project) IsVerified(code string) bool {
	a := p.Find(code)
	return a != nil && a.VerifiedHash != "" && a.VerifiedHash == a.Hash && strings.TrimSpace(a.Text) != ""
}

// Assignee повертає відповідального за поле.
func (p *Project) Assignee(code string) string {
	if a := p.Find(code); a != nil {
		return a.Assignee
	}
	return ""
}

func cleanName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > MaxPersonName {
		r = r[:MaxPersonName]
	}
	return string(r)
}

// SameName порівнює імена без урахування регістру й зайвих пропусків.
func SameName(a, b string) bool {
	a, b = strings.ToLower(cleanName(a)), strings.ToLower(cleanName(b))
	return a != "" && a == b
}

// Assign призначає відповідального виконавця поля (порожнє ім'я знімає призначення).
func (p *Project) Assign(fw *framework.Framework, code, name string, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	name = cleanName(name)
	a := p.ensure(n)
	if a.Assignee == name {
		return nil
	}
	a.Assignee, a.AssigneeAt = name, ts(now)
	if name == "" {
		p.logf(now, "Поле %s: призначення знято", code)
	} else {
		p.logf(now, "Поле %s: відповідальний — %s", code, name)
	}
	return nil
}

// Verify верифікує (або знімає верифікацію) текст поля. Лише під час внутрішнього аудиту.
func (p *Project) Verify(fw *framework.Framework, code string, on bool, by string, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	if p.Case.State != StateInternalAudit {
		return fmt.Errorf("%w: верифікація можлива лише під час внутрішнього аудиту", ErrLocked)
	}
	a := p.ensure(n)
	if on {
		if strings.TrimSpace(a.Text) == "" {
			return ErrEmpty
		}
		if !a.Ready {
			return fmt.Errorf("%w: текст не передано на перевірку", ErrInvalid)
		}
		if len(p.OpenComments(code)) > 0 {
			return fmt.Errorf("%w: у полі є відкриті зауваження", ErrInvalid)
		}
		a.VerifiedHash, a.VerifiedBy = a.Hash, by
	} else {
		a.VerifiedHash, a.VerifiedBy = "", by
	}
	a.VerifiedAt = ts(now)
	p.logf(now, "Поле %s: %s", code, map[bool]string{true: "верифіковано аудитором", false: "верифікацію знято"}[on])
	return nil
}

var commentKinds = map[string]bool{CommentMissingEvidence: true, CommentOutdated: true, CommentIncomplete: true, CommentTechnical: true, CommentPlain: true}
var severities = map[string]bool{SevInfo: true, SevMinor: true, SevCritical: true}

// AddComment додає коментар чи зауваження до поля. Коментарі типу COMMENT не блокують процес.
func (p *Project) AddComment(fw *framework.Framework, id, code, kind, sev, text, author, role string, now time.Time) (*Comment, error) {
	if _, err := p.field(fw, code); err != nil {
		return nil, err
	}
	if p.Case.State == StateArchived {
		return nil, fmt.Errorf("%w: справу архівовано", ErrLocked)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, ErrEmpty
	}
	if Len(text) > MaxCommentText {
		return nil, fmt.Errorf("%w: текст зауваження задовгий", ErrInvalid)
	}
	if kind == "" {
		kind = CommentPlain
	}
	if !commentKinds[kind] {
		return nil, fmt.Errorf("%w: невідомий тип зауваження", ErrInvalid)
	}
	if kind == CommentPlain {
		sev = SevInfo
	} else if !severities[sev] {
		return nil, fmt.Errorf("%w: невідомий рівень критичності", ErrInvalid)
	}
	c := Comment{ID: id, Code: code, Kind: kind, Severity: sev, Status: CommentOpen, Author: cleanName(author), Role: role, CreatedAt: ts(now), UpdatedAt: ts(now), Text: text}
	if kind == CommentPlain {
		c.Status = CommentOpen
	}
	p.Case.Comments = append(p.Case.Comments, c)
	p.logf(now, "Поле %s: %s", code, map[bool]string{true: "додано коментар", false: "додано зауваження (" + sev + ")"}[kind == CommentPlain])
	return &p.Case.Comments[len(p.Case.Comments)-1], nil
}

// SetCommentStatus змінює статус зауваження; WONT_FIX вимагає обґрунтування.
func (p *Project) SetCommentStatus(id, status, resolution, by string, now time.Time) error {
	for i := range p.Case.Comments {
		c := &p.Case.Comments[i]
		if c.ID != id {
			continue
		}
		if status != CommentOpen && status != CommentResolved && status != CommentWontFix {
			return fmt.Errorf("%w: невідомий статус", ErrInvalid)
		}
		resolution = strings.TrimSpace(resolution)
		if status == CommentWontFix && resolution == "" {
			return fmt.Errorf("%w: для «не виправлятиму» потрібне обґрунтування", ErrInvalid)
		}
		if Len(resolution) > MaxCommentAnswer {
			return fmt.Errorf("%w: відповідь задовга", ErrInvalid)
		}
		c.Status = status
		if resolution != "" {
			c.Resolution = resolution
		}
		c.ClosedBy = ""
		if status != CommentOpen {
			c.ClosedBy = by
		}
		c.UpdatedAt = ts(now)
		p.logf(now, "Поле %s: зауваження — %s", c.Code, map[string]string{CommentOpen: "відкрито знову", CommentResolved: "вирішено", CommentWontFix: "не виправлятиметься"}[status])
		return nil
	}
	return fmt.Errorf("%w: зауваження не знайдено", ErrInvalid)
}

// DeleteComment видаляє коментар (лише власні та лише тип COMMENT — перевіряє виклик).
func (p *Project) FindComment(id string) *Comment {
	for i := range p.Case.Comments {
		if p.Case.Comments[i].ID == id {
			return &p.Case.Comments[i]
		}
	}
	return nil
}

func codesList(codes []string) string {
	sort.Strings(codes)
	if len(codes) > 6 {
		return strings.Join(codes[:6], ", ") + fmt.Sprintf(" та ще %d", len(codes)-6)
	}
	return strings.Join(codes, ", ")
}

// Blockers повертає причини, через які перехід у стан to зараз неможливий (порожній список — можна).
func (p *Project) Blockers(fw *framework.Framework, to string) []string {
	var out []string
	fields := fw.Fields(p.Program.Level)
	notReady, notVerified := []string{}, []string{}
	for _, n := range fields {
		a := p.Find(n.Code)
		if a == nil || strings.TrimSpace(a.Text) == "" || !a.Ready {
			notReady = append(notReady, n.Code)
		}
		if !p.IsVerified(n.Code) {
			notVerified = append(notVerified, n.Code)
		}
	}
	from := p.Case.State
	switch {
	case to == StateInternalAudit && (from == StateSelfAssessment || from == StateRevision):
		if len(notReady) > 0 {
			out = append(out, fmt.Sprintf("%d полів не заповнено або не передано на перевірку (позначте готовими): %s", len(notReady), codesList(notReady)))
		}
	case to == StateApprovalPending:
		if len(notVerified) > 0 {
			out = append(out, fmt.Sprintf("БП-01: %d полів не верифіковано аудитором: %s", len(notVerified), codesList(notVerified)))
		}
		for _, c := range p.OpenComments("") {
			if c.Severity == SevCritical {
				out = append(out, fmt.Sprintf("відкрите критичне зауваження до поля %s", c.Code))
				break
			}
		}
	case to == StateRevision && from == StateInternalAudit:
		if len(p.OpenComments("")) == 0 {
			out = append(out, "немає відкритих зауважень, які потребують доопрацювання")
		}
	}
	return out
}

// Advance виконує ручний перехід стану за таблицею та умовами док. 17. Автоматичні переходи
// (подання, погодження, рішення) мають власні методи.
func (p *Project) Advance(fw *framework.Framework, to, reason string, now time.Time) error {
	from := p.Case.State
	if !p.CanSetState(to) {
		return fmt.Errorf("%w: %s → %s", ErrTransition, from, to)
	}
	switch {
	case to == StateExternalReview:
		return fmt.Errorf("%w: перехід виконує фіксація подання", ErrTransition)
	case to == StatePost:
		return fmt.Errorf("%w: перехід виконує внесення рішення про акредитацію", ErrTransition)
	case from == StateApprovalPending:
		return fmt.Errorf("%w: перехід виконує погодження маршруту", ErrTransition)
	}
	reason = strings.TrimSpace(reason)
	if bl := p.Blockers(fw, to); len(bl) > 0 {
		return fmt.Errorf("%w: %s", ErrBlocked, strings.Join(bl, "; "))
	}
	if from == StateReady && to == StateRevision {
		if reason == "" {
			return fmt.Errorf("%w: вкажіть причину повернення", ErrInvalid)
		}
		if p.Case.Submission.Recorded {
			return fmt.Errorf("%w: подання вже зафіксовано", ErrTransition)
		}
	}
	if from == StatePost && to == StateArchived {
		var open []string
		for _, r := range p.Case.Remarks {
			if r.Status == StatusOpen || r.Status == StatusProgress {
				open = append(open, r.ID)
			}
		}
		if len(open) > 0 && reason == "" {
			return fmt.Errorf("%w: у плані заходів лишилося невиконаних пунктів: %d; вкажіть коментар координатора, щоб закрити рішенням", ErrBlocked, len(open))
		}
	}
	if from == StateInternalAudit && to == StateRevision {
		// поля із зауваженнями повертаються виконавцям: потрібно виправити й передати знову
		seen := map[string]bool{}
		for _, c := range p.OpenComments("") {
			if seen[c.Code] {
				continue
			}
			seen[c.Code] = true
			if a := p.Find(c.Code); a != nil {
				a.Ready, a.VerifiedHash, a.UpdatedAt = false, "", ts(now)
				a.Version++
			}
		}
	}
	if to == StateApprovalPending {
		p.startApproval()
	}
	if err := p.SetState(to, now); err != nil {
		return err
	}
	if reason != "" {
		p.logf(now, "Причина: %s", reason)
	}
	return nil
}

func (p *Project) startApproval() {
	steps := make([]ApprovalStep, len(defaultRoute))
	copy(steps, defaultRoute)
	for i := range steps {
		steps[i].Status = StepPending
	}
	p.Case.Approval = Approval{Round: p.Case.Approval.Round + 1, Steps: steps}
}

// CurrentStep повертає перший нерозв'язаний крок маршруту.
func (p *Project) CurrentStep() *ApprovalStep {
	if p.Case.State != StateApprovalPending {
		return nil
	}
	for i := range p.Case.Approval.Steps {
		if p.Case.Approval.Steps[i].Status == StepPending {
			return &p.Case.Approval.Steps[i]
		}
	}
	return nil
}

// DecideApproval фіксує рішення за поточним кроком. Відхилення повертає справу на доопрацювання,
// останнє погодження переводить у «Готово до подання». Повертає новий стан справи.
func (p *Project) DecideApproval(role, by string, approve bool, comment string, now time.Time) (string, error) {
	st := p.CurrentStep()
	if st == nil {
		return "", fmt.Errorf("%w: немає кроку, що очікує рішення", ErrTransition)
	}
	if st.Role != role {
		return "", fmt.Errorf("%w: цей крок («%s») вирішує інша роль", ErrInvalid, st.Title)
	}
	comment = strings.TrimSpace(comment)
	if !approve && comment == "" {
		return "", fmt.Errorf("%w: для відхилення потрібен коментар", ErrInvalid)
	}
	if Len(comment) > MaxCommentAnswer {
		return "", fmt.Errorf("%w: коментар задовгий", ErrInvalid)
	}
	st.By, st.At, st.Comment = cleanName(by), ts(now), comment
	if !approve {
		st.Status = StepRejected
		p.logf(now, "Погодження, крок %d «%s»: відхилено — %s", st.N, st.Title, comment)
		p.Case.State, p.Case.StateAt = StateRevision, ts(now)
		p.logf(now, "Стан справи: %s → %s", StateApprovalPending, StateRevision)
		return StateRevision, nil
	}
	st.Status = StepApproved
	p.logf(now, "Погодження, крок %d «%s»: погоджено", st.N, st.Title)
	if p.CurrentStep() == nil {
		p.Case.State, p.Case.StateAt = StateReady, ts(now)
		p.logf(now, "Стан справи: %s → %s (усі кроки погоджено; створюється знімок для подання)", StateApprovalPending, StateReady)
		return StateReady, nil
	}
	return StateApprovalPending, nil
}

// RecordPublication фіксує оприлюднення ВС на сайті ЗВО.
func (p *Project) RecordPublication(link string, now time.Time) error {
	if !p.Case.Submission.Recorded {
		return fmt.Errorf("%w: спершу зафіксуйте подання", ErrNoSubmission)
	}
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%w: потрібне повне посилання http(s)://…", ErrInvalid)
	}
	p.Case.Publication = Publication{Recorded: true, At: ts(now), URL: u.String()}
	p.logf(now, "Зафіксовано оприлюднення ВС на сайті: %s", u.String())
	return nil
}

// RecordDecision вносить рішення про акредитацію й переводить справу у стан «Після акредитації».
func (p *Project) RecordDecision(text string, now time.Time) error {
	if p.Case.State != StateExternalReview {
		return fmt.Errorf("%w: рішення вноситься у стані «Зовнішня експертиза»", ErrTransition)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ErrEmpty
	}
	if Len(text) > MaxCommentText {
		return fmt.Errorf("%w: текст рішення задовгий", ErrInvalid)
	}
	p.Case.Decision = Decision{Recorded: true, At: ts(now), Text: text}
	p.logf(now, "Внесено рішення про акредитацію")
	p.Case.State, p.Case.StateAt = StatePost, ts(now)
	p.logf(now, "Стан справи: %s → %s", StateExternalReview, StatePost)
	return nil
}
