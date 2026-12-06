package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"akop/internal/expert"
	"akop/internal/project"
	"akop/internal/report"
)

const maxExpertText = 8 << 20

var (
	remMu  sync.Mutex
	remSeq int
	reSub  = regexp.MustCompile(`^\d{1,2}\.\d{1,2}$`)
	reDate = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func newRemarkID() string {
	remMu.Lock()
	defer remMu.Unlock()
	remSeq++
	return fmt.Sprintf("r-own%d-%d", time.Now().UnixNano()/1e6, remSeq)
}

var statusOK = map[string]bool{project.StatusOpen: true, project.StatusProgress: true, project.StatusDone: true, project.StatusDismissed: true}

func tooLong(s string, n int, what string) error {
	if utf8.RuneCountInString(s) > n {
		return fmt.Errorf("%w: %s довше за %d символів", project.ErrInvalid, what, n)
	}
	return nil
}

// importExpert — POST /api/expert/import: звіт ЕГ або висновок ГЕР (текст PDF, витягнутий у браузері).
func (s *Server) importExpert(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxExpertText)
	var b struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if err := decodeBody(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	res, err := expert.Parse(b.Text)
	if err != nil {
		if errors.Is(err, expert.ErrUnknown) {
			writeErr(w, http.StatusUnprocessableEntity, err)
		} else {
			writeErr(w, http.StatusBadRequest, err)
		}
		return
	}
	var added, existing int
	warning := ""
	err = s.St.Update(func(p *project.Project, now time.Time) error {
		ex := &p.Case.Expert
		if ex.ProgramID == "" {
			ex.ProgramID = res.ProgramID
		}
		if ex.ProgramName == "" {
			ex.ProgramName = res.ProgramName
		}
		if res.ProgramID != "" && p.Program.EdboID != "" && res.ProgramID != p.Program.EdboID {
			warning = fmt.Sprintf("ID ОП у документі (%s) не збігається з ID у проєкті (%s). Переконайтеся, що це документ вашої програми.", res.ProgramID, p.Program.EdboID)
		}
		name := truncRunes(strings.TrimSpace(b.Name), 200)
		switch res.Kind {
		case expert.KindEG:
			ex.EGFile, ex.EGVisit, ex.EGDecision = name, res.Visit, res.Decision
		case expert.KindGER:
			ex.GERFile, ex.GERDate, ex.GERCase, ex.GERVotes, ex.GERDecision = name, res.Date, res.CaseNo, res.Votes, res.Decision
		}
		for _, c := range res.Levels {
			i := -1
			for k := range ex.Levels {
				if ex.Levels[k].N == c.N {
					i = k
				}
			}
			if i < 0 {
				ex.Levels = append(ex.Levels, project.CritLevel{N: c.N})
				i = len(ex.Levels) - 1
			}
			l := &ex.Levels[i]
			if c.EG != "" {
				l.EG = c.EG
			}
			if c.GER != "" {
				l.GER = c.GER
			}
			if c.Strengths != "" {
				l.Strengths = c.Strengths
			}
			if c.Reason != "" {
				l.Reason = c.Reason
			}
		}
		sort.SliceStable(ex.Levels, func(i, j int) bool { return ex.Levels[i].N < ex.Levels[j].N })
		have := map[string]bool{}
		for _, m := range p.Case.Remarks {
			have[m.ID] = true
		}
		stamp := now.UTC().Format(time.RFC3339)
		for _, m := range res.Remarks {
			if have[m.ID] {
				existing++
				continue
			}
			have[m.ID] = true
			m.UpdatedAt = stamp
			p.Case.Remarks = append(p.Case.Remarks, m)
			added++
		}
		p.Log(now, "Імпортовано %s: нових зауважень %d, уже було %d", map[string]string{expert.KindEG: "звіт ЕГ", expert.KindGER: "висновок ГЕР"}[res.Kind], added, existing)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{
		"summary": map[string]any{"kind": res.Kind, "added": added, "existing": existing, "found": len(res.Remarks), "warning": warning},
		"view":    s.view(p),
	})
}

func truncRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// addRemark — POST /api/remarks: власне зауваження чи завдання.
func (s *Server) addRemark(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Criterion int    `json:"criterion"`
		Sub       string `json:"sub"`
		Text      string `json:"text"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	b.Text, b.Sub = strings.TrimSpace(b.Text), strings.TrimSpace(b.Sub)
	switch {
	case b.Criterion < 1 || b.Criterion > 10:
		fail(w, fmt.Errorf("%w: критерій має бути від 1 до 10", project.ErrInvalid))
		return
	case b.Text == "":
		fail(w, fmt.Errorf("%w: опишіть зауваження", project.ErrInvalid))
		return
	case b.Sub != "" && (!reSub.MatchString(b.Sub) || !strings.HasPrefix(b.Sub, strconv.Itoa(b.Criterion)+".")):
		fail(w, fmt.Errorf("%w: підкритерій має вигляд %d.1, %d.2 …", project.ErrInvalid, b.Criterion, b.Criterion))
		return
	}
	if err := tooLong(b.Text, project.MaxRemarkText, "текст"); err != nil {
		fail(w, err)
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Remarks = append(p.Case.Remarks, project.Remark{
			ID: newRemarkID(), Source: project.RemarkOwn, Criterion: b.Criterion, Sub: b.Sub, Kind: project.KindOwn,
			Status: project.StatusOpen, Text: b.Text, UpdatedAt: now.UTC().Format(time.RFC3339),
		})
		p.Log(now, "Додано власне зауваження до критерію %d", b.Criterion)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// updateRemark — PUT /api/remarks/{id}: статус, відповідальний, термін, дії, факти; текст — лише для власних.
func (s *Server) updateRemark(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Status  *string   `json:"status"`
		Owner   *string   `json:"owner"`
		Due     *string   `json:"due"`
		Action  *string   `json:"action"`
		Text    *string   `json:"text"`
		FactIDs *[]string `json:"factIds"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		var m *project.Remark
		for i := range p.Case.Remarks {
			if p.Case.Remarks[i].ID == id {
				m = &p.Case.Remarks[i]
			}
		}
		if m == nil {
			return fmt.Errorf("%w: зауваження не знайдено", project.ErrInvalid)
		}
		old := m.Status
		if b.Status != nil {
			if !statusOK[*b.Status] {
				return fmt.Errorf("%w: невідомий статус", project.ErrInvalid)
			}
			m.Status = *b.Status
		}
		if b.Owner != nil {
			o := strings.TrimSpace(*b.Owner)
			if err := tooLong(o, project.MaxRemarkShort, "ім’я відповідального"); err != nil {
				return err
			}
			m.Owner = o
		}
		if b.Due != nil {
			d := strings.TrimSpace(*b.Due)
			if d != "" {
				if _, err := time.Parse("2006-01-02", d); err != nil || !reDate.MatchString(d) {
					return fmt.Errorf("%w: термін має вигляд РРРР-ММ-ДД", project.ErrInvalid)
				}
			}
			m.Due = d
		}
		if b.Action != nil {
			if err := tooLong(*b.Action, project.MaxRemarkAction, "опис дій"); err != nil {
				return err
			}
			m.Action = strings.TrimSpace(*b.Action)
		}
		if b.Text != nil {
			if m.Source != project.RemarkOwn {
				return fmt.Errorf("%w: текст зауваження експертів не редагується", project.ErrInvalid)
			}
			t := strings.TrimSpace(*b.Text)
			if t == "" {
				return fmt.Errorf("%w: опишіть зауваження", project.ErrInvalid)
			}
			if err := tooLong(t, project.MaxRemarkText, "текст"); err != nil {
				return err
			}
			m.Text = t
		}
		if b.FactIDs != nil {
			have := map[string]bool{}
			for _, f := range p.Case.Facts {
				have[f.ID] = true
			}
			seen := map[string]bool{}
			out := []string{}
			for _, fid := range *b.FactIDs {
				if !have[fid] {
					return fmt.Errorf("%w: картку факту не знайдено", project.ErrInvalid)
				}
				if !seen[fid] {
					seen[fid] = true
					out = append(out, fid)
				}
			}
			m.FactIDs = out
		}
		m.UpdatedAt = now.UTC().Format(time.RFC3339)
		if m.Status != old {
			p.Log(now, "Зауваження %s (критерій %d%s): статус %s → %s", m.ID, m.Criterion, subSuffix(m.Sub), old, m.Status)
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func subSuffix(sub string) string {
	if sub == "" {
		return ""
	}
	return ", " + sub
}

func (s *Server) deleteRemark(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		var out []project.Remark
		for _, m := range p.Case.Remarks {
			if m.ID != id {
				out = append(out, m)
			}
		}
		if len(out) == len(p.Case.Remarks) {
			return fmt.Errorf("%w: зауваження не знайдено", project.ErrInvalid)
		}
		p.Case.Remarks = out
		p.Log(now, "Видалено зауваження %s", id)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

var statusUA = map[string]string{
	project.StatusOpen: "Не усунуто", project.StatusProgress: "У роботі", project.StatusDone: "Усунуто", project.StatusDismissed: "Не потребує дії",
}

var sourceUA = map[string]string{project.RemarkEG: "ЕГ", project.RemarkGER: "ГЕР", project.RemarkOwn: "власне"}

func fmtDateUA(iso string) string {
	if t, err := time.Parse("2006-01-02", iso); err == nil {
		return t.Format("02.01.2006")
	}
	return iso
}

// remarksReport — GET /api/remarks/report: звіт про усунення зауважень (.docx).
func (s *Server) remarksReport(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	data, err := buildReport(p, time.Now())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape("Усунення зауважень.docx"))
	_, _ = w.Write(data)
}

func buildReport(p *project.Project, now time.Time) ([]byte, error) {
	ex := p.Case.Expert
	d := &report.Doc{}
	d.Title("Звіт про усунення зауважень експертів")
	name := p.Program.Name
	if name == "" {
		name = ex.ProgramName
	}
	d.Para(fmt.Sprintf("Освітня програма: %s (ID %s)", name, firstNonEmpty(p.Program.EdboID, ex.ProgramID)), true)
	d.Para("Станом на "+now.Format("02.01.2006"), false)

	if ex.EGFile != "" || ex.GERFile != "" {
		d.Heading(1, "Рішення за результатами акредитації")
		if ex.EGFile != "" {
			d.Para(fmt.Sprintf("Експертна група (візит %s): %s.", firstNonEmpty(ex.EGVisit, "—"), firstNonEmpty(ex.EGDecision, "—")), false)
		}
		if ex.GERFile != "" {
			d.Para(fmt.Sprintf("Галузева експертна рада, висновок від %s (справа %s, голосування: %s): %s.",
				firstNonEmpty(ex.GERDate, "—"), firstNonEmpty(ex.GERCase, "—"), firstNonEmpty(ex.GERVotes, "—"), firstNonEmpty(ex.GERDecision, "—")), false)
		}
	}
	if len(ex.Levels) > 0 {
		rows := [][]string{{"Критерій", "Рівень ЕГ", "Рівень ГЕР"}}
		for _, l := range ex.Levels {
			rows = append(rows, []string{strconv.Itoa(l.N), firstNonEmpty(l.EG, "—"), firstNonEmpty(l.GER, "—")})
		}
		d.Table([]int{3000, 3300, 3300}, rows)
	}

	cnt := map[string]int{}
	for _, m := range p.Case.Remarks {
		cnt[m.Status]++
	}
	d.Heading(1, "Хід усунення")
	d.Para(fmt.Sprintf("Усього зауважень: %d. Усунуто: %d; у роботі: %d; не усунуто: %d; не потребує дії: %d.",
		len(p.Case.Remarks), cnt[project.StatusDone], cnt[project.StatusProgress], cnt[project.StatusOpen], cnt[project.StatusDismissed]), false)

	facts := map[string]project.Fact{}
	for _, f := range p.Case.Facts {
		facts[f.ID] = f
	}
	ev := map[string]project.Evidence{}
	for _, e := range p.Case.Evidence {
		ev[e.ID] = e
	}
	for n := 1; n <= 10; n++ {
		var ms []project.Remark
		for _, m := range p.Case.Remarks {
			if m.Criterion == n {
				ms = append(ms, m)
			}
		}
		if len(ms) == 0 {
			continue
		}
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].Sub < ms[j].Sub })
		head := fmt.Sprintf("Критерій %d", n)
		for _, l := range ex.Levels {
			if l.N == n && (l.EG != "" || l.GER != "") {
				head += fmt.Sprintf(" (ЕГ: %s, ГЕР: %s)", firstNonEmpty(l.EG, "—"), firstNonEmpty(l.GER, "—"))
			}
		}
		d.Heading(2, head)
		rows := [][]string{{"Зауваження", "Стан і виконання"}}
		for _, m := range ms {
			left := "[" + sourceUA[m.Source]
			if m.Sub != "" {
				left += ", п. " + m.Sub
			}
			left += "] " + m.Text
			right := statusUA[m.Status]
			if m.Owner != "" {
				right += "\nВідповідальний: " + m.Owner
			}
			if m.Due != "" {
				right += "\nТермін: " + fmtDateUA(m.Due)
			}
			if m.Action != "" {
				right += "\nЩо зроблено: " + m.Action
			}
			for _, fid := range m.FactIDs {
				if f, ok := facts[fid]; ok {
					line := "Підтвердження: " + f.Claim
					if e, ok := ev[f.Evidence]; ok {
						line += " — " + e.Title
						if f.Locator != "" {
							line += ", " + f.Locator
						}
					}
					right += "\n" + line
				}
			}
			rows = append(rows, []string{left, right})
		}
		d.Table([]int{5200, 4400}, rows)
	}
	return d.Bytes()
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if s != "" {
			return s
		}
	}
	return ""
}
