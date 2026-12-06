package diff

import (
	"sort"
	"strings"
	"unicode/utf8"

	"akop/internal/framework"
	"akop/internal/project"
)

// FieldChange — зміна відповіді в полі.
type FieldChange struct {
	Code     string `json:"code"`
	Title    string `json:"title"`
	Kind     string `json:"kind"` // added, removed, changed, ready
	OldLen   int    `json:"oldLen"`
	NewLen   int    `json:"newLen"`
	Added    int    `json:"added"`   // слів додано
	Removed  int    `json:"removed"` // слів видалено
	OldReady bool   `json:"oldReady"`
	NewReady bool   `json:"newReady"`
	Segs     []Seg  `json:"segs,omitempty"`
	OldText  string `json:"oldText"`
}

// NameChange — зміна переліку (докази, факти).
type NameChange struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// RemarkChange — зміна стану зауваження.
type RemarkChange struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	From  string `json:"from"` // порожньо, якщо зауваження нове
	To    string `json:"to"`   // порожньо, якщо видалено
}

// Summary — відмінності між двома станами справи.
type Summary struct {
	Fields          []FieldChange  `json:"fields"`
	EvidenceAdded   []NameChange   `json:"evidenceAdded"`
	EvidenceRemoved []NameChange   `json:"evidenceRemoved"`
	FactsAdded      []NameChange   `json:"factsAdded"`
	FactsRemoved    []NameChange   `json:"factsRemoved"`
	FactsChanged    []NameChange   `json:"factsChanged"`
	Remarks         []RemarkChange `json:"remarks"`
	StateFrom       string         `json:"stateFrom,omitempty"`
	StateTo         string         `json:"stateTo,omitempty"`
	Total           int            `json:"total"`
}

// Projects порівнює старий і новий стан справи. Поля — у порядку форми.
func Projects(old, cur *project.Project, fw *framework.Framework) Summary {
	s := Summary{
		Fields: []FieldChange{}, EvidenceAdded: []NameChange{}, EvidenceRemoved: []NameChange{},
		FactsAdded: []NameChange{}, FactsRemoved: []NameChange{}, FactsChanged: []NameChange{}, Remarks: []RemarkChange{},
	}
	seen := map[string]bool{}
	var codes []string
	for _, n := range fw.Fields(cur.Program.Level) {
		seen[n.Code] = true
		codes = append(codes, n.Code)
	}
	// відповіді на поля, яких уже немає у формі, теж показуємо
	var extra []string
	for _, p := range []*project.Project{old, cur} {
		for _, a := range p.Case.Answers {
			if !seen[a.Code] {
				seen[a.Code] = true
				extra = append(extra, a.Code)
			}
		}
	}
	sort.Strings(extra)
	codes = append(codes, extra...)
	for _, c := range codes {
		var ot, nt string
		var or, nr bool
		if a := old.Find(c); a != nil {
			ot, or = a.Text, a.Ready
		}
		if a := cur.Find(c); a != nil {
			nt, nr = a.Text, a.Ready
		}
		if ot == nt && or == nr {
			continue
		}
		title := c
		if n, ok := fw.Node(c); ok {
			title = n.Title
		}
		fc := FieldChange{Code: c, Title: title, OldLen: utf8.RuneCountInString(ot), NewLen: utf8.RuneCountInString(nt), OldReady: or, NewReady: nr, OldText: ot}
		switch {
		case ot == nt:
			fc.Kind = "ready"
		case strings.TrimSpace(ot) == "":
			fc.Kind = "added"
		case strings.TrimSpace(nt) == "":
			fc.Kind = "removed"
		default:
			fc.Kind = "changed"
		}
		if ot != nt {
			fc.Segs = Words(ot, nt)
			fc.Added, fc.Removed = Stat(fc.Segs)
		}
		s.Fields = append(s.Fields, fc)
	}

	oe, ne := map[string]project.Evidence{}, map[string]project.Evidence{}
	for _, e := range old.Case.Evidence {
		oe[e.ID] = e
	}
	for _, e := range cur.Case.Evidence {
		ne[e.ID] = e
	}
	for _, e := range cur.Case.Evidence {
		if _, ok := oe[e.ID]; !ok {
			s.EvidenceAdded = append(s.EvidenceAdded, NameChange{e.ID, e.Title})
		}
	}
	for _, e := range old.Case.Evidence {
		if _, ok := ne[e.ID]; !ok {
			s.EvidenceRemoved = append(s.EvidenceRemoved, NameChange{e.ID, e.Title})
		}
	}

	of, nf := map[string]project.Fact{}, map[string]project.Fact{}
	for _, f := range old.Case.Facts {
		of[f.ID] = f
	}
	for _, f := range cur.Case.Facts {
		nf[f.ID] = f
	}
	for _, f := range cur.Case.Facts {
		o, ok := of[f.ID]
		switch {
		case !ok:
			s.FactsAdded = append(s.FactsAdded, NameChange{f.ID, factLabel(f)})
		case o.Claim != f.Claim || o.Verdict != f.Verdict || o.Verified != f.Verified || o.Evidence != f.Evidence:
			s.FactsChanged = append(s.FactsChanged, NameChange{f.ID, factLabel(f)})
		}
	}
	for _, f := range old.Case.Facts {
		if _, ok := nf[f.ID]; !ok {
			s.FactsRemoved = append(s.FactsRemoved, NameChange{f.ID, factLabel(f)})
		}
	}

	or, nr := map[string]project.Remark{}, map[string]project.Remark{}
	for _, r := range old.Case.Remarks {
		or[r.ID] = r
	}
	for _, r := range cur.Case.Remarks {
		nr[r.ID] = r
	}
	for _, r := range cur.Case.Remarks {
		o, ok := or[r.ID]
		switch {
		case !ok:
			s.Remarks = append(s.Remarks, RemarkChange{r.ID, remarkLabel(r), "", r.Status})
		case o.Status != r.Status:
			s.Remarks = append(s.Remarks, RemarkChange{r.ID, remarkLabel(r), o.Status, r.Status})
		}
	}
	for _, r := range old.Case.Remarks {
		if _, ok := nr[r.ID]; !ok {
			s.Remarks = append(s.Remarks, RemarkChange{r.ID, remarkLabel(r), r.Status, ""})
		}
	}

	if old.Case.State != cur.Case.State {
		s.StateFrom, s.StateTo = old.Case.State, cur.Case.State
	}
	s.Total = len(s.Fields) + len(s.EvidenceAdded) + len(s.EvidenceRemoved) + len(s.FactsAdded) + len(s.FactsRemoved) + len(s.FactsChanged) + len(s.Remarks)
	if s.StateTo != "" {
		s.Total++
	}
	return s
}

func factLabel(f project.Fact) string { return f.Answer + ": " + clip(f.Claim, 80) }

func remarkLabel(r project.Remark) string {
	s := "критерій " + itoa(r.Criterion)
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

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
