package akopfile

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
)

// Дія для поля при злитті.
const (
	ActSame     = "SAME"
	ActIncoming = "TAKE_INCOMING"
	ActLocal    = "KEEP_LOCAL"
	ActConflict = "CONFLICT"
)

// Conflict — поле, змінене з обох боків.
type Conflict struct {
	Code            string `json:"code"`
	Title           string `json:"title"`
	LocalText       string `json:"localText"`
	IncomingText    string `json:"incomingText"`
	LocalUpdated    string `json:"localUpdated"`
	IncomingUpdated string `json:"incomingUpdated"`
}

// Plan — результат порівняння копій.
type Plan struct {
	Actions       map[string]string `json:"actions"`
	TakeIncoming  []string          `json:"takeIncoming"`
	KeepLocal     []string          `json:"keepLocal"`
	Conflicts     []Conflict        `json:"conflicts"`
	NewEvidence   int               `json:"newEvidence"`
	IncomingRev   int               `json:"incomingRevision"`
	IncomingSaved string            `json:"incomingSavedAt"`
	IncomingBy    string            `json:"incomingSavedBy"`
}

// Resolution — рішення гаранта для конфліктного поля.
type Resolution struct {
	Choice string `json:"choice"` // local, incoming, custom
	Text   string `json:"text"`
}

var emptyHash = project.HashText("")

type view struct {
	text, hash, base, updated string
	ready                     bool
	version                   int
}

func viewOf(a *project.Answer) view {
	if a == nil {
		return view{hash: emptyHash, base: emptyHash}
	}
	return view{a.Text, a.Hash, a.BaseHash, a.UpdatedAt, a.Ready, a.Version}
}

// decide застосовує правила за хешами тексту: hash — поточний, base — стан останньої синхронізації.
func decide(l, i view) string {
	switch {
	case l.hash == i.hash:
		return ActSame
	case l.hash == emptyHash && l.base == emptyHash: // локально поле ще не заповнювали
		return ActIncoming
	case i.hash == i.base: // у вхідній копії немає нових змін цього поля
		return ActLocal
	case l.base == i.hash: // вхідний текст — предок локального: локальна копія новіша
		return ActLocal
	case l.hash == i.base: // локальний текст збігається з предком вхідної копії
		return ActIncoming
	case l.hash == l.base: // локально не змінювали після останньої синхронізації
		if i.updated > l.updated {
			return ActIncoming
		}
		return ActLocal // застарілий файл
	}
	return ActConflict
}

// Compare будує план злиття; local і incoming не змінюються.
func Compare(local *project.Project, in *Imported, fw *framework.Framework) (*Plan, error) {
	if local.ProjectID != in.Project.ProjectID {
		return nil, errors.New("файл належить іншому проєкту")
	}
	pl := &Plan{Actions: map[string]string{}, IncomingRev: in.Project.Revision, IncomingSaved: in.Project.SavedAt, IncomingBy: in.Project.SavedBy}
	codes := map[string]bool{}
	for _, a := range local.Case.Answers {
		codes[a.Code] = true
	}
	for _, a := range in.Project.Case.Answers {
		codes[a.Code] = true
	}
	var list []string
	for c := range codes {
		list = append(list, c)
	}
	sort.Strings(list)
	for _, c := range list {
		l, i := viewOf(local.Find(c)), viewOf(in.Project.Find(c))
		act := decide(l, i)
		pl.Actions[c] = act
		switch act {
		case ActIncoming:
			pl.TakeIncoming = append(pl.TakeIncoming, c)
		case ActLocal:
			pl.KeepLocal = append(pl.KeepLocal, c)
		case ActConflict:
			title := c
			if n, ok := fw.Node(c); ok {
				title = c + " " + n.Title
			}
			pl.Conflicts = append(pl.Conflicts, Conflict{Code: c, Title: title, LocalText: l.text, IncomingText: i.text, LocalUpdated: l.updated, IncomingUpdated: i.updated})
		}
	}
	have := map[string]bool{}
	for _, e := range local.Case.Evidence {
		have[e.ID] = true
	}
	for _, e := range in.Project.Case.Evidence {
		if !have[e.ID] {
			pl.NewEvidence++
		}
	}
	return pl, nil
}

// Apply виконує злиття в local. Усі конфлікти мають бути розв'язані.
// Нові файли доказів повертаються у вигляді шлях→вміст для запису на диск.
func Apply(local *project.Project, in *Imported, fw *framework.Framework, res map[string]Resolution, now time.Time) (newFiles map[string][]byte, err error) {
	pl, err := Compare(local, in, fw)
	if err != nil {
		return nil, err
	}
	for _, c := range pl.Conflicts {
		r, ok := res[c.Code]
		if !ok || (r.Choice != "local" && r.Choice != "incoming" && r.Choice != "custom") {
			return nil, fmt.Errorf("не розв'язано конфлікт у полі %s", c.Code)
		}
	}
	taken, kept, resolved := 0, 0, 0
	for code, act := range pl.Actions {
		if act == ActSame {
			if a := local.Find(code); a != nil {
				a.BaseHash = a.Hash
			}
			continue
		}
		ia := in.Project.Find(code)
		var iHash string
		if ia != nil {
			iHash = ia.Hash
		} else {
			iHash = emptyHash
		}
		setIncoming := func() {
			n, _ := fw.Node(code)
			var ft string
			if n != nil {
				ft = n.FieldType
			}
			a := local.Find(code)
			if a == nil {
				local.Case.Answers = append(local.Case.Answers, project.Answer{Code: code, Type: ft})
				a = &local.Case.Answers[len(local.Case.Answers)-1]
			}
			ver := a.Version
			if ia != nil && ia.Version > ver {
				ver = ia.Version
			}
			if ia != nil {
				a.Text, a.Hash, a.Ready, a.UpdatedAt = ia.Text, ia.Hash, ia.Ready, ia.UpdatedAt
			}
			a.Version, a.BaseHash = ver+1, iHash
		}
		switch act {
		case ActIncoming:
			setIncoming()
			taken++
		case ActLocal:
			if a := local.Find(code); a != nil {
				a.BaseHash = iHash
			}
			kept++
		case ActConflict:
			r := res[code]
			switch r.Choice {
			case "incoming":
				setIncoming()
			case "local":
				if a := local.Find(code); a != nil {
					a.BaseHash = iHash
				}
			case "custom":
				n, ok := fw.Node(code)
				if !ok {
					return nil, fmt.Errorf("невідоме поле %s", code)
				}
				if err := project.Validate(*n, r.Text); err != nil {
					return nil, fmt.Errorf("поле %s: %w", code, err)
				}
				a := local.Find(code)
				if a == nil {
					local.Case.Answers = append(local.Case.Answers, project.Answer{Code: code, Type: n.FieldType, Hash: emptyHash})
					a = &local.Case.Answers[len(local.Case.Answers)-1]
				}
				a.Text, a.Hash, a.Ready, a.BaseHash = r.Text, project.HashText(r.Text), false, iHash
				a.Version++
				a.UpdatedAt = now.UTC().Format(time.RFC3339)
			}
			resolved++
		}
	}
	// позначки перенесення: лишаємо лише ті, що відповідають поточному тексту; додаємо вхідні, що збігаються
	var marks []project.Mark
	seen := map[string]bool{}
	cur := func(code string) string {
		if a := local.Find(code); a != nil {
			return a.Hash
		}
		return emptyHash
	}
	for _, m := range append(append([]project.Mark{}, local.Case.Marks...), in.Project.Case.Marks...) {
		if !seen[m.Code] && m.Hash == cur(m.Code) {
			seen[m.Code] = true
			marks = append(marks, m)
		}
	}
	local.Case.Marks = marks
	// докази
	newFiles = map[string][]byte{}
	have := map[string]*project.Evidence{}
	for i := range local.Case.Evidence {
		have[local.Case.Evidence[i].ID] = &local.Case.Evidence[i]
	}
	idMap := map[string]string{}
	for _, e := range in.Project.Case.Evidence {
		if ex, ok := have[e.ID]; ok {
			if ex.SHA256 == e.SHA256 {
				continue
			}
			// одна лінія версій: нащадок замінює предка, інакше — конфлікт (зберігаємо обидва)
			if descends(e, ex.SHA256) {
				for _, rel := range evidenceFiles(e) {
					if f, ok := in.Files[rel]; ok && rel != "" && !fileKnown(local, rel) {
						newFiles[rel] = f
					}
				}
				ex.File, ex.SHA256, ex.Version, ex.Versions = e.File, e.SHA256, e.Version, e.Versions
				continue
			}
			if descends(*ex, e.SHA256) {
				continue
			}
			e2 := e
			e2.ID = e.ID + "-i"
			idMap[e.ID] = e2.ID
			e = e2
		}
		if e.Kind == "FILE" {
			for _, rel := range evidenceFiles(e) {
				newFiles[rel] = in.Files[rel]
			}
		}
		local.Case.Evidence = append(local.Case.Evidence, e)
	}
	linkSeen := map[string]bool{}
	for _, l := range local.Case.Links {
		linkSeen[l.Answer+"|"+l.Evidence] = true
	}
	for _, l := range in.Project.Case.Links {
		if m, ok := idMap[l.Evidence]; ok {
			l.Evidence = m
		}
		if !linkSeen[l.Answer+"|"+l.Evidence] {
			linkSeen[l.Answer+"|"+l.Evidence] = true
			local.Case.Links = append(local.Case.Links, l)
		}
	}
	// факти: об'єднання за id (при збігу лишається локальний), посилання на доказ переписуємо за idMap
	factSeen := map[string]bool{}
	for _, f := range local.Case.Facts {
		factSeen[f.ID] = true
	}
	evHave := map[string]bool{}
	for _, e := range local.Case.Evidence {
		evHave[e.ID] = true
	}
	for _, f := range in.Project.Case.Facts {
		if m, ok := idMap[f.Evidence]; ok {
			f.Evidence = m
		}
		if !factSeen[f.ID] && evHave[f.Evidence] {
			factSeen[f.ID] = true
			local.Case.Facts = append(local.Case.Facts, f)
		}
	}
	mergeExpert(local, in.Project)
	mergeDeadlines(local, in.Project)
	mergeWorkflow(local, in.Project)
	mergeV15(local, in.Project)
	if in.Project.Case.Matrix.UpdatedAt > local.Case.Matrix.UpdatedAt {
		local.Case.Matrix = in.Project.Case.Matrix
	}
	local.Case.PruneRefs()
	// журнал: об'єднання за id
	logSeen := map[string]bool{}
	for _, e := range local.Case.Log {
		logSeen[e.ID] = true
	}
	for _, e := range in.Project.Case.Log {
		if !logSeen[e.ID] {
			local.Case.Log = append(local.Case.Log, e)
		}
	}
	sort.SliceStable(local.Case.Log, func(i, j int) bool { return local.Case.Log[i].At < local.Case.Log[j].At })
	// стан і подання
	if in.Project.Case.StateAt > local.Case.StateAt {
		local.Case.State, local.Case.StateAt = in.Project.Case.State, in.Project.Case.StateAt
	}
	if in.Project.Case.Submission.Recorded && !local.Case.Submission.Recorded {
		local.Case.Submission = in.Project.Case.Submission
	}
	if local.Program.Name == "" {
		local.Program = in.Project.Program
	}
	if in.Project.Revision > local.Revision {
		local.Revision = in.Project.Revision
	}
	local.Revision++
	local.Log(now, "Імпорт файлу проєкту (ревізія %d, %s): оновлено %d, збережено локальних %d, конфліктів розв'язано %d",
		in.Project.Revision, in.Project.SavedBy, taken, kept, resolved)
	return newFiles, nil
}

// mergeExpert зливає імпортовані документи експертів і зауваження: за id, новіша зміна перемагає (при рівності — локальна).
func mergeExpert(local, in *project.Project) {
	le, ie := &local.Case.Expert, in.Case.Expert
	fill := func(dst *string, src string) {
		if *dst == "" {
			*dst = src
		}
	}
	fill(&le.ProgramID, ie.ProgramID)
	fill(&le.ProgramName, ie.ProgramName)
	if le.EGFile == "" {
		le.EGFile, le.EGVisit, le.EGDecision = ie.EGFile, ie.EGVisit, ie.EGDecision
	}
	if le.GERFile == "" {
		le.GERFile, le.GERDate, le.GERCase, le.GERVotes, le.GERDecision = ie.GERFile, ie.GERDate, ie.GERCase, ie.GERVotes, ie.GERDecision
	}
	for _, c := range ie.Levels {
		found := false
		for i := range le.Levels {
			if le.Levels[i].N != c.N {
				continue
			}
			found = true
			fill(&le.Levels[i].EG, c.EG)
			fill(&le.Levels[i].GER, c.GER)
			fill(&le.Levels[i].Strengths, c.Strengths)
			fill(&le.Levels[i].Reason, c.Reason)
		}
		if !found {
			le.Levels = append(le.Levels, c)
		}
	}
	sort.SliceStable(le.Levels, func(i, j int) bool { return le.Levels[i].N < le.Levels[j].N })
	idx := map[string]int{}
	for i, r := range local.Case.Remarks {
		idx[r.ID] = i
	}
	for _, r := range in.Case.Remarks {
		i, ok := idx[r.ID]
		switch {
		case !ok:
			idx[r.ID] = len(local.Case.Remarks)
			local.Case.Remarks = append(local.Case.Remarks, r)
		case r.UpdatedAt > local.Case.Remarks[i].UpdatedAt:
			local.Case.Remarks[i] = r
		}
	}
}

// mergeDeadlines зливає власні терміни: за id, новіша зміна перемагає (при рівності — локальна).
func mergeDeadlines(local, in *project.Project) {
	idx := map[string]int{}
	for i, d := range local.Case.Deadlines {
		idx[d.ID] = i
	}
	for _, d := range in.Case.Deadlines {
		i, ok := idx[d.ID]
		switch {
		case !ok:
			idx[d.ID] = len(local.Case.Deadlines)
			local.Case.Deadlines = append(local.Case.Deadlines, d)
		case d.UpdatedAt > local.Case.Deadlines[i].UpdatedAt:
			local.Case.Deadlines[i] = d
		}
	}
}

// mergeWorkflow зливає дані ролей: призначення, верифікацію, зауваження, погодження, рішення й оприлюднення.
func mergeWorkflow(local, in *project.Project) {
	// призначення та верифікація — за міткою часу, новіша перемагає (при рівності — локальна)
	for _, ia := range in.Case.Answers {
		if ia.AssigneeAt == "" && ia.VerifiedAt == "" {
			continue
		}
		la := local.Find(ia.Code)
		if la == nil {
			local.Case.Answers = append(local.Case.Answers, project.Answer{Code: ia.Code, Type: ia.Type, Hash: emptyHash, BaseHash: emptyHash})
			la = &local.Case.Answers[len(local.Case.Answers)-1]
		}
		if ia.AssigneeAt > la.AssigneeAt {
			la.Assignee, la.AssigneeAt = ia.Assignee, ia.AssigneeAt
		}
		if ia.VerifiedAt > la.VerifiedAt {
			la.VerifiedHash, la.VerifiedAt, la.VerifiedBy = ia.VerifiedHash, ia.VerifiedAt, ia.VerifiedBy
		}
	}
	// зауваження — за id
	idx := map[string]int{}
	for i, c := range local.Case.Comments {
		idx[c.ID] = i
	}
	for _, c := range in.Case.Comments {
		i, ok := idx[c.ID]
		switch {
		case !ok:
			idx[c.ID] = len(local.Case.Comments)
			local.Case.Comments = append(local.Case.Comments, c)
		case c.UpdatedAt > local.Case.Comments[i].UpdatedAt:
			local.Case.Comments[i] = c
		}
	}
	sort.SliceStable(local.Case.Comments, func(i, j int) bool { return local.Case.Comments[i].CreatedAt < local.Case.Comments[j].CreatedAt })
	// маршрут погодження: більше коло перемагає; в одному колі рішення крок за кроком
	la, ia := &local.Case.Approval, in.Case.Approval
	switch {
	case ia.Round > la.Round:
		*la = ia
	case ia.Round == la.Round && ia.Round > 0:
		for i := range la.Steps {
			if i < len(ia.Steps) && la.Steps[i].Status == project.StepPending && ia.Steps[i].Status != project.StepPending {
				la.Steps[i] = ia.Steps[i]
			}
		}
	}
	if in.Case.Decision.Recorded && !local.Case.Decision.Recorded {
		local.Case.Decision = in.Case.Decision
	}
	if in.Case.Publication.Recorded && !local.Case.Publication.Recorded {
		local.Case.Publication = in.Case.Publication
	}
}

// descends: чи є sha у попередніх версіях доказу e (тобто e — нащадок файлу з таким хешем).
func descends(e project.Evidence, sha string) bool {
	for _, v := range e.Versions {
		if v.SHA256 == sha {
			return true
		}
	}
	return false
}

func fileKnown(p *project.Project, rel string) bool {
	for _, e := range p.Case.Evidence {
		if e.File == rel {
			return true
		}
		for _, v := range e.Versions {
			if v.File == rel {
				return true
			}
		}
	}
	return false
}

// mergeV15 зливає паспорт, аудиторів, оцінки, запити ЕГ, подання гаранту та історію версій тексту.
func mergeV15(local, in *project.Project) {
	if in.Case.Passport.UpdatedAt > local.Case.Passport.UpdatedAt {
		local.Case.Passport = in.Case.Passport
	}
	// аудитори — за іменем, новіша зміна перемагає
	for _, ia := range in.Case.Auditors {
		found := false
		for i := range local.Case.Auditors {
			if project.SameName(local.Case.Auditors[i].Name, ia.Name) {
				found = true
				if ia.At > local.Case.Auditors[i].At {
					local.Case.Auditors[i] = ia
				}
			}
		}
		if !found {
			local.Case.Auditors = append(local.Case.Auditors, ia)
		}
	}
	// оцінки — за розділом
	for _, is := range in.Case.Scores {
		found := false
		for i := range local.Case.Scores {
			if local.Case.Scores[i].Section == is.Section {
				found = true
				if is.At > local.Case.Scores[i].At {
					local.Case.Scores[i] = is
				}
			}
		}
		if !found {
			local.Case.Scores = append(local.Case.Scores, is)
		}
	}
	sort.SliceStable(local.Case.Scores, func(i, j int) bool { return local.Case.Scores[i].Section < local.Case.Scores[j].Section })
	// запити ЕГ — за id
	idx := map[string]int{}
	for i, r := range local.Case.Requests {
		idx[r.ID] = i
	}
	for _, r := range in.Case.Requests {
		i, ok := idx[r.ID]
		switch {
		case !ok:
			idx[r.ID] = len(local.Case.Requests)
			local.Case.Requests = append(local.Case.Requests, r)
		case r.UpdatedAt > local.Case.Requests[i].UpdatedAt:
			local.Case.Requests[i] = r
		}
	}
	// результати аналізу РПНД — за ключем, новіший аналіз перемагає
	for _, is := range in.Case.Syllabi {
		found := false
		for i := range local.Case.Syllabi {
			if local.Case.Syllabi[i].Key == is.Key {
				found = true
				if is.AnalyzedAt > local.Case.Syllabi[i].AnalyzedAt {
					local.Case.Syllabi[i] = is
				}
			}
		}
		if !found {
			local.Case.Syllabi = append(local.Case.Syllabi, is)
		}
	}
	// подання гаранту та історія тексту
	for _, ia := range in.Case.Answers {
		la := local.Find(ia.Code)
		if la == nil {
			continue
		}
		if ia.SubmittedAt > la.SubmittedAt {
			la.SubmittedHash, la.SubmittedAt, la.SubmittedBy = ia.SubmittedHash, ia.SubmittedAt, ia.SubmittedBy
		}
		la.History = mergeHistory(la.History, ia.History)
	}
}

func mergeHistory(a, b []project.TextVersion) []project.TextVersion {
	if len(b) == 0 {
		return a
	}
	seen := map[string]bool{}
	out := append([]project.TextVersion{}, a...)
	for _, v := range a {
		seen[v.At+"|"+v.Hash] = true
	}
	for _, v := range b {
		if !seen[v.At+"|"+v.Hash] {
			out = append(out, v)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > project.MaxHistory {
		out = out[len(out)-project.MaxHistory:]
	}
	return out
}
