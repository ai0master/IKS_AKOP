package matrix

import (
	"fmt"
	"sort"
	"strings"

	"akop/internal/project"
)

// Важливість знахідок (збігається з пакетом readiness).
const (
	Blocker = "blocker"
	Warning = "warning"
	Info    = "info"
)

// Коди перевірок.
const (
	CodeUncovered  = "MATRIX_UNCOVERED"     // ПРН не забезпечується жодним компонентом
	CodeNoOutcomes = "MATRIX_NO_OUTCOMES"   // у компонента немає жодного ПРН
	CodeMismatch   = "MATRIX_MISMATCH"      // матриця й РПНД розходяться
	CodeNoRPND     = "MATRIX_NO_RPND"       // для компонента не знайдено РПНД
	CodeRuLit      = "MATRIX_RU_LITERATURE" // російськомовна література в РПНД
	CodeElective   = "MATRIX_ELECTIVE"      // частка вибіркових компонентів
	CodeCredits    = "MATRIX_CREDITS"       // сума кредитів
)

// MinElectiveShare — найменша частка вибіркових кредитів (стаття 62 Закону «Про вищу освіту»); звіряйте з чинною редакцією.
const MinElectiveShare = 0.25

// Finding — знахідка перевірки матриці.
type Finding struct {
	Severity  string `json:"severity"`
	Code      string `json:"code"`
	Component string `json:"component,omitempty"` // код компонента
	Outcome   string `json:"outcome,omitempty"`
	Message   string `json:"message"`
}

// Coverage — скільки компонентів забезпечують кожен ПРН.
type Coverage struct {
	Outcome string   `json:"outcome"`
	Count   int      `json:"count"`
	By      []string `json:"by"`
}

// Report — результат перевірки матриці.
type Report struct {
	Findings    []Finding  `json:"findings"`
	Coverage    []Coverage `json:"coverage"`
	Components  int        `json:"components"`
	Outcomes    int        `json:"outcomes"`
	Scanned     int        `json:"scanned"`
	TotalCredit float64    `json:"totalCredits"`
	ElectiveCr  float64    `json:"electiveCredits"`
}

// Check перевіряє матрицю. level — рівень освіти (B, M, PhD) для орієнтовної суми кредитів.
func Check(m project.Matrix, level string) Report {
	r := Report{Findings: []Finding{}, Coverage: []Coverage{}, Components: len(m.Components), Outcomes: len(m.Outcomes)}
	if len(m.Components) == 0 {
		return r
	}
	add := func(sev, code, comp, out, f string, a ...any) {
		r.Findings = append(r.Findings, Finding{Severity: sev, Code: code, Component: comp, Outcome: out, Message: fmt.Sprintf(f, a...)})
	}
	by := map[string][]string{}
	for _, c := range m.Components {
		for _, o := range c.Planned {
			by[o] = append(by[o], c.Code)
		}
	}
	for _, o := range m.Outcomes {
		r.Coverage = append(r.Coverage, Coverage{Outcome: o, Count: len(by[o]), By: orEmpty(by[o])})
		if len(by[o]) == 0 {
			add(Blocker, CodeUncovered, "", o, "ПРН %s не забезпечується жодним компонентом матриці.", o)
		}
	}
	noRPND := 0
	var ru []string
	for _, c := range m.Components {
		label := c.Code
		if c.Name != "" {
			label += " «" + c.Name + "»"
		}
		if len(c.Planned) == 0 {
			add(Warning, CodeNoOutcomes, c.Code, "", "%s: у матриці не позначено жодного ПРН.", label)
		}
		if c.Scanned {
			r.Scanned++
			missing := diffSets(c.Planned, c.Declared)
			extra := diffSets(c.Declared, c.Planned)
			if len(missing) > 0 || len(extra) > 0 {
				var parts []string
				parts = append(parts, fmt.Sprintf("у матриці ПРН: %s; у РПНД: %s", Describe(c.Planned), Describe(c.Declared)))
				if len(missing) > 0 {
					parts = append(parts, "немає в РПНД: "+Describe(missing))
				}
				if len(extra) > 0 {
					parts = append(parts, "немає в матриці: "+Describe(extra))
				}
				add(Blocker, CodeMismatch, c.Code, "", "%s: розбіжність матриці й РПНД (%s).", label, strings.Join(parts, "; "))
			}
			if c.RuLit > 0 {
				ru = append(ru, c.Code)
				add(Warning, CodeRuLit, c.Code, "", "%s: у літературі РПНД є джерела з ознаками російської мови (%d), напр.: %s", label, c.RuLit, c.RuSample)
			}
		} else {
			noRPND++
		}
		r.TotalCredit += c.Credits
		if c.Elective {
			r.ElectiveCr += c.Credits
		}
	}
	if noRPND > 0 {
		sev := Info
		if r.Scanned > 0 {
			sev = Warning // частину РПНД вже прочитано — решта виділяється
		}
		var names []string
		for _, c := range m.Components {
			if !c.Scanned {
				names = append(names, c.Code)
			}
		}
		if len(names) > 15 {
			names = append(names[:15], "…")
		}
		add(sev, CodeNoRPND, "", "", "Для %d з %d компонентів РПНД не прочитано (%s). Завантажте їх у «Джерела ОП» і натисніть «Прочитати РПНД».", noRPND, len(m.Components), strings.Join(names, ", "))
	}
	if r.TotalCredit > 0 {
		share := r.ElectiveCr / r.TotalCredit
		if share+1e-9 < MinElectiveShare {
			add(Warning, CodeElective, "", "", "Вибіркові компоненти становлять %.0f%% кредитів переліку (%s із %s); за законом студент має вибирати не менше 25%% — звірте позначки «вибірковий» та перелік.", share*100, fmtCr(r.ElectiveCr), fmtCr(r.TotalCredit))
		}
		if exp := expectedCredits(level); len(exp) > 0 {
			ok := false
			for _, e := range exp {
				if absf(r.TotalCredit-e) < 0.01 {
					ok = true
				}
			}
			if !ok {
				add(Info, CodeCredits, "", "", "Сума кредитів у переліку — %s; для цього рівня типово %s. Якщо в таблиці не всі компоненти (практики, атестація), це нормально.", fmtCr(r.TotalCredit), joinF(exp))
			}
		}
	}
	sort.SliceStable(r.Findings, func(i, j int) bool { return rank(r.Findings[i].Severity) < rank(r.Findings[j].Severity) })
	return r
}

func rank(s string) int {
	switch s {
	case Blocker:
		return 0
	case Warning:
		return 1
	}
	return 2
}

func orEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func expectedCredits(level string) []float64 {
	switch strings.ToUpper(level) {
	case "B":
		return []float64{240, 180}
	case "M":
		return []float64{90, 120}
	}
	return nil
}

func fmtCr(v float64) string {
	if v == float64(int(v)) {
		return fmt.Sprintf("%d", int(v))
	}
	return fmt.Sprintf("%.1f", v)
}

func joinF(l []float64) string {
	var s []string
	for _, v := range l {
		s = append(s, fmtCr(v))
	}
	return strings.Join(s, " або ")
}

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}
