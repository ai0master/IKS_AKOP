package akopfile

import (
	"testing"

	"akop/internal/project"
)

// Усі нові дані v15 переживають запис у .akop і читання назад.
func TestV15RoundTrip(t *testing.T) {
	p, fw := setup(t)
	p.Actor = "Гарант"
	_ = p.SetText(fw, "1.1", "Перший рядок\nдругий рядок <b> & «лапки»", at(1))
	_ = p.SetText(fw, "1.1", "Нова версія", at(60))
	_ = p.Submit(fw, "1.1", true, "Виконавець", at(61))
	_ = p.SetPassport(project.Passport{AccrType: project.AccrRegular, Year: "2026/2027", Department: "Кафедра"}, at(2))
	_ = p.SetKeyDates(map[string]string{project.KDFill: "2027-02-10"}, at(3))
	_ = p.SetAuditor("Іваненко І.", true, at(4))
	p.Case.State = project.StateInternalAudit
	_ = p.SetScore(fw, "1", "B", project.RiskLow, "Добре\nдуже", "Експерт", at(5))
	p.Case.State = project.StateExternalReview
	_, _ = p.AddRequest(fw, "rq1", project.RequestInput{Date: "2027-05-10", Code: "1", Text: "Запит\nз рядками", Due: "2027-05-15"}, at(6))
	p.Case.Evidence = append(p.Case.Evidence, project.Evidence{ID: "e1", Kind: "FILE", File: "evidence/a.pdf", SHA256: "aa", Title: "Док"})
	p.Case.State = project.StateDraft
	_ = p.ReplaceEvidenceFile("e1", "evidence/b.pdf", "bb", "Автор", at(7))
	p.PutSyllabus(project.Syllabus{Key: "ОК1", Name: "ОК1 БД", AnalyzedAt: "2026-12-02T10:00:00Z", Outcomes: []string{"1", "3"},
		Findings: []project.SyllabusFinding{{Criterion: 5, Severity: "MINOR", Kind: "INCOMPLETE", Source: "AI", Verified: true, Text: "Текст\nзнахідки", Quote: "цитата"}}}, at(8))

	got := open(t, p, at(100))
	a := got.Find("1.1")
	if a == nil || len(a.History) != 2 || a.History[0].Text != "Перший рядок\nдругий рядок <b> & «лапки»" || a.SubmittedHash != a.Hash {
		t.Fatalf("історія/подання: %+v", a)
	}
	if got.Case.Passport.Department != "Кафедра" || got.Case.Passport.AccrType != project.AccrRegular {
		t.Fatalf("паспорт: %+v", got.Case.Passport)
	}
	if got.KeyDates()[project.KDFill] != "2027-02-10" {
		t.Fatalf("дати: %v", got.KeyDates())
	}
	if len(got.Case.Auditors) != 1 || len(got.Case.Scores) != 1 || got.Case.Scores[0].Note != "Добре\nдуже" {
		t.Fatalf("аудитори/оцінки: %+v %+v", got.Case.Auditors, got.Case.Scores)
	}
	if len(got.Case.Requests) != 1 || got.Case.Requests[0].Text != "Запит\nз рядками" {
		t.Fatalf("запити: %+v", got.Case.Requests)
	}
	if e := got.FindEvidence("e1"); e == nil || e.Version != 2 || len(e.Versions) != 1 || e.Versions[0].SHA256 != "aa" {
		t.Fatalf("версії доказу: %+v", e)
	}
	if len(got.Case.Syllabi) != 1 || got.Case.Syllabi[0].Findings[0].Text != "Текст\nзнахідки" || !got.Case.Syllabi[0].Findings[0].Verified {
		t.Fatalf("силабуси: %+v", got.Case.Syllabi)
	}
}

func TestMergeV15(t *testing.T) {
	local, in := &project.Project{}, &project.Project{}
	local.Case.Passport = project.Passport{Department: "Стара", UpdatedAt: "2026-12-01T10:00:00Z"}
	in.Case.Passport = project.Passport{Department: "Нова", UpdatedAt: "2026-12-02T10:00:00Z"}
	local.Case.Auditors = []project.AuditorRef{{Name: "Іваненко І.", At: "2026-12-01T10:00:00Z"}}
	in.Case.Auditors = []project.AuditorRef{{Name: "іваненко і.", At: "2026-12-02T10:00:00Z", Removed: true}, {Name: "Сидоренко С.", At: "2026-12-02T10:00:00Z"}}
	local.Case.Scores = []project.Score{{Section: "1", Level: "A", At: "2026-12-03T10:00:00Z"}}
	in.Case.Scores = []project.Score{{Section: "1", Level: "C", At: "2026-12-02T10:00:00Z"}, {Section: "2", Level: "B", At: "2026-12-02T10:00:00Z"}}
	local.Case.Requests = []project.ExpertRequest{{ID: "r1", Text: "Старий", UpdatedAt: "2026-12-01T10:00:00Z"}}
	in.Case.Requests = []project.ExpertRequest{{ID: "r1", Text: "Новий", UpdatedAt: "2026-12-02T10:00:00Z"}, {ID: "r2", Text: "Інший", UpdatedAt: "2026-12-02T10:00:00Z"}}
	local.Case.Answers = []project.Answer{{Code: "1.1", History: []project.TextVersion{{At: "t1", Hash: "h1", Text: "A"}, {At: "t3", Hash: "h3", Text: "C"}}}}
	in.Case.Answers = []project.Answer{{Code: "1.1", SubmittedAt: "t9", SubmittedHash: "h3", History: []project.TextVersion{{At: "t1", Hash: "h1", Text: "A"}, {At: "t2", Hash: "h2", Text: "B"}}}}
	local.Case.Syllabi = []project.Syllabus{{Key: "ОК1", AnalyzedAt: "2026-12-01T10:00:00Z", Name: "стара"}}
	in.Case.Syllabi = []project.Syllabus{{Key: "ОК1", AnalyzedAt: "2026-12-02T10:00:00Z", Name: "нова"}, {Key: "ОК2", AnalyzedAt: "2026-12-02T10:00:00Z"}}

	mergeV15(local, in)

	if local.Case.Passport.Department != "Нова" {
		t.Errorf("паспорт: %+v", local.Case.Passport)
	}
	if len(local.Case.Auditors) != 2 || !local.Case.Auditors[0].Removed {
		t.Errorf("аудитори: %+v", local.Case.Auditors)
	}
	if len(local.Case.Scores) != 2 || local.Case.Scores[0].Level != "A" || local.Case.Scores[1].Section != "2" {
		t.Errorf("оцінки (локальна новіша має лишитись): %+v", local.Case.Scores)
	}
	if len(local.Case.Requests) != 2 || local.Case.Requests[0].Text != "Новий" {
		t.Errorf("запити: %+v", local.Case.Requests)
	}
	h := local.Find("1.1").History
	if len(h) != 3 || h[0].At != "t1" || h[1].At != "t2" || h[2].At != "t3" {
		t.Errorf("історія: %+v", h)
	}
	if local.Find("1.1").SubmittedAt != "t9" {
		t.Error("подання гаранту не перенеслось")
	}
	if len(local.Case.Syllabi) != 2 || local.Case.Syllabi[0].Name != "нова" {
		t.Errorf("силабуси: %+v", local.Case.Syllabi)
	}
}

func TestMergeEvidenceVersionLine(t *testing.T) {
	// вхідний доказ — нащадок локального (та сама лінія версій) → заміна без дубля
	local, fw := setup(t)
	local.Case.Evidence = []project.Evidence{{ID: "e1", Kind: "FILE", File: "evidence/a.pdf", SHA256: "aa", Title: "Док", Version: 1}}
	in := open(t, local, at(1))
	in.Case.Evidence = []project.Evidence{{ID: "e1", Kind: "FILE", File: "evidence/b.pdf", SHA256: "bb", Title: "Док", Version: 2,
		Versions: []project.EvVersion{{N: 1, File: "evidence/a.pdf", SHA256: "aa"}}}}
	b, err := Export(in, "PC", at(2), func(rel string) ([]byte, error) { return []byte("data-" + rel), nil })
	if err != nil {
		t.Fatal(err)
	}
	imp, err := Import(b)
	if err != nil {
		t.Fatal(err)
	}
	files, err := Apply(local, imp, fw, nil, at(3))
	if err != nil {
		t.Fatal(err)
	}
	if len(local.Case.Evidence) != 1 || local.Case.Evidence[0].SHA256 != "bb" || local.Case.Evidence[0].Version != 2 {
		t.Fatalf("%+v", local.Case.Evidence)
	}
	if _, ok := files["evidence/b.pdf"]; !ok {
		t.Fatalf("новий файл не повернуто для запису: %v", files)
	}
	// локальний — нащадок вхідного → вхідний ігнорується
	in2 := open(t, local, at(4))
	in2.Case.Evidence = []project.Evidence{{ID: "e1", Kind: "FILE", File: "evidence/a.pdf", SHA256: "aa", Title: "Док", Version: 1}}
	b, _ = Export(in2, "PC", at(5), func(rel string) ([]byte, error) { return []byte("x"), nil })
	imp, _ = Import(b)
	if _, err := Apply(local, imp, fw, nil, at(6)); err != nil {
		t.Fatal(err)
	}
	if len(local.Case.Evidence) != 1 || local.Case.Evidence[0].SHA256 != "bb" {
		t.Fatalf("старіша версія не має перемагати: %+v", local.Case.Evidence)
	}
}
