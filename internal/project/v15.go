package project

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"akop/internal/framework"
)

// ---------- паспорт ОП і ключові дати (UC-01) ----------

// Типи акредитації.
const (
	AccrPrimary       = "PRIMARY"
	AccrRegular       = "REGULAR"
	AccrExtraordinary = "EXTRAORDINARY"
	AccrRepeat        = "REPEAT"
)

// Статуси ОП.
const (
	ProgActive = "ACTIVE"
	ProgDesign = "DESIGN"
	ProgInAccr = "IN_ACCREDITATION"
	ProgClosed = "CLOSED"
)

// Passport — паспорт ОП та параметри акредитаційної справи.
type Passport struct {
	AccrType   string `xml:"accrType,attr,omitempty" json:"accrType"`
	Year       string `xml:"year,attr,omitempty" json:"year"` // цільовий навчальний рік, напр. 2026/2027
	Specialty  string `xml:"specialty,attr,omitempty" json:"specialty"`
	Field      string `xml:"field,attr,omitempty" json:"field"`
	Form       string `xml:"form,attr,omitempty" json:"form"`
	Language   string `xml:"language,attr,omitempty" json:"language"`
	Department string `xml:"department,attr,omitempty" json:"department"`
	Faculty    string `xml:"faculty,attr,omitempty" json:"faculty"`
	Guarantor  string `xml:"guarantor,attr,omitempty" json:"guarantor"`
	Contact    string `xml:"contact,attr,omitempty" json:"contact"`
	Status     string `xml:"status,attr,omitempty" json:"status"`
	UpdatedAt  string `xml:"updatedAt,attr,omitempty" json:"updatedAt"`
}

var yearRe = regexp.MustCompile(`^\d{4}(/\d{4})?$`)

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// SetPassport зберігає паспорт ОП (поля нормалізуються й обмежуються за довжиною).
func (p *Project) SetPassport(in Passport, now time.Time) error {
	switch in.AccrType {
	case "", AccrPrimary, AccrRegular, AccrExtraordinary, AccrRepeat:
	default:
		return fmt.Errorf("%w: невідомий тип акредитації", ErrInvalid)
	}
	switch in.Status {
	case "", ProgActive, ProgDesign, ProgInAccr, ProgClosed:
	default:
		return fmt.Errorf("%w: невідомий статус ОП", ErrInvalid)
	}
	in.Year = strings.TrimSpace(in.Year)
	if in.Year != "" && !yearRe.MatchString(in.Year) {
		return fmt.Errorf("%w: навчальний рік має вигляд 2026 або 2026/2027", ErrInvalid)
	}
	in.Specialty, in.Field, in.Form = clip(in.Specialty, 200), clip(in.Field, 200), clip(in.Form, 100)
	in.Language, in.Department, in.Faculty = clip(in.Language, 100), clip(in.Department, 200), clip(in.Faculty, 200)
	in.Guarantor, in.Contact = clip(in.Guarantor, MaxPersonName), clip(in.Contact, 200)
	in.UpdatedAt = ts(now)
	if in == p.Case.Passport {
		return nil
	}
	in.UpdatedAt = ts(now)
	p.Case.Passport = in
	p.logf(now, "Оновлено паспорт ОП")
	return nil
}

// Ключові дати кампанії: фіксовані id термінів (використовує вкладка «Терміни» й календар).
const (
	KDFill     = "kd-fill"
	KDEdebo    = "kd-edebo"
	KDSelfEnd  = "kd-selfend"
	KDAudit    = "kd-audit"
	KDApproval = "kd-approval"
	KDSubmit   = "kd-submit"
)

// KeyDateOrder — порядок ключових дат і їхні назви.
var KeyDateOrder = []struct{ ID, Title string }{
	{KDFill, "Початок заповнення ВС"},
	{KDSelfEnd, "Завершення самооцінювання"},
	{KDAudit, "Початок внутрішнього аудиту"},
	{KDApproval, "Фінальне погодження"},
	{KDSubmit, "Граничний термін подання ВС у НАЗЯВО"},
}

const dayLayout = "2006-01-02"

// KeyDates повертає задані ключові дати (id → РРРР-ММ-ДД).
func (p *Project) KeyDates() map[string]string {
	out := map[string]string{}
	for _, d := range p.Case.Deadlines {
		if d.Deleted {
			continue
		}
		for _, k := range KeyDateOrder {
			if d.ID == k.ID {
				out[d.ID] = d.Date
			}
		}
	}
	return out
}

func (p *Project) upsertDeadline(id, title, date, note string, now time.Time) {
	for i := range p.Case.Deadlines {
		d := &p.Case.Deadlines[i]
		if d.ID != id {
			continue
		}
		switch {
		case date == "" && !d.Deleted:
			d.Deleted, d.UpdatedAt = true, ts(now)
		case date != "" && (d.Deleted || d.Date != date || d.Title != title):
			d.Deleted, d.Date, d.Title, d.Note, d.UpdatedAt = false, date, title, note, ts(now)
		}
		return
	}
	if date != "" {
		p.Case.Deadlines = append(p.Case.Deadlines, Deadline{ID: id, Date: date, Title: title, Note: note, UpdatedAt: ts(now)})
	}
}

// SetKeyDates задає ключові дати кампанії (порожня дата прибирає термін). Дати мають іти в хронологічному порядку.
// За датою початку заповнення додається нагадування перевірити дані ОП у ЄДЕБО за 7 днів до неї (ТЗ, розд. 3).
func (p *Project) SetKeyDates(dates map[string]string, now time.Time) error {
	prev := ""
	for _, k := range KeyDateOrder {
		v := strings.TrimSpace(dates[k.ID])
		if v == "" {
			continue
		}
		if _, err := time.Parse(dayLayout, v); err != nil {
			return fmt.Errorf("%w: дата «%s» має вигляд РРРР-ММ-ДД", ErrInvalid, k.Title)
		}
		if prev != "" && v < prev {
			return fmt.Errorf("%w: дата «%s» раніше за попередній етап", ErrInvalid, k.Title)
		}
		prev = v
	}
	for _, k := range KeyDateOrder {
		p.upsertDeadline(k.ID, k.Title, strings.TrimSpace(dates[k.ID]), "Ключова дата кампанії (з паспорта справи)", now)
	}
	edebo := ""
	if f := strings.TrimSpace(dates[KDFill]); f != "" {
		t, _ := time.Parse(dayLayout, f)
		edebo = t.AddDate(0, 0, -7).Format(dayLayout)
	}
	p.upsertDeadline(KDEdebo, "Перевірити повноту даних ОП у ЄДЕБО", edebo,
		"Дані до системи НАЗЯВО підтягуються з ЄДЕБО щотижня: перевірте ОП і освітні компоненти за тиждень до початку заповнення ВС", now)
	p.logf(now, "Оновлено ключові дати кампанії")
	return nil
}

// ---------- аудитори й оцінки внутрішнього аудиту (UC-03) ----------

// AuditorRef — призначений внутрішній експерт.
type AuditorRef struct {
	Name    string `xml:"name,attr" json:"name"`
	At      string `xml:"at,attr" json:"at"`
	By      string `xml:"by,attr,omitempty" json:"by,omitempty"`
	Removed bool   `xml:"removed,attr,omitempty" json:"removed,omitempty"`
}

// Рівні відповідності критерію та індикатори ризику.
var ScoreLevels = []string{"A", "B", "C", "D", "E", "F"}

const (
	RiskLow      = "LOW"      // висока відповідність
	RiskMedium   = "MEDIUM"   // потребує покращення
	RiskCritical = "CRITICAL" // критичний ризик
)

// Score — оцінка відповідності критерію (розділу) під час внутрішнього аудиту.
type Score struct {
	Section string `xml:"section,attr" json:"section"` // код розділу форми (критерію)
	Level   string `xml:"level,attr,omitempty" json:"level"`
	Risk    string `xml:"risk,attr,omitempty" json:"risk"`
	By      string `xml:"by,attr,omitempty" json:"by"`
	At      string `xml:"at,attr" json:"at"`
	Note    string `xml:"note,omitempty" json:"note,omitempty"`
}

// ActiveAuditors повертає імена призначених аудиторів.
func (p *Project) ActiveAuditors() []string {
	var out []string
	for _, a := range p.Case.Auditors {
		if !a.Removed {
			out = append(out, a.Name)
		}
	}
	return out
}

// IsAuditor: чи призначено ім'я аудитором справи.
func (p *Project) IsAuditor(name string) bool {
	for _, a := range p.ActiveAuditors() {
		if SameName(a, name) {
			return true
		}
	}
	return false
}

// SetAuditor призначає або знімає аудитора.
func (p *Project) SetAuditor(name string, on bool, now time.Time) error {
	name = cleanName(name)
	if name == "" {
		return fmt.Errorf("%w: вкажіть ім'я аудитора", ErrInvalid)
	}
	for i := range p.Case.Auditors {
		a := &p.Case.Auditors[i]
		if !SameName(a.Name, name) {
			continue
		}
		if a.Removed == !on {
			return nil
		}
		a.Removed, a.At, a.By = !on, ts(now), p.Actor
		p.logf(now, "Аудитор %s: %s", a.Name, map[bool]string{true: "призначено", false: "знято"}[on])
		return nil
	}
	if !on {
		return nil
	}
	p.Case.Auditors = append(p.Case.Auditors, AuditorRef{Name: name, At: ts(now), By: p.Actor})
	p.logf(now, "Призначено аудитора: %s", name)
	return nil
}

// SetScore виставляє оцінку розділу (порожні level і risk прибирають оцінку).
func (p *Project) SetScore(fw *framework.Framework, section, level, risk, note, by string, now time.Time) error {
	n, ok := fw.Node(section)
	if !ok || n.Kind != framework.KindSection {
		return fmt.Errorf("%w: невідомий розділ (критерій) %q", ErrInvalid, section)
	}
	if p.Case.State != StateInternalAudit && p.Case.State != StateRevision && p.Case.State != StateApprovalPending {
		return fmt.Errorf("%w: оцінки виставляються під час внутрішнього аудиту", ErrLocked)
	}
	if level != "" {
		okL := false
		for _, l := range ScoreLevels {
			okL = okL || l == level
		}
		if !okL {
			return fmt.Errorf("%w: рівень відповідності — одна з літер A–F", ErrInvalid)
		}
	}
	switch risk {
	case "", RiskLow, RiskMedium, RiskCritical:
	default:
		return fmt.Errorf("%w: невідомий індикатор ризику", ErrInvalid)
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 1000 {
		return fmt.Errorf("%w: коментар довший за 1000 символів", ErrInvalid)
	}
	sc := Score{Section: section, Level: level, Risk: risk, By: cleanName(by), At: ts(now), Note: note}
	for i := range p.Case.Scores {
		if p.Case.Scores[i].Section == section {
			if level == "" && risk == "" && note == "" {
				p.Case.Scores = append(p.Case.Scores[:i], p.Case.Scores[i+1:]...)
				p.logf(now, "Оцінку розділу %s прибрано", section)
				return nil
			}
			p.Case.Scores[i] = sc
			p.logf(now, "Оцінка розділу %s: рівень %s, ризик %s", section, orDash(level), orDash(risk))
			return nil
		}
	}
	if level == "" && risk == "" && note == "" {
		return nil
	}
	p.Case.Scores = append(p.Case.Scores, sc)
	sort.SliceStable(p.Case.Scores, func(i, j int) bool { return p.Case.Scores[i].Section < p.Case.Scores[j].Section })
	p.logf(now, "Оцінка розділу %s: рівень %s, ризик %s", section, orDash(level), orDash(risk))
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

// ---------- запити експертної групи (UC-05) ----------

// Статуси запиту ЕГ.
const (
	ReqOpen     = "OPEN"
	ReqAnswered = "ANSWERED"
	ReqClosed   = "CLOSED"
)

// ExpertRequest — запит експертної групи під час зовнішньої експертизи.
type ExpertRequest struct {
	ID          string `xml:"id,attr" json:"id"`
	Date        string `xml:"date,attr" json:"date"`           // дата запиту, РРРР-ММ-ДД
	Code        string `xml:"code,attr,omitempty" json:"code"` // критерій або поле, якого стосується запит
	Responsible string `xml:"responsible,attr,omitempty" json:"responsible"`
	Due         string `xml:"due,attr,omitempty" json:"due"` // строк відповіді
	Status      string `xml:"status,attr" json:"status"`
	CreatedBy   string `xml:"createdBy,attr,omitempty" json:"createdBy"`
	CreatedAt   string `xml:"createdAt,attr" json:"createdAt"`
	UpdatedAt   string `xml:"updatedAt,attr" json:"updatedAt"`
	Deleted     bool   `xml:"deleted,attr,omitempty" json:"deleted,omitempty"`
	Text        string `xml:"text" json:"text"`
	Response    string `xml:"response,omitempty" json:"response"`
}

// RequestsEditable: запити ЕГ ведуться під час зовнішньої експертизи та після неї.
func (p *Project) RequestsEditable() bool {
	switch p.Case.State {
	case StateExternalReview, StatePost:
		return true
	}
	return false
}

func checkDay(label, v string, required bool) error {
	if v == "" {
		if required {
			return fmt.Errorf("%w: вкажіть %s", ErrInvalid, label)
		}
		return nil
	}
	if _, err := time.Parse(dayLayout, v); err != nil {
		return fmt.Errorf("%w: %s має вигляд РРРР-ММ-ДД", ErrInvalid, label)
	}
	return nil
}

// FindRequest повертає запит за id.
func (p *Project) FindRequest(id string) *ExpertRequest {
	for i := range p.Case.Requests {
		if p.Case.Requests[i].ID == id && !p.Case.Requests[i].Deleted {
			return &p.Case.Requests[i]
		}
	}
	return nil
}

// RequestInput — поля запиту, які задає користувач.
type RequestInput struct {
	Date, Code, Responsible, Due, Text, Response, Status string
}

func (p *Project) validateRequest(fw *framework.Framework, in *RequestInput) error {
	in.Text = strings.TrimSpace(in.Text)
	in.Response = strings.TrimSpace(in.Response)
	if in.Text == "" {
		return fmt.Errorf("%w: опишіть запит", ErrInvalid)
	}
	if len([]rune(in.Text)) > 4000 || len([]rune(in.Response)) > 8000 {
		return fmt.Errorf("%w: надто довгий текст", ErrInvalid)
	}
	if err := checkDay("дату запиту", in.Date, true); err != nil {
		return err
	}
	if err := checkDay("строк відповіді", in.Due, false); err != nil {
		return err
	}
	if in.Due != "" && in.Due < in.Date {
		return fmt.Errorf("%w: строк відповіді раніше за дату запиту", ErrInvalid)
	}
	if in.Code != "" {
		if _, ok := fw.Node(in.Code); !ok {
			return fmt.Errorf("%w: невідомий критерій або поле %q", ErrInvalid, in.Code)
		}
	}
	in.Responsible = cleanName(in.Responsible)
	switch in.Status {
	case "", ReqOpen, ReqAnswered, ReqClosed:
	default:
		return fmt.Errorf("%w: невідомий статус запиту", ErrInvalid)
	}
	return nil
}

// AddRequest реєструє запит ЕГ.
func (p *Project) AddRequest(fw *framework.Framework, id string, in RequestInput, now time.Time) (*ExpertRequest, error) {
	if !p.RequestsEditable() {
		return nil, fmt.Errorf("%w: запити ЕГ ведуться після подання ВС (зовнішня експертиза)", ErrLocked)
	}
	if err := p.validateRequest(fw, &in); err != nil {
		return nil, err
	}
	r := ExpertRequest{ID: id, Date: in.Date, Code: in.Code, Responsible: in.Responsible, Due: in.Due, Status: ReqOpen,
		CreatedBy: p.Actor, CreatedAt: ts(now), UpdatedAt: ts(now), Text: in.Text, Response: in.Response}
	p.Case.Requests = append(p.Case.Requests, r)
	p.logf(now, "Запит ЕГ від %s зареєстровано", in.Date)
	return &p.Case.Requests[len(p.Case.Requests)-1], nil
}

// UpdateRequest змінює запит (текст, відповідальний, строк, відповідь, статус).
func (p *Project) UpdateRequest(fw *framework.Framework, id string, in RequestInput, now time.Time) error {
	if !p.RequestsEditable() {
		return fmt.Errorf("%w: запити ЕГ ведуться після подання ВС (зовнішня експертиза)", ErrLocked)
	}
	r := p.FindRequest(id)
	if r == nil {
		return fmt.Errorf("%w: запит не знайдено", ErrInvalid)
	}
	if err := p.validateRequest(fw, &in); err != nil {
		return err
	}
	if in.Status == "" {
		in.Status = r.Status
	}
	if in.Status == ReqAnswered && in.Response == "" && !p.requestHasFiles(id) {
		return fmt.Errorf("%w: щоб позначити запит відповіданим, додайте текст відповіді або файл", ErrInvalid)
	}
	r.Date, r.Code, r.Responsible, r.Due, r.Text, r.Response, r.Status = in.Date, in.Code, in.Responsible, in.Due, in.Text, in.Response, in.Status
	r.UpdatedAt = ts(now)
	p.logf(now, "Запит ЕГ від %s: статус %s", r.Date, r.Status)
	return nil
}

func (p *Project) requestHasFiles(id string) bool {
	for _, e := range p.Case.Evidence {
		if e.Request == id {
			return true
		}
	}
	return false
}

// DeleteRequest позначає запит видаленим (запис лишається, щоб видалення поширилось при злитті).
func (p *Project) DeleteRequest(id string, now time.Time) error {
	if !p.RequestsEditable() {
		return fmt.Errorf("%w: запити ЕГ ведуться після подання ВС (зовнішня експертиза)", ErrLocked)
	}
	r := p.FindRequest(id)
	if r == nil {
		return nil
	}
	r.Deleted, r.UpdatedAt = true, ts(now)
	p.logf(now, "Запит ЕГ від %s видалено", r.Date)
	return nil
}

// ---------- стани пункту та історія тексту (БП-04) ----------

// Стани пункту самооцінювання (SRS, розд. 3.2).
const (
	FSNotStarted = "NOT_STARTED"
	FSInProgress = "IN_PROGRESS"
	FSSubmitted  = "SUBMITTED_TO_GUARANTOR"
	FSInAudit    = "IN_AUDIT"
	FSNeedsFix   = "NEEDS_CORRECTION"
	FSVerified   = "VERIFIED"
)

// FieldState обчислює стан пункту за текстом, поданням гаранту, готовністю, зауваженнями та верифікацією.
func (p *Project) FieldState(code string) string {
	a := p.Find(code)
	if a == nil || strings.TrimSpace(a.Text) == "" {
		return FSNotStarted
	}
	switch {
	case p.IsVerified(code):
		return FSVerified
	case len(p.OpenComments(code)) > 0:
		return FSNeedsFix
	case a.Ready && p.Case.State == StateInternalAudit:
		return FSInAudit
	case a.Ready || (a.SubmittedHash != "" && a.SubmittedHash == a.Hash):
		return FSSubmitted
	}
	return FSInProgress
}

// Submit — виконавець (або гарант) подає текст поля гаранту. Зміна тексту скасовує подання (за хешем).
func (p *Project) Submit(fw *framework.Framework, code string, on bool, by string, now time.Time) error {
	n, err := p.field(fw, code)
	if err != nil {
		return err
	}
	a := p.ensure(n)
	if on {
		st := p.StatusOf(n)
		if st.Empty {
			return ErrEmpty
		}
		if st.Over {
			return ErrOverLimit
		}
		if a.SubmittedHash == a.Hash && a.SubmittedHash != "" {
			return nil
		}
		a.SubmittedHash, a.SubmittedAt, a.SubmittedBy = a.Hash, ts(now), cleanName(by)
		p.logf(now, "Поле %s: подано гаранту", code)
		return nil
	}
	if a.SubmittedHash == "" {
		return nil
	}
	a.SubmittedHash, a.SubmittedAt, a.SubmittedBy = "", "", ""
	p.logf(now, "Поле %s: подання гаранту скасовано", code)
	return nil
}

// TextVersion — збережена версія тексту поля.
type TextVersion struct {
	At   string `xml:"at,attr" json:"at"`
	By   string `xml:"by,attr,omitempty" json:"by,omitempty"`
	Hash string `xml:"hash,attr" json:"hash"`
	Text string `xml:",chardata" json:"text"`
}

// Обмеження історії.
const (
	MaxHistory    = 30
	coalesceAfter = 10 * time.Minute // правки одного автора підряд в межах цього часу зливаються в одну версію
)

func (a *Answer) recordVersion(by string, now time.Time) {
	if strings.TrimSpace(a.Text) == "" {
		return
	}
	by = cleanName(by)
	v := TextVersion{At: ts(now), By: by, Hash: a.Hash, Text: a.Text}
	if n := len(a.History); n > 0 {
		last := &a.History[n-1]
		if last.Hash == v.Hash {
			return
		}
		if t, err := time.Parse(time.RFC3339, last.At); err == nil && last.By == by && now.Sub(t) < coalesceAfter && now.After(t) {
			*last = v
			return
		}
	}
	a.History = append(a.History, v)
	if len(a.History) > MaxHistory {
		a.History = append([]TextVersion(nil), a.History[len(a.History)-MaxHistory:]...)
	}
}

// History повертає версії тексту поля від найновішої до найстарішої.
func (p *Project) History(code string) []TextVersion {
	a := p.Find(code)
	if a == nil {
		return nil
	}
	out := make([]TextVersion, len(a.History))
	for i, v := range a.History {
		out[len(a.History)-1-i] = v
	}
	return out
}

// ---------- докази: БП-03, версії файлів ----------

// Призначення файлів, не пов'язаних із полями ВС.
const (
	PurposeSubmissionProof = "SUBMISSION_PROOF"
	PurposeEGResponse      = "EG_RESPONSE"
)

// FindEvidence повертає доказ за id.
func (p *Project) FindEvidence(id string) *Evidence {
	for i := range p.Case.Evidence {
		if p.Case.Evidence[i].ID == id {
			return &p.Case.Evidence[i]
		}
	}
	return nil
}

// EvidenceDeletable реалізує БП-03: доказ не видаляється, якщо справу вже подано в НАЗЯВО або доказ підтверджує
// верифіковане поле (тоді додають нову версію файлу, а не видаляють старий доказ). У станах, де зміни доказів
// заборонені взагалі (БП-06), видалення блокується окремо.
func (p *Project) EvidenceDeletable(id string) error {
	e := p.FindEvidence(id)
	if e == nil || e.Purpose != "" {
		return nil
	}
	switch p.Case.State {
	case StateReady, StateExternalReview, StatePost, StateArchived:
		return fmt.Errorf("%w: БП-03: доказ справи у стані «%s» не можна видалити", ErrLocked, StateTitle(p.Case.State))
	}
	if p.Case.Submission.Recorded {
		return fmt.Errorf("%w: БП-03: ВС уже подано в НАЗЯВО — докази не видаляються (додайте нову версію файлу)", ErrLocked)
	}
	for _, l := range p.Case.Links {
		if l.Evidence == id && p.IsVerified(l.Answer) {
			return fmt.Errorf("%w: БП-03: доказ підтверджує верифіковане поле %s — додайте нову версію файлу або зніміть верифікацію", ErrLocked, l.Answer)
		}
	}
	return nil
}

// EvVersion — попередня версія файлу-доказу.
type EvVersion struct {
	N      int    `xml:"n,attr" json:"n"`
	File   string `xml:"file,attr" json:"file"`
	SHA256 string `xml:"sha256,attr" json:"sha256"`
	At     string `xml:"at,attr" json:"at"`
	By     string `xml:"by,attr,omitempty" json:"by,omitempty"`
}

// ReplaceEvidenceFile замінює файл доказу новою версією; попередня зберігається в історії.
func (p *Project) ReplaceEvidenceFile(id, rel, sha string, by string, now time.Time) error {
	e := p.FindEvidence(id)
	if e == nil || e.Kind != "FILE" {
		return fmt.Errorf("%w: файл-доказ не знайдено", ErrInvalid)
	}
	if e.Purpose == "" && !p.ContentEditable() {
		return fmt.Errorf("%w: зміни доказів заборонені у цьому стані справи", ErrLocked)
	}
	if e.SHA256 == sha {
		return fmt.Errorf("%w: це той самий файл, що вже завантажено", ErrInvalid)
	}
	if e.Version == 0 {
		e.Version = 1
	}
	e.Versions = append(e.Versions, EvVersion{N: e.Version, File: e.File, SHA256: e.SHA256, At: ts(now), By: cleanName(by)})
	e.Version++
	e.File, e.SHA256 = rel, sha
	p.logf(now, "Доказ «%s»: нова версія %d", e.Title, e.Version)
	return nil
}

// StateTitle — українська назва стану справи.
func StateTitle(s string) string {
	switch s {
	case StateDraft:
		return "Чернетка"
	case StateSelfAssessment:
		return "Самооцінювання"
	case StateInternalAudit:
		return "Внутрішній аудит"
	case StateRevision:
		return "На доопрацюванні"
	case StateApprovalPending:
		return "На погодженні"
	case StateReady:
		return "Готово до подання"
	case StateExternalReview:
		return "Зовнішня експертиза"
	case StatePost:
		return "Пост-акредитаційний супровід"
	case StateArchived:
		return "Архів"
	}
	return s
}

// LibraryDoc — зріз документа бібліотеки, потрібний для підключення до справи.
type LibraryDoc struct {
	ID, Title, Kind, File, URL, SHA256, ApprovedAt, ValidUntil string
	Version                                                    int
}

// UpsertLibraryEvidence підключає документ бібліотеки до справи як доказ (або оновлює вже підключений до поточної версії).
// Повертає id доказу.
func (p *Project) UpsertLibraryEvidence(newID string, d LibraryDoc, by string, now time.Time) (string, error) {
	if !p.ContentEditable() {
		return "", fmt.Errorf("%w: зміни доказів заборонені у цьому стані справи", ErrLocked)
	}
	for i := range p.Case.Evidence {
		e := &p.Case.Evidence[i]
		if e.LibraryID != d.ID {
			continue
		}
		if e.LibVersion >= d.Version {
			return e.ID, nil
		}
		if e.Kind == "FILE" && e.SHA256 != d.SHA256 {
			if e.Version == 0 {
				e.Version = 1
			}
			e.Versions = append(e.Versions, EvVersion{N: e.Version, File: e.File, SHA256: e.SHA256, At: ts(now), By: cleanName(by)})
			e.Version++
			e.File, e.SHA256 = d.File, d.SHA256
		}
		if e.Kind == "URL" {
			e.URL, e.CheckCode, e.CheckAt, e.CheckError = d.URL, 0, "", ""
		}
		e.Title, e.ApprovedAt, e.ValidUntil, e.LibVersion = d.Title, d.ApprovedAt, d.ValidUntil, d.Version
		p.logf(now, "Доказ «%s» оновлено до версії %d з бібліотеки", e.Title, d.Version)
		return e.ID, nil
	}
	e := Evidence{ID: newID, Kind: d.Kind, File: d.File, URL: d.URL, SHA256: d.SHA256, Title: d.Title, ApprovedAt: d.ApprovedAt, ValidUntil: d.ValidUntil,
		LibraryID: d.ID, LibVersion: d.Version, Version: 1}
	p.Case.Evidence = append(p.Case.Evidence, e)
	p.logf(now, "Підключено документ бібліотеки «%s»", d.Title)
	return e.ID, nil
}

// LinkEvidence прив'язує доказ до поля (без дублів).
func (p *Project) LinkEvidence(code, evID string) {
	for _, l := range p.Case.Links {
		if l.Answer == code && l.Evidence == evID {
			return
		}
	}
	p.Case.Links = append(p.Case.Links, Link{Answer: code, Evidence: evID})
}

// ---------- аналіз силабусів (РПНД) ----------

// SyllabusFinding — знахідка аналізу; стає зауваженням аудиту лише за рішенням людини.
type SyllabusFinding struct {
	Criterion int    `xml:"criterion,attr" json:"criterion"` // 2, 5 або 7
	Severity  string `xml:"severity,attr" json:"severity"`
	Kind      string `xml:"kind,attr" json:"kind"`
	Source    string `xml:"source,attr" json:"source"`                         // RULE | AI | DUP
	Verified  bool   `xml:"verified,attr,omitempty" json:"verified,omitempty"` // для AI: цитата знайдена в тексті
	Comment   string `xml:"comment,attr,omitempty" json:"comment,omitempty"`   // id створеного зауваження
	Text      string `xml:"text" json:"text"`
	Quote     string `xml:"quote,omitempty" json:"quote,omitempty"`
}

// Syllabus — результат аналізу одного РПНД.
type Syllabus struct {
	Key        string            `xml:"key,attr" json:"key"` // код компонента або id файлу
	DocID      string            `xml:"docId,attr,omitempty" json:"docId,omitempty"`
	DocName    string            `xml:"docName,attr,omitempty" json:"docName,omitempty"`
	Name       string            `xml:"name,attr" json:"name"`
	Hash       string            `xml:"hash,attr,omitempty" json:"hash,omitempty"` // хеш тексту, який аналізували
	AnalyzedAt string            `xml:"analyzedAt,attr" json:"analyzedAt"`
	Model      string            `xml:"model,attr,omitempty" json:"model,omitempty"` // якщо був AI-розбір
	ECTS       float64           `xml:"ects,attr,omitempty" json:"ects,omitempty"`
	Outcomes   []string          `xml:"outcomes>n" json:"outcomes"`
	Literature int               `xml:"literature,attr,omitempty" json:"literature,omitempty"`
	LitRecent  int               `xml:"litRecent,attr,omitempty" json:"litRecent,omitempty"`
	Summary    string            `xml:"summary,omitempty" json:"summary,omitempty"`
	Findings   []SyllabusFinding `xml:"findings>f" json:"findings"`
}

// FindSyllabus повертає результат аналізу за ключем.
func (p *Project) FindSyllabus(key string) *Syllabus {
	for i := range p.Case.Syllabi {
		if p.Case.Syllabi[i].Key == key {
			return &p.Case.Syllabi[i]
		}
	}
	return nil
}

// PutSyllabus додає або замінює результат аналізу. Позначки про створені зауваження зберігаються для тих самих знахідок.
func (p *Project) PutSyllabus(s Syllabus, now time.Time) {
	if old := p.FindSyllabus(s.Key); old != nil {
		for i := range s.Findings {
			for _, of := range old.Findings {
				if of.Comment != "" && of.Criterion == s.Findings[i].Criterion && of.Text == s.Findings[i].Text {
					s.Findings[i].Comment = of.Comment
				}
			}
		}
		*old = s
	} else {
		p.Case.Syllabi = append(p.Case.Syllabi, s)
	}
	p.logf(now, "Проаналізовано РПНД «%s»: знахідок %d", s.Name, len(s.Findings))
}
