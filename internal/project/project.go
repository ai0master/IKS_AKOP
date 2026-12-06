// Package project містить модель справи акредитації та правила її зміни.
package project

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/framework"
)

// SchemaVersion — версія формату project.xml.
const SchemaVersion = 1

// Стани справи.
const (
	StateDraft           = "DRAFT"
	StateSelfAssessment  = "SELF_ASSESSMENT"
	StateInternalAudit   = "INTERNAL_AUDIT"
	StateRevision        = "REVISION_REQUIRED"
	StateApprovalPending = "APPROVAL_PENDING"
	StateReady           = "READY_FOR_SUBMISSION"
	StateExternalReview  = "EXTERNAL_REVIEW"
	StatePost            = "POST_ACCREDITATION"
	StateArchived        = "ARCHIVED"
)

var transitions = map[string][]string{
	StateDraft:           {StateSelfAssessment},
	StateSelfAssessment:  {StateInternalAudit},
	StateInternalAudit:   {StateRevision, StateApprovalPending},
	StateRevision:        {StateInternalAudit, StateApprovalPending},
	StateApprovalPending: {StateReady, StateRevision},
	StateReady:           {StateExternalReview, StateRevision},
	StateExternalReview:  {StatePost},
	StatePost:            {StateArchived},
}

// Program — відомості про освітню програму.
type Program struct {
	EdboID string `xml:"edboId,attr" json:"edboId"`
	Name   string `xml:"name,attr" json:"name"`
	Level  string `xml:"level,attr" json:"level"` // B, M, PhD
}

// Answer — відповідь на поле форми ВС.
type Answer struct {
	Code      string `xml:"code,attr" json:"code"`
	Type      string `xml:"type,attr" json:"type"`
	Ready     bool   `xml:"ready,attr" json:"ready"`
	Version   int    `xml:"version,attr" json:"version"`
	Hash      string `xml:"hash,attr" json:"hash"`
	BaseHash  string `xml:"baseHash,attr" json:"baseHash"`
	UpdatedAt string `xml:"updatedAt,attr" json:"updatedAt"`
	Text      string `xml:"text" json:"text"`

	Assignee     string `xml:"assignee,attr,omitempty" json:"assignee,omitempty"` // відповідальний виконавець
	AssigneeAt   string `xml:"assigneeAt,attr,omitempty" json:"assigneeAt,omitempty"`
	VerifiedHash string `xml:"verifiedHash,attr,omitempty" json:"verifiedHash,omitempty"` // хеш тексту, який верифікував аудитор
	VerifiedAt   string `xml:"verifiedAt,attr,omitempty" json:"verifiedAt,omitempty"`
	VerifiedBy   string `xml:"verifiedBy,attr,omitempty" json:"verifiedBy,omitempty"`

	SubmittedHash string        `xml:"submittedHash,attr,omitempty" json:"submittedHash,omitempty"` // хеш тексту, поданого виконавцем гаранту
	SubmittedAt   string        `xml:"submittedAt,attr,omitempty" json:"submittedAt,omitempty"`
	SubmittedBy   string        `xml:"submittedBy,attr,omitempty" json:"submittedBy,omitempty"`
	History       []TextVersion `xml:"history>v" json:"history,omitempty"` // БП-04: історія версій тексту
}

// Evidence — доказ (файл або посилання).
type Evidence struct {
	ID         string `xml:"id,attr" json:"id"`
	Kind       string `xml:"kind,attr" json:"kind"` // FILE, URL
	File       string `xml:"file,attr,omitempty" json:"file,omitempty"`
	URL        string `xml:"url,attr,omitempty" json:"url,omitempty"`
	SHA256     string `xml:"sha256,attr,omitempty" json:"sha256,omitempty"`
	Title      string `xml:"title,attr" json:"title"`
	ApprovedAt string `xml:"approvedAt,attr,omitempty" json:"approvedAt,omitempty"`
	ValidUntil string `xml:"validUntil,attr,omitempty" json:"validUntil,omitempty"`

	Version    int         `xml:"version,attr,omitempty" json:"version,omitempty"` // номер поточної версії файлу (1, якщо не замінювався)
	Versions   []EvVersion `xml:"versions>v" json:"versions,omitempty"`            // попередні версії
	LibraryID  string      `xml:"libraryId,attr,omitempty" json:"libraryId,omitempty"`
	LibVersion int         `xml:"libVersion,attr,omitempty" json:"libVersion,omitempty"`
	Purpose    string      `xml:"purpose,attr,omitempty" json:"purpose,omitempty"`     // "" — доказ ВС; SUBMISSION_PROOF; EG_RESPONSE
	Request    string      `xml:"request,attr,omitempty" json:"request,omitempty"`     // id запиту ЕГ, до якого додано матеріал
	CheckCode  int         `xml:"checkCode,attr,omitempty" json:"checkCode,omitempty"` // HTTP-статус останньої перевірки посилання
	CheckAt    string      `xml:"checkAt,attr,omitempty" json:"checkAt,omitempty"`
	CheckError string      `xml:"checkError,attr,omitempty" json:"checkError,omitempty"`
}

// Link — зв'язок доказу з полем.
type Link struct {
	Answer   string `xml:"answer,attr" json:"answer"`
	Evidence string `xml:"evidence,attr" json:"evidence"`
}

// Факт: твердження з тексту поля, яке підтверджує конкретний доказ.
const (
	VerdictSupports    = "SUPPORTS"    // документ прямо підтверджує
	VerdictPartial     = "PARTIAL"     // підтверджує частково або цитату не вдалося перевірити
	VerdictNotFound    = "NOT_FOUND"   // у документі не знайдено
	VerdictContradicts = "CONTRADICTS" // документ суперечить твердженню
)

// Fact — «картка факту»: що саме стверджується, чим це підтверджено і де в документі.
type Fact struct {
	ID        string `xml:"id,attr" json:"id"`
	Answer    string `xml:"answer,attr" json:"answer"`     // код поля
	Evidence  string `xml:"evidence,attr" json:"evidence"` // id доказу
	Claim     string `xml:"claim" json:"claim"`
	Locator   string `xml:"locator,attr,omitempty" json:"locator,omitempty"`   // «с. 5, п. 3.2»
	Verified  bool   `xml:"verified,attr,omitempty" json:"verified,omitempty"` // перевірено людиною
	Verdict   string `xml:"verdict,attr,omitempty" json:"verdict,omitempty"`   // результат AI-перевірки
	Quote     string `xml:"quote,omitempty" json:"quote,omitempty"`
	Note      string `xml:"note,omitempty" json:"note,omitempty"`
	CheckedAt string `xml:"checkedAt,attr,omitempty" json:"checkedAt,omitempty"`
	CheckedBy string `xml:"checkedBy,attr,omitempty" json:"checkedBy,omitempty"` // модель
}

// Обмеження полів факту.
const (
	MaxClaim   = 400
	MaxLocator = 120
)

// Зауваження експертів і план їх усунення (постакредитаційний моніторинг).
const (
	RemarkEG  = "eg"  // звіт експертної групи
	RemarkGER = "ger" // експертний висновок ГЕР
	RemarkOwn = "own" // додано вручну

	KindWeakness       = "weakness"       // слабкі сторони й рекомендації ЕГ за критерієм
	KindDefect         = "defect"         // «Обґрунтування ГЕР» за підкритерієм
	KindRecommendation = "recommendation" // пункт рекомендацій ГЕР
	KindOwn            = "own"

	StatusOpen      = "open"
	StatusProgress  = "progress"
	StatusDone      = "done"
	StatusDismissed = "dismissed" // не потребує дії (з поясненням у полі «Що зроблено»)
)

// Обмеження полів зауваження.
const (
	MaxRemarkText   = 4000
	MaxRemarkAction = 3000
	MaxRemarkShort  = 200
)

// Remark — зауваження експертів і хід його усунення.
type Remark struct {
	ID        string   `xml:"id,attr" json:"id"`
	Source    string   `xml:"source,attr" json:"source"`
	Criterion int      `xml:"criterion,attr" json:"criterion"`
	Sub       string   `xml:"sub,attr,omitempty" json:"sub,omitempty"` // «2.4»
	Kind      string   `xml:"kind,attr" json:"kind"`
	Page      int      `xml:"page,attr,omitempty" json:"page,omitempty"` // сторінка в документі-джерелі
	Status    string   `xml:"status,attr" json:"status"`
	Owner     string   `xml:"owner,attr,omitempty" json:"owner,omitempty"`
	Due       string   `xml:"due,attr,omitempty" json:"due,omitempty"` // РРРР-ММ-ДД
	UpdatedAt string   `xml:"updatedAt,attr,omitempty" json:"updatedAt,omitempty"`
	Text      string   `xml:"text" json:"text"`
	Action    string   `xml:"action,omitempty" json:"action,omitempty"`
	FactIDs   []string `xml:"factIds>id" json:"factIds"` // картки фактів, що підтверджують усунення
}

// CritLevel — рівні відповідності критерію за висновками ЕГ і ГЕР.
type CritLevel struct {
	N         int    `xml:"n,attr" json:"n"`
	EG        string `xml:"eg,attr,omitempty" json:"eg,omitempty"`   // A–F або «—» (не застосовується)
	GER       string `xml:"ger,attr,omitempty" json:"ger,omitempty"` // те саме
	Strengths string `xml:"strengths,omitempty" json:"strengths,omitempty"`
	Reason    string `xml:"reason,omitempty" json:"reason,omitempty"` // обґрунтування рівня експертною групою
}

// ExpertInfo — відомості з імпортованих звіту ЕГ і висновку ГЕР.
type ExpertInfo struct {
	ProgramID   string      `xml:"programId,attr,omitempty" json:"programId,omitempty"`
	ProgramName string      `xml:"programName,attr,omitempty" json:"programName,omitempty"`
	EGFile      string      `xml:"egFile,attr,omitempty" json:"egFile,omitempty"`
	EGVisit     string      `xml:"egVisit,attr,omitempty" json:"egVisit,omitempty"`
	EGDecision  string      `xml:"egDecision,attr,omitempty" json:"egDecision,omitempty"`
	GERFile     string      `xml:"gerFile,attr,omitempty" json:"gerFile,omitempty"`
	GERDate     string      `xml:"gerDate,attr,omitempty" json:"gerDate,omitempty"`
	GERCase     string      `xml:"gerCase,attr,omitempty" json:"gerCase,omitempty"`
	GERVotes    string      `xml:"gerVotes,attr,omitempty" json:"gerVotes,omitempty"`
	GERDecision string      `xml:"gerDecision,attr,omitempty" json:"gerDecision,omitempty"`
	Levels      []CritLevel `xml:"levels>level" json:"levels"`
}

// RemarkID — стабільний id: повторний імпорт того самого документа не створює дублів.
func RemarkID(source string, crit int, sub, kind, text string) string {
	norm := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	h := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%s|%s|%s", source, crit, sub, kind, norm)))
	return "r-" + hex.EncodeToString(h[:])[:12]
}

// PruneRefs прибирає із зауважень посилання на факти, яких уже немає.
func (c *Case) PruneRefs() {
	have := map[string]bool{}
	for _, f := range c.Facts {
		have[f.ID] = true
	}
	for i := range c.Remarks {
		r := &c.Remarks[i]
		var keep []string
		for _, id := range r.FactIDs {
			if have[id] {
				keep = append(keep, id)
			}
		}
		if len(keep) != len(r.FactIDs) {
			r.FactIDs = keep
		}
	}
}

// Component — освітній компонент (ОК) із матриці забезпечення ПРН.
type Component struct {
	Code     string   `xml:"code,attr" json:"code"` // «ОК17»
	Name     string   `xml:"name,attr" json:"name"`
	Credits  float64  `xml:"credits,attr,omitempty" json:"credits,omitempty"` // кредити ЄКТС (0 — невідомо)
	Elective bool     `xml:"elective,attr,omitempty" json:"elective,omitempty"`
	Planned  []string `xml:"planned>n" json:"planned"` // ПРН за матрицею ОП
	Scanned  bool     `xml:"scanned,attr,omitempty" json:"scanned,omitempty"`
	Declared []string `xml:"declared>n" json:"declared"`                  // ПРН, які названо в РПНД
	DocID    string   `xml:"docId,attr,omitempty" json:"docId,omitempty"` // файл РПНД у «Джерелах ОП» (лише на цьому ПК)
	DocName  string   `xml:"docName,attr,omitempty" json:"docName,omitempty"`
	RuLit    int      `xml:"ruLit,attr,omitempty" json:"ruLit,omitempty"` // кількість джерел із ознаками російської мови
	RuSample string   `xml:"ruSample,omitempty" json:"ruSample,omitempty"`
}

// Matrix — матриця забезпечення програмних результатів навчання (ПРН) освітніми компонентами
// і те, що за ПРН заявлено в РПНД кожного компонента.
type Matrix struct {
	UpdatedAt  string      `xml:"updatedAt,attr,omitempty" json:"updatedAt,omitempty"`
	Source     string      `xml:"source,attr,omitempty" json:"source,omitempty"`
	Outcomes   []string    `xml:"outcomes>n" json:"outcomes"` // номери ПРН за зростанням
	Components []Component `xml:"components>component" json:"components"`
}

// Deadline — власний термін гаранта (подання, засідання, збір документів тощо).
type Deadline struct {
	ID        string `xml:"id,attr" json:"id"`
	Date      string `xml:"date,attr" json:"date"` // РРРР-ММ-ДД
	Done      bool   `xml:"done,attr,omitempty" json:"done,omitempty"`
	Deleted   bool   `xml:"deleted,attr,omitempty" json:"deleted,omitempty"` // видалено; запис лишається, щоб видалення поширилось при злитті
	UpdatedAt string `xml:"updatedAt,attr,omitempty" json:"updatedAt,omitempty"`
	Title     string `xml:"title" json:"title"`
	Note      string `xml:"note,omitempty" json:"note,omitempty"`
}

// Обмеження полів терміну.
const (
	MaxDeadlineTitle = 200
	MaxDeadlineNote  = 1000
)

// Mark — позначка «перенесено в НАЗЯВО».
type Mark struct {
	Code string `xml:"code,attr" json:"code"`
	At   string `xml:"at,attr" json:"at"`
	Hash string `xml:"hash,attr" json:"hash"` // хеш тексту на момент перенесення
}

// Submission — факт подання ВС у НАЗЯВО.
type Submission struct {
	Recorded bool   `xml:"recorded,attr" json:"recorded"`
	At       string `xml:"at,attr,omitempty" json:"at,omitempty"`
	Ref      string `xml:"ref,attr,omitempty" json:"ref,omitempty"`
}

// LogEntry — запис журналу дій.
type LogEntry struct {
	ID  string `xml:"id,attr" json:"id"`
	At  string `xml:"at,attr" json:"at"`
	By  string `xml:"by,attr,omitempty" json:"by,omitempty"` // хто зробив (роль і ім'я)
	Msg string `xml:"msg,attr" json:"msg"`
}

// Case — справа акредитації.
type Case struct {
	State            string      `xml:"state,attr" json:"state"`
	StateAt          string      `xml:"stateAt,attr" json:"stateAt"`
	FrameworkVersion string      `xml:"frameworkVersion,attr" json:"frameworkVersion"`
	Answers          []Answer    `xml:"answers>answer" json:"answers"`
	Evidence         []Evidence  `xml:"evidence>item" json:"evidence"`
	Links            []Link      `xml:"links>link" json:"links"`
	Facts            []Fact      `xml:"facts>fact" json:"facts"`
	Expert           ExpertInfo  `xml:"expert" json:"expert"`
	Remarks          []Remark    `xml:"remarks>remark" json:"remarks"`
	Deadlines        []Deadline  `xml:"deadlines>deadline" json:"deadlines"`
	Matrix           Matrix      `xml:"matrix" json:"matrix"`
	Marks            []Mark      `xml:"transferMarks>mark" json:"marks"`
	Submission       Submission  `xml:"submission" json:"submission"`
	Publication      Publication `xml:"publication" json:"publication"`
	Decision         Decision    `xml:"decision" json:"decision"`
	Comments         []Comment   `xml:"comments>comment" json:"comments"`
	Approval         Approval    `xml:"approval" json:"approval"`
	Log              []LogEntry  `xml:"log>entry" json:"log"`

	Passport Passport        `xml:"passport" json:"passport"`
	Auditors []AuditorRef    `xml:"auditors>auditor" json:"auditors"`
	Scores   []Score         `xml:"scores>score" json:"scores"`
	Requests []ExpertRequest `xml:"requests>request" json:"requests"`
	Syllabi  []Syllabus      `xml:"syllabi>syllabus" json:"syllabi"`
}

// Project — корінь файлу project.xml.
type Project struct {
	XMLName       xml.Name `xml:"akopProject" json:"-"`
	SchemaVersion int      `xml:"schemaVersion,attr" json:"schemaVersion"`
	ProjectID     string   `xml:"projectId,attr" json:"projectId"`
	Revision      int      `xml:"revision,attr" json:"revision"`
	SavedAt       string   `xml:"savedAt,attr" json:"savedAt"`
	SavedBy       string   `xml:"savedBy,attr" json:"savedBy"`
	Program       Program  `xml:"program" json:"program"`
	Case          Case     `xml:"case" json:"case"`

	Actor string `xml:"-" json:"-"` // хто виконує поточну зміну (для журналу); не зберігається
}

// HashText повертає хеш тексту.
func HashText(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// Len рахує довжину тексту в символах (рунах).
func Len(s string) int { return utf8.RuneCountInString(s) }

// Помилки.
var (
	ErrUnknownField = errors.New("невідоме або незастосовне поле")
	ErrOverLimit    = errors.New("текст перевищує ліміт символів")
	ErrEmpty        = errors.New("текст порожній")
	ErrInvalid      = errors.New("недопустиме значення")
	ErrTransition   = errors.New("недопустимий перехід стану")
	ErrNotTransfer  = errors.New("не всі поля перенесено в НАЗЯВО (БП-09)")
	ErrNoSubmission = errors.New("подання не зафіксовано (БП-05)")
)

// New створює порожню справу.
func New(id string, p Program, fw *framework.Framework, now time.Time) *Project {
	pr := &Project{SchemaVersion: SchemaVersion, ProjectID: id, Revision: 1, Program: p}
	pr.Case = Case{State: StateDraft, StateAt: ts(now), FrameworkVersion: fw.Version}
	pr.logf(now, "Створено справу для ОП «%s»", p.Name)
	return pr
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func (p *Project) logf(now time.Time, f string, a ...any) {
	p.Case.Log = append(p.Case.Log, LogEntry{ID: fmt.Sprintf("%d-%d", now.UnixNano(), len(p.Case.Log)), At: ts(now), By: p.Actor, Msg: fmt.Sprintf(f, a...)})
}

// Log додає запис у журнал.
func (p *Project) Log(now time.Time, f string, a ...any) { p.logf(now, f, a...) }

// Find повертає відповідь за кодом (nil, якщо ще не створена).
func (p *Project) Find(code string) *Answer {
	for i := range p.Case.Answers {
		if p.Case.Answers[i].Code == code {
			return &p.Case.Answers[i]
		}
	}
	return nil
}

func (p *Project) ensure(n framework.Node) *Answer {
	if a := p.Find(n.Code); a != nil {
		return a
	}
	h := HashText("")
	p.Case.Answers = append(p.Case.Answers, Answer{Code: n.Code, Type: n.FieldType, Hash: h, BaseHash: h})
	return &p.Case.Answers[len(p.Case.Answers)-1]
}

// Text повертає текст відповіді.
func (p *Project) Text(code string) string {
	if a := p.Find(code); a != nil {
		return a.Text
	}
	return ""
}

func (p *Project) field(fw *framework.Framework, code string) (framework.Node, error) {
	n, ok := fw.Node(code)
	if !ok || n.Kind != framework.KindField || (n.PhDOnly && !strings.EqualFold(p.Program.Level, "PhD")) {
		return framework.Node{}, ErrUnknownField
	}
	return *n, nil
}

// Validate перевіряє значення за типом поля (не за лімітом).
func Validate(n framework.Node, text string) error {
	t := strings.TrimSpace(text)
	switch n.FieldType {
	case "NUMERIC":
		if t == "" {
			return nil
		}
		if _, err := strconv.ParseFloat(strings.ReplaceAll(t, ",", "."), 64); err != nil {
			return fmt.Errorf("%w: очікується число", ErrInvalid)
		}
	case "URL":
		if t == "" {
			return nil
		}
		u, err := url.Parse(t)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("%w: очікується повне посилання http(s)://…", ErrInvalid)
		}
	}
	return nil
}

// Status описує стан поля.
type Status struct {
	Length   int  `json:"length"`
	Limit    int  `json:"limit"`
	Empty    bool `json:"empty"`
	Over     bool `json:"over"`
	Ready    bool `json:"ready"`
	Transfer bool `json:"transferred"`
}

// StatusOf обчислює стан поля.
func (p *Project) StatusOf(n framework.Node) Status {
	a := p.Find(n.Code)
	st := Status{Limit: n.Limit()}
	if a != nil {
		st.Length = Len(a.Text)
		st.Empty = strings.TrimSpace(a.Text) == ""
		st.Ready = a.Ready
		st.Over = st.Limit > 0 && st.Length > st.Limit
		for _, m := range p.Case.Marks {
			if m.Code == n.Code && m.Hash == a.Hash {
				st.Transfer = true
			}
		}
	} else {
		st.Empty = true
	}
	return st
}

// SetText змінює текст поля. Зміна скидає статус «готовий» і позначку перенесення.
func (p *Project) SetText(fw *framework.Framework, code, text string, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	if err := Validate(n, text); err != nil {
		return err
	}
	a := p.ensure(n)
	if a.Text == text {
		return nil
	}
	a.Text, a.Hash, a.Ready = text, HashText(text), false
	a.Version++
	a.UpdatedAt = ts(now)
	p.dropMark(code)
	a.recordVersion(p.Actor, now)
	return nil
}

func (p *Project) dropMark(code string) {
	out := p.Case.Marks[:0]
	for _, m := range p.Case.Marks {
		if m.Code != code {
			out = append(out, m)
		}
	}
	p.Case.Marks = out
}

// SetReady позначає текст готовим до внутрішнього аудиту.
func (p *Project) SetReady(fw *framework.Framework, code string, ready bool, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	if ready {
		st := p.StatusOf(n)
		if st.Empty {
			return ErrEmpty
		}
		if st.Over {
			return ErrOverLimit
		}
	}
	a := p.ensure(n)
	if a.Ready != ready {
		a.Ready = ready
		a.UpdatedAt = ts(now)
		a.Version++
		p.logf(now, "Поле %s: текст %s", code, map[bool]string{true: "позначено готовим", false: "повернуто в чернетку"}[ready])
	}
	return nil
}

// SetMark ставить або знімає позначку «перенесено в НАЗЯВО».
func (p *Project) SetMark(fw *framework.Framework, code string, on bool, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	if on {
		st := p.StatusOf(n)
		if st.Empty {
			return ErrEmpty
		}
		if st.Over {
			return ErrOverLimit
		}
		p.dropMark(code)
		p.Case.Marks = append(p.Case.Marks, Mark{Code: code, At: ts(now), Hash: p.Find(code).Hash})
		p.logf(now, "Поле %s: перенесено в НАЗЯВО", code)
		return nil
	}
	p.dropMark(code)
	p.logf(now, "Поле %s: позначку перенесення знято", code)
	return nil
}

// AllTransferred перевіряє БП-09: усі застосовні поля перенесено.
func (p *Project) AllTransferred(fw *framework.Framework) (done, total int, ok bool) {
	for _, n := range fw.Fields(p.Program.Level) {
		total++
		if p.StatusOf(n).Transfer {
			done++
		}
	}
	return done, total, done == total
}

// RecordSubmission фіксує подання (лише після перенесення всіх полів).
func (p *Project) RecordSubmission(fw *framework.Framework, ref string, at time.Time) error {
	if strings.TrimSpace(ref) == "" {
		return fmt.Errorf("%w: потрібен номер або посилання підтвердження", ErrInvalid)
	}
	if p.Case.State != StateReady {
		return fmt.Errorf("%w: подання фіксується у стані «Готово до подання»", ErrTransition)
	}
	if p.Case.Submission.Recorded {
		return fmt.Errorf("%w: подання вже зафіксовано", ErrInvalid)
	}
	if _, _, ok := p.AllTransferred(fw); !ok {
		return ErrNotTransfer
	}
	p.Case.Submission = Submission{Recorded: true, At: ts(at), Ref: strings.TrimSpace(ref)}
	p.logf(at, "Зафіксовано подання ВС у НАЗЯВО (підтвердження: %s)", strings.TrimSpace(ref))
	p.Case.State, p.Case.StateAt = StateExternalReview, ts(at)
	p.logf(at, "Стан справи: %s → %s", StateReady, StateExternalReview)
	return nil
}

// CanSetState повідомляє, чи дозволений перехід у стан to (без перевірки подання).
func (p *Project) CanSetState(to string) bool {
	for _, s := range transitions[p.Case.State] {
		if s == to {
			return true
		}
	}
	return false
}

// SetState змінює стан справи за таблицею переходів.
func (p *Project) SetState(to string, now time.Time) error {
	ok := false
	for _, s := range transitions[p.Case.State] {
		if s == to {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("%w: %s → %s", ErrTransition, p.Case.State, to)
	}
	if to == StateExternalReview && !p.Case.Submission.Recorded {
		return ErrNoSubmission
	}
	p.logf(now, "Стан справи: %s → %s", p.Case.State, to)
	p.Case.State, p.Case.StateAt = to, ts(now)
	return nil
}

// Stats — зведення за розділом.
type Stats struct {
	Section     string `json:"section"`
	Total       int    `json:"total"`
	Filled      int    `json:"filled"`
	Ready       int    `json:"ready"`
	Over        int    `json:"over"`
	Transferred int    `json:"transferred"`
}

// SectionStats повертає зведення за розділами та загальне.
func (p *Project) SectionStats(fw *framework.Framework) (perSection []Stats, all Stats) {
	idx := map[string]int{}
	for _, n := range fw.Nodes {
		if n.Kind == framework.KindSection && (!n.PhDOnly || strings.EqualFold(p.Program.Level, "PhD")) {
			idx[n.Code] = len(perSection)
			perSection = append(perSection, Stats{Section: n.Code})
		}
	}
	for _, n := range fw.Fields(p.Program.Level) {
		i, ok := idx[fw.Section(n.Code)]
		if !ok {
			continue
		}
		st := p.StatusOf(n)
		s := &perSection[i]
		s.Total++
		if !st.Empty {
			s.Filled++
		}
		if st.Ready {
			s.Ready++
		}
		if st.Over {
			s.Over++
		}
		if st.Transfer {
			s.Transferred++
		}
	}
	for _, s := range perSection {
		all.Total += s.Total
		all.Filled += s.Filled
		all.Ready += s.Ready
		all.Over += s.Over
		all.Transferred += s.Transferred
	}
	return perSection, all
}

// MarkSynced фіксує поточний стан усіх відповідей як спільний предок (після відкриття файлу з іншого ПК).
func (p *Project) MarkSynced() {
	for i := range p.Case.Answers {
		p.Case.Answers[i].BaseHash = p.Case.Answers[i].Hash
	}
}
