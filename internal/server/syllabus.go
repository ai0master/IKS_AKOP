package server

import (
	"akop/internal/llm"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
	"akop/internal/syllabus"
)

// dupThreshold — від якого відсотка схожості РПНД вважаються підозріло схожими.
const dupThreshold = 60

type sylTarget struct {
	Key, DocID, DocName, Name, Declared string
	Credits                             float64
}

// syllabusTargets повертає РПНД, які можна аналізувати: файли, прив'язані до компонентів матриці.
func (s *Server) syllabusTargets(p *project.Project) []sylTarget {
	var out []sylTarget
	for _, c := range p.Case.Matrix.Components {
		if c.DocID == "" {
			continue
		}
		out = append(out, sylTarget{Key: c.Code, DocID: c.DocID, DocName: c.DocName, Name: strings.TrimSpace(c.Code + " " + c.Name), Declared: strings.Join(c.Planned, ", "), Credits: c.Credits})
	}
	return out
}

func sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:8])
}

// analyzeSyllabus — POST /api/syllabus/analyze {key, all, ai}.
// key — код компонента матриці або id файлу з «Джерел ОП»; all — правила для всіх РПНД матриці (без AI).
func (s *Server) analyzeSyllabus(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Key string `json:"key"`
		All bool   `json:"all"`
		AI  bool   `json:"ai"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if s.Src == nil {
		writeErr(w, http.StatusConflict, errors.New("сховище джерел недоступне"))
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	all := s.syllabusTargets(p)
	var targets []sylTarget
	switch {
	case b.All:
		targets, b.AI = all, false
	case b.Key != "":
		for _, t := range all {
			if t.Key == b.Key || t.DocID == b.Key {
				targets = append(targets, t)
			}
		}
		if len(targets) == 0 { // файл, не прив'язаний до компонента
			for _, d := range s.Src.List() {
				if d.ID == b.Key {
					targets = append(targets, sylTarget{Key: d.ID, DocID: d.ID, DocName: d.Name, Name: d.Name})
				}
			}
		}
	}
	if len(targets) == 0 {
		fail(w, fmt.Errorf("%w: немає РПНД для аналізу — прив'яжіть файли до компонентів у «Матриці ПРН»", project.ErrInvalid))
		return
	}
	// тексти всіх РПНД справи (для пошуку схожих) і цілей
	texts := map[string]string{}
	names := map[string]string{}
	for _, t := range all {
		if tx, err := s.Src.Text(t.DocID); err == nil && tx != "" {
			texts[t.Key] = tx
			names[t.Key] = t.Name
		}
	}
	for _, t := range targets {
		if _, ok := texts[t.Key]; !ok {
			if tx, err := s.Src.Text(t.DocID); err == nil && tx != "" {
				texts[t.Key] = tx
				names[t.Key] = t.Name
			}
		}
	}
	dups := syllabus.Duplicates(texts, dupThreshold)
	year := s.St.Now().Year()

	var model string
	var review func(ctx context.Context, t sylTarget, text string) (summary string, fs []project.SyllabusFinding, err error)
	if b.AI {
		calls, err := s.calls(TaskSyllabus)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		model = calls[0].Model
		review = func(ctx context.Context, t sylTarget, text string) (string, []project.SyllabusFinding, error) {
			var rv *llm.SyllabusReview
			used, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
				rv, e = a.C.ReviewSyllabus(ctx, a.Model, t.Name, text, t.Declared)
				return e
			})
			model = used.Model
			if err != nil {
				return "", nil, err
			}
			var out []project.SyllabusFinding
			for _, f := range rv.Findings {
				out = append(out, project.SyllabusFinding{Criterion: f.Criterion, Severity: f.Severity, Kind: f.Kind, Source: "AI", Verified: f.Verified, Text: f.Text, Quote: f.Quote})
			}
			return rv.Summary, out, nil
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
	defer cancel()
	var results []project.Syllabus
	for _, t := range targets {
		text, ok := texts[t.Key]
		if !ok {
			continue
		}
		f := syllabus.Read(text, year)
		res := project.Syllabus{Key: t.Key, DocID: t.DocID, DocName: t.DocName, Name: t.Name, Hash: sum(text), AnalyzedAt: s.St.Now().UTC().Format(time.RFC3339),
			ECTS: f.ECTS, Outcomes: f.Outcomes, Literature: f.Literature, LitRecent: f.LitRecent, Findings: []project.SyllabusFinding{}}
		for _, x := range syllabus.Check(t.Name, text, f, t.Credits) {
			res.Findings = append(res.Findings, project.SyllabusFinding{Criterion: x.Criterion, Severity: x.Severity, Kind: x.Kind, Source: "RULE", Text: x.Text})
		}
		for _, d := range dups {
			other := ""
			switch t.Key {
			case d.A:
				other = d.B
			case d.B:
				other = d.A
			}
			if other != "" {
				res.Findings = append(res.Findings, project.SyllabusFinding{Criterion: 2, Severity: "MINOR", Kind: "TECHNICAL", Source: "DUP",
					Text: fmt.Sprintf("Текст РПНД «%s» збігається з РПНД «%s» на %d%% — перевірте, чи це не копіювання без адаптації під дисципліну.", t.Name, names[other], d.Pct)})
			}
		}
		if review != nil {
			sm, fs, err := review(ctx, t, text)
			if err != nil {
				writeErr(w, http.StatusBadGateway, err)
				return
			}
			res.Summary, res.Model = sm, model
			res.Findings = append(res.Findings, fs...)
		}
		results = append(results, res)
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		for _, res := range results {
			p.PutSyllabus(res, now)
		}
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// criterionField — перше поле розділу (критерію): до нього прив'язуються зауваження за РПНД.
func criterionField(fw *framework.Framework, level string, criterion int) string {
	sec := strconv.Itoa(criterion)
	for _, n := range fw.Fields(level) {
		if fw.Section(n.Code) == sec {
			return n.Code
		}
	}
	return ""
}

// syllabusComments — POST /api/syllabus/comments {key, indexes:[…]}: перетворює вибрані знахідки на зауваження аудиту.
func (s *Server) syllabusComments(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Key     string `json:"key"`
		Indexes []int  `json:"indexes"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !s.requireAssignedAuditor(w, r) {
		return
	}
	me := s.who()
	sort.Ints(b.Indexes)
	created := 0
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		sy := p.FindSyllabus(b.Key)
		if sy == nil {
			return fmt.Errorf("%w: аналіз не знайдено", project.ErrInvalid)
		}
		for _, i := range b.Indexes {
			if i < 0 || i >= len(sy.Findings) {
				return fmt.Errorf("%w: немає знахідки №%d", project.ErrInvalid, i+1)
			}
			f := &sy.Findings[i]
			if f.Comment != "" {
				continue
			}
			code := criterionField(s.St.FW, p.Program.Level, f.Criterion)
			if code == "" {
				return fmt.Errorf("%w: у критерії %d немає полів", project.ErrInvalid, f.Criterion)
			}
			txt := "РПНД «" + sy.Name + "»: " + f.Text
			if f.Quote != "" {
				txt += "\nФрагмент: «" + f.Quote + "»"
			}
			if f.Source == "AI" && !f.Verified {
				txt += "\n(Знахідку сформувала модель без підтвердження цитатою — перевірте вручну.)"
			}
			c, err := p.AddComment(s.St.FW, newCommentID(), code, f.Kind, f.Severity, txt, me.Name, me.Role, now)
			if err != nil {
				return err
			}
			f.Comment = c.ID
			created++
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, _ := s.St.Get()
	writeJSON(w, 200, map[string]any{"created": created, "view": s.view(p)})
}

// deleteSyllabus — DELETE /api/syllabus/{key}.
func (s *Server) deleteSyllabus(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		out := p.Case.Syllabi[:0]
		for _, x := range p.Case.Syllabi {
			if x.Key != key {
				out = append(out, x)
			}
		}
		p.Case.Syllabi = out
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}
