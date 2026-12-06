// Package readiness зводить в один перелік усе, що заважає подати відомості самооцінювання:
// порожні й задовгі поля, непідготовлені тексти, прострочені докази, непідтверджені факти,
// неусунуті зауваження, підозрілі місця в тексті. Усе рахується локально, без моделі.
package readiness

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/framework"
	"akop/internal/matrix"
	"akop/internal/project"
)

// Важливість зауваження до готовності.
const (
	Blocker = "blocker" // без цього подавати не можна
	Warning = "warning" // варто виправити
	Info    = "info"    // до відома
)

// Куди перейти, щоб виправити.
const (
	TabFill     = "fill"
	TabEvidence = "evidence"
	TabRemarks  = "remarks"
	TabTransfer = "transfer"
	TabMatrix   = "matrix"
)

// Коди перевірок.
const (
	CodeEmpty          = "EMPTY"
	CodeOverLimit      = "OVER_LIMIT"
	CodeNotReady       = "NOT_READY"
	CodeStaleMark      = "STALE_MARK"
	CodeNotTransferred = "NOT_TRANSFERRED"
	CodePlaceholder    = "PLACEHOLDER"
	CodeRussian        = "RUSSIAN_LETTERS"
	CodeDuplicate      = "DUPLICATE_TEXT"
	CodeShort          = "SHORT_TEXT"
	CodeEvExpired      = "EVIDENCE_EXPIRED"
	CodeEvExpiring     = "EVIDENCE_EXPIRING"
	CodeEvUnlinked     = "EVIDENCE_UNLINKED"
	CodeFactContra     = "FACT_CONTRADICTS"
	CodeFactNotFound   = "FACT_NOT_FOUND"
	CodeFactPartial    = "FACT_PARTIAL"
	CodeFactUnchecked  = "FACT_UNCHECKED"
	CodeRemarkLate     = "REMARK_OVERDUE"
	CodeRemarkOpen     = "REMARK_OPEN"
	CodeRemarkNoProof  = "REMARK_NO_PROOF"
	CodeNoEvidence     = "NO_EVIDENCE"
)

// Issue — одна знахідка.
type Issue struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Field    string `json:"field,omitempty"` // код поля форми
	Title    string `json:"title,omitempty"` // назва поля або доказу
	Ref      string `json:"ref,omitempty"`   // id доказу, факту чи зауваження
	Tab      string `json:"tab"`             // де виправляти
	Message  string `json:"message"`
}

// Report — результат перевірки.
type Report struct {
	Issues    []Issue `json:"issues"`
	Blockers  int     `json:"blockers"`
	Warnings  int     `json:"warnings"`
	Infos     int     `json:"infos"`
	Fields    int     `json:"fields"`    // застосовних полів
	Filled    int     `json:"filled"`    // заповнено
	Ready     int     `json:"ready"`     // позначено готовими
	Percent   int     `json:"percent"`   // частка полів, що заповнені, у межах ліміту й позначені готовими
	CanSubmit bool    `json:"canSubmit"` // немає жодної блокувальної знахідки
	State     string  `json:"state"`
	Hint      string  `json:"hint"`
}

var (
	rePlaceholder = regexp.MustCompile(`(?i)(^|[^\p{L}])(todo|tbd|lorem ipsum|заповнити|уточнити|дописати|вставити|додати текст|тут буде)([^\p{L}]|$)|\?{3,}|x{3,}|\[\s*(…|\.{3})?\s*\]|<\s*\.{3}\s*>`)
	reRussian     = regexp.MustCompile(`[ыЫъЪэЭёЁ]`)
)

// shortLong — найменша довжина розгорнутого поля, нижче якої текст вважається підозріло коротким.
const shortLong = 120

// Check перевіряє справу станом на now.
func Check(p *project.Project, fw *framework.Framework, now time.Time) Report {
	var r Report
	r.State = p.Case.State
	fields := fw.Fields(p.Program.Level)
	order := map[string]int{}
	titles := map[string]string{}
	for i, n := range fields {
		order[n.Code] = i
		titles[n.Code] = n.Title
	}
	add := func(sev, code, field, title, ref, tab, f string, a ...any) {
		if title == "" {
			title = titles[field]
		}
		r.Issues = append(r.Issues, Issue{Severity: sev, Code: code, Field: field, Title: title, Ref: ref, Tab: tab, Message: fmt.Sprintf(f, a...)})
	}

	linked := map[string]int{} // поле → кількість доказів
	evLinks := map[string][]string{}
	for _, l := range p.Case.Links {
		if _, ok := order[l.Answer]; !ok {
			continue
		}
		linked[l.Answer]++
		evLinks[l.Evidence] = append(evLinks[l.Evidence], l.Answer)
	}
	marks := map[string]project.Mark{}
	for _, m := range p.Case.Marks {
		marks[m.Code] = m
	}

	seenText := map[string]string{}
	for _, n := range fields {
		r.Fields++
		st := p.StatusOf(n)
		a := p.Find(n.Code)
		text := ""
		if a != nil {
			text = a.Text
		}
		switch {
		case st.Empty:
			add(Blocker, CodeEmpty, n.Code, "", "", TabFill, "Поле порожнє.")
		default:
			r.Filled++
			if st.Over {
				add(Blocker, CodeOverLimit, n.Code, "", "", TabFill, "Перевищено ліміт: %d із %d символів (зайвих %d).", st.Length, st.Limit, st.Length-st.Limit)
			}
			if !st.Ready {
				add(Warning, CodeNotReady, n.Code, "", "", TabFill, "Текст не позначено готовим — перегляньте його й натисніть «Готово».")
			} else {
				r.Ready++
			}
			if m, ok := marks[n.Code]; ok && a != nil && m.Hash != a.Hash {
				add(Warning, CodeStaleMark, n.Code, "", "", TabTransfer, "Текст змінено після перенесення в НАЗЯВО (%s) — перенесіть ще раз.", shortDate(m.At))
			} else if st.Ready && !st.Transfer && !st.Over {
				add(Info, CodeNotTransferred, n.Code, "", "", TabTransfer, "Ще не перенесено в НАЗЯВО.")
			}
			if n.FieldType == "LONG" || n.FieldType == "SHORT" {
				if m := rePlaceholder.FindString(text); m != "" {
					add(Warning, CodePlaceholder, n.Code, "", "", TabFill, "У тексті залишився заповнювач «%s».", strings.TrimSpace(m))
				}
				if loc := reRussian.FindAllString(text, -1); len(loc) > 0 {
					add(Warning, CodeRussian, n.Code, "", "", TabFill, "Є літери, яких немає в українській (%s): можливо, у тексті російськомовний фрагмент.", strings.Join(uniq(loc), " "))
				}
			}
			if n.FieldType == "LONG" && utf8.RuneCountInString(strings.TrimSpace(text)) < shortLong {
				add(Info, CodeShort, n.Code, "", "", TabFill, "Дуже короткий текст (%d символів) для розгорнутого поля.", utf8.RuneCountInString(strings.TrimSpace(text)))
			}
			if n.FieldType == "LONG" || n.FieldType == "SHORT" {
				if k := norm(text); utf8.RuneCountInString(k) >= 80 {
					if other, ok := seenText[k]; ok {
						add(Warning, CodeDuplicate, n.Code, "", "", TabFill, "Текст збігається з полем %s.", other)
					} else {
						seenText[k] = n.Code
					}
				}
			}
		}
	}
	// поля без жодного доказу — одним підсумком
	var noEv []string
	for _, n := range fields {
		if (n.FieldType == "LONG" || n.FieldType == "SHORT") && !p.StatusOf(n).Empty && linked[n.Code] == 0 {
			noEv = append(noEv, n.Code)
		}
	}
	if len(noEv) > 0 {
		show := noEv
		if len(show) > 12 {
			show = show[:12]
		}
		add(Info, CodeNoEvidence, "", "", "", TabEvidence, "До %d розгорнутих полів не прив'язано жодного доказу (%s%s).", len(noEv), strings.Join(show, ", "), map[bool]string{true: " …", false: ""}[len(noEv) > len(show)])
	}

	// докази
	today := dayStart(now)
	for _, e := range p.Case.Evidence {
		places := evLinks[e.ID]
		sort.Strings(places)
		where := ""
		if len(places) > 0 {
			where = " Використано в полях: " + strings.Join(places, ", ") + "."
		}
		if len(places) == 0 {
			add(Info, CodeEvUnlinked, "", e.Title, e.ID, TabEvidence, "Доказ не прив'язано до жодного поля.")
		}
		if d, ok := parseDay(e.ValidUntil); ok {
			switch {
			case d.Before(today):
				sev := Warning
				if len(places) > 0 {
					sev = Blocker
				}
				add(sev, CodeEvExpired, "", e.Title, e.ID, TabEvidence, "Документ чинний до %s — строк минув.%s", d.Format("02.01.2006"), where)
			case d.Before(today.AddDate(0, 0, 60)):
				add(Warning, CodeEvExpiring, "", e.Title, e.ID, TabEvidence, "Документ чинний до %s — закінчується протягом 60 днів.%s", d.Format("02.01.2006"), where)
			}
		}
	}

	// факти
	for _, f := range p.Case.Facts {
		if _, ok := order[f.Answer]; !ok {
			continue
		}
		claim := clip(f.Claim, 90)
		if f.Verified && f.Verdict != project.VerdictContradicts {
			continue
		}
		switch f.Verdict {
		case project.VerdictContradicts:
			sev := Blocker
			msg := "Доказ суперечить твердженню: «%s»."
			if f.Verified {
				sev, msg = Info, "Доказ суперечить твердженню «%s», але ви позначили факт перевіреним."
			}
			add(sev, CodeFactContra, f.Answer, "", f.ID, TabEvidence, msg, claim)
		case project.VerdictNotFound:
			add(Warning, CodeFactNotFound, f.Answer, "", f.ID, TabEvidence, "У документі не знайдено підтвердження: «%s».", claim)
		case project.VerdictPartial:
			add(Warning, CodeFactPartial, f.Answer, "", f.ID, TabEvidence, "Підтверджено лише частково: «%s».", claim)
		case "":
			add(Info, CodeFactUnchecked, f.Answer, "", f.ID, TabEvidence, "Факт не перевірено: «%s».", claim)
		}
	}

	// матриця ПРН і РПНД
	for _, f := range matrix.Check(p.Case.Matrix, p.Program.Level).Findings {
		title := f.Component
		if title == "" && f.Outcome != "" {
			title = "ПРН " + f.Outcome
		}
		r.Issues = append(r.Issues, Issue{Severity: f.Severity, Code: f.Code, Title: title, Tab: TabMatrix, Message: f.Message})
	}

	// зауваження експертів
	for _, rm := range p.Case.Remarks {
		label := remarkLabel(rm)
		switch rm.Status {
		case project.StatusOpen, project.StatusProgress:
			if d, ok := parseDay(rm.Due); ok && d.Before(today) {
				add(Warning, CodeRemarkLate, "", label, rm.ID, TabRemarks, "Термін усунення (%s) минув.", d.Format("02.01.2006"))
			} else {
				add(Info, CodeRemarkOpen, "", label, rm.ID, TabRemarks, "Зауваження ще не усунуто%s.", map[bool]string{true: ", відповідального не призначено", false: ""}[strings.TrimSpace(rm.Owner) == ""])
			}
		case project.StatusDone:
			if strings.TrimSpace(rm.Action) == "" && len(rm.FactIDs) == 0 {
				add(Info, CodeRemarkNoProof, "", label, rm.ID, TabRemarks, "Позначено усунутим, але немає опису дій чи підтвердження.")
			}
		}
	}

	sort.SliceStable(r.Issues, func(i, j int) bool {
		a, b := r.Issues[i], r.Issues[j]
		if sevRank(a.Severity) != sevRank(b.Severity) {
			return sevRank(a.Severity) < sevRank(b.Severity)
		}
		oa, ob := order[a.Field], order[b.Field]
		if a.Field == "" {
			oa = 1 << 20
		}
		if b.Field == "" {
			ob = 1 << 20
		}
		return oa < ob
	})
	for _, is := range r.Issues {
		switch is.Severity {
		case Blocker:
			r.Blockers++
		case Warning:
			r.Warnings++
		default:
			r.Infos++
		}
	}
	good := 0
	for _, n := range fields {
		st := p.StatusOf(n)
		if !st.Empty && !st.Over && st.Ready {
			good++
		}
	}
	if r.Fields > 0 {
		r.Percent = good * 100 / r.Fields
	}
	r.CanSubmit = r.Blockers == 0 && r.Fields > 0
	if r.Issues == nil {
		r.Issues = []Issue{}
	}
	r.Hint = hint(&r, p)
	return r
}

func hint(r *Report, p *project.Project) string {
	switch {
	case r.Blockers > 0:
		return fmt.Sprintf("Є %d блокувальних знахідок: поки їх не виправлено, відомості подавати не можна.", r.Blockers)
	case r.Warnings > 0:
		return fmt.Sprintf("Блокувальних знахідок немає, але є %d попереджень — переглянте їх перед поданням.", r.Warnings)
	case p.Case.Submission.Recorded:
		return "Подання зафіксовано. Серйозних зауважень немає."
	default:
		return "Серйозних зауважень немає: можна переходити до перенесення в НАЗЯВО."
	}
}

func sevRank(s string) int {
	switch s {
	case Blocker:
		return 0
	case Warning:
		return 1
	}
	return 2
}

func remarkLabel(r project.Remark) string {
	src := map[string]string{project.RemarkEG: "ЕГ", project.RemarkGER: "ГЕР", project.RemarkOwn: "власне"}[r.Source]
	s := fmt.Sprintf("%s, критерій %d", src, r.Criterion)
	if r.Sub != "" {
		s += ", " + r.Sub
	}
	return s + ": " + clip(r.Text, 70)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func uniq(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func parseDay(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	return t, err == nil
}

func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func shortDate(iso string) string {
	if t, err := time.Parse(time.RFC3339, iso); err == nil {
		return t.Format("02.01.2006")
	}
	return iso
}
