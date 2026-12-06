package readiness

import (
	"strings"
	"testing"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
)

var now = time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)

func setup(t *testing.T) (*project.Project, *framework.Framework) {
	t.Helper()
	fw, err := framework.Load2024()
	if err != nil {
		t.Fatal(err)
	}
	return project.New("p1", project.Program{EdboID: "1", Name: "КН", Level: "B"}, fw, now), fw
}

func has(r Report, code, field string) *Issue {
	for i := range r.Issues {
		if r.Issues[i].Code == code && (field == "" || r.Issues[i].Field == field) {
			return &r.Issues[i]
		}
	}
	return nil
}

func TestEmptyProjectBlocks(t *testing.T) {
	p, fw := setup(t)
	r := Check(p, fw, now)
	if r.CanSubmit || r.Blockers != 74 || r.Fields != 74 || r.Percent != 0 {
		t.Fatalf("%+v", r)
	}
	if has(r, CodeEmpty, "1.1") == nil {
		t.Fatal("немає EMPTY для 1.1")
	}
}

func TestFieldChecks(t *testing.T) {
	p, fw := setup(t)
	long := strings.Repeat("Програма відповідає стандарту вищої освіти. ", 6)
	_ = p.SetText(fw, "1.1", long, now)
	_ = p.SetReady(fw, "1.1", true, now)
	_ = p.SetText(fw, "1.2", "TODO дописати про стандарти", now)
	_ = p.SetText(fw, "1.4", "Це обґрунтовується літературою Издательство Москва ы", now)
	_ = p.SetText(fw, "1.5", long, now) // дубль 1.1
	_ = p.SetText(fw, "1.6", strings.Repeat("я", 1600), now)
	r := Check(p, fw, now)
	if has(r, CodeEmpty, "1.1") != nil {
		t.Error("1.1 заповнене")
	}
	if has(r, CodeNotReady, "1.2") == nil || has(r, CodeNotReady, "1.1") != nil {
		t.Error("NOT_READY")
	}
	if i := has(r, CodePlaceholder, "1.2"); i == nil || i.Severity != Warning {
		t.Errorf("PLACEHOLDER: %+v", i)
	}
	if has(r, CodeRussian, "1.4") == nil {
		t.Error("RUSSIAN_LETTERS")
	}
	if has(r, CodeRussian, "1.1") != nil {
		t.Error("хибний RUSSIAN у 1.1")
	}
	if i := has(r, CodeDuplicate, "1.5"); i == nil || !strings.Contains(i.Message, "1.1") {
		t.Errorf("DUPLICATE: %+v", i)
	}
	if i := has(r, CodeOverLimit, "1.6"); i == nil || i.Severity != Blocker {
		t.Errorf("OVER_LIMIT: %+v", i)
	}
	if has(r, CodeNotTransferred, "1.1") == nil {
		t.Error("NOT_TRANSFERRED для готового")
	}
	if r.Percent != 1*100/74 {
		t.Errorf("percent %d", r.Percent)
	}
	// сортування: блокери першими
	if r.Issues[0].Severity != Blocker {
		t.Errorf("перша знахідка %v", r.Issues[0])
	}
}

func TestStaleMark(t *testing.T) {
	p, fw := setup(t)
	_ = p.SetText(fw, "1.1", strings.Repeat("Текст. ", 30), now)
	_ = p.SetReady(fw, "1.1", true, now)
	_ = p.SetMark(fw, "1.1", true, now)
	if r := Check(p, fw, now); has(r, CodeStaleMark, "1.1") != nil || has(r, CodeNotTransferred, "1.1") != nil {
		t.Fatal("перенесене поле не має мати зауважень")
	}
	// ручна підміна позначки: хеш не збігається з текстом
	p.Case.Marks[0].Hash = "old"
	if r := Check(p, fw, now); has(r, CodeStaleMark, "1.1") == nil {
		t.Fatal("очікувався STALE_MARK")
	}
}

func TestEvidenceAndFacts(t *testing.T) {
	p, fw := setup(t)
	p.Case.Evidence = []project.Evidence{
		{ID: "e1", Kind: "FILE", Title: "Наказ", ValidUntil: "2026-11-30"},
		{ID: "e2", Kind: "FILE", Title: "Договір", ValidUntil: "2027-01-10"},
		{ID: "e3", Kind: "URL", Title: "Сайт"},
		{ID: "e4", Kind: "FILE", Title: "Старий, ніде не вжито", ValidUntil: "2020-01-01"},
	}
	p.Case.Links = []project.Link{{Answer: "1.1", Evidence: "e1"}, {Answer: "1.2", Evidence: "e2"}, {Answer: "1.2", Evidence: "e3"}}
	p.Case.Facts = []project.Fact{
		{ID: "f1", Answer: "1.1", Evidence: "e1", Claim: "А", Verdict: project.VerdictContradicts},
		{ID: "f2", Answer: "1.1", Evidence: "e1", Claim: "Б", Verdict: project.VerdictContradicts, Verified: true},
		{ID: "f3", Answer: "1.2", Evidence: "e2", Claim: "В", Verdict: project.VerdictNotFound},
		{ID: "f4", Answer: "1.2", Evidence: "e2", Claim: "Г", Verdict: project.VerdictPartial},
		{ID: "f5", Answer: "1.2", Evidence: "e2", Claim: "Д"},
		{ID: "f6", Answer: "1.2", Evidence: "e2", Claim: "Е", Verdict: project.VerdictSupports},
		{ID: "f7", Answer: "1.2", Evidence: "e2", Claim: "Ж", Verified: true},
	}
	r := Check(p, fw, now)
	if i := has(r, CodeEvExpired, ""); i == nil || i.Ref != "e1" || i.Severity != Blocker {
		t.Errorf("EVIDENCE_EXPIRED використаний: %+v", i)
	}
	var e4 *Issue
	for k := range r.Issues {
		if r.Issues[k].Ref == "e4" && r.Issues[k].Code == CodeEvExpired {
			e4 = &r.Issues[k]
		}
	}
	if e4 == nil || e4.Severity != Warning {
		t.Errorf("прострочений невикористаний має бути попередженням: %+v", e4)
	}
	if i := has(r, CodeEvExpiring, ""); i == nil || i.Ref != "e2" {
		t.Errorf("EVIDENCE_EXPIRING: %+v", i)
	}
	if i := has(r, CodeEvUnlinked, ""); i == nil || i.Ref != "e4" {
		// e3 прив'язано, e4 — ні
		t.Errorf("EVIDENCE_UNLINKED: %+v", i)
	}
	sev := map[string]string{}
	for _, i := range r.Issues {
		if strings.HasPrefix(i.Code, "FACT_") {
			sev[i.Ref] = i.Severity
		}
	}
	want := map[string]string{"f1": Blocker, "f2": Info, "f3": Warning, "f4": Warning, "f5": Info}
	for k, v := range want {
		if sev[k] != v {
			t.Errorf("факт %s: %q, очікувалось %q", k, sev[k], v)
		}
	}
	if _, ok := sev["f6"]; ok {
		t.Error("підтверджений факт не має давати знахідок")
	}
	if _, ok := sev["f7"]; ok {
		t.Error("перевірений людиною факт не має давати знахідок")
	}
}

func TestRemarks(t *testing.T) {
	p, fw := setup(t)
	p.Case.Remarks = []project.Remark{
		{ID: "a", Source: "ger", Criterion: 2, Sub: "2.4", Status: project.StatusOpen, Due: "2026-11-01", Text: "Матриця ПРН не збігається з РПНД"},
		{ID: "b", Source: "eg", Criterion: 1, Status: project.StatusProgress, Due: "2027-03-01", Owner: "Іваненко", Text: "x"},
		{ID: "c", Source: "own", Criterion: 3, Status: project.StatusOpen, Text: "без відповідального"},
		{ID: "d", Source: "eg", Criterion: 4, Status: project.StatusDone, Text: "усунуто без опису"},
		{ID: "e", Source: "eg", Criterion: 4, Status: project.StatusDone, Action: "Оновили", Text: "ок"},
		{ID: "f", Source: "eg", Criterion: 4, Status: project.StatusDismissed, Text: "ні"},
	}
	r := Check(p, fw, now)
	got := map[string]string{}
	for _, i := range r.Issues {
		if strings.HasPrefix(i.Code, "REMARK_") {
			got[i.Ref] = i.Code
		}
	}
	want := map[string]string{"a": CodeRemarkLate, "b": CodeRemarkOpen, "c": CodeRemarkOpen, "d": CodeRemarkNoProof}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("зауваження %s: %q, очікувалось %q", k, got[k], v)
		}
	}
	if _, ok := got["e"]; ok {
		t.Error("e — без знахідок")
	}
	if _, ok := got["f"]; ok {
		t.Error("f — без знахідок")
	}
}

func TestAllGoodCanSubmit(t *testing.T) {
	p, fw := setup(t)
	for _, n := range fw.Fields("B") {
		txt := strings.Repeat("Змістовний текст відповіді. ", 6)
		switch n.FieldType {
		case "NUMERIC":
			txt = "12"
		case "URL":
			txt = "https://example.com/x"
		default:
			txt = txt + n.Code // щоб не було дублів
		}
		if err := p.SetText(fw, n.Code, txt, now); err != nil {
			t.Fatal(err)
		}
		if err := p.SetReady(fw, n.Code, true, now); err != nil {
			t.Fatal(err)
		}
	}
	r := Check(p, fw, now)
	if !r.CanSubmit || r.Blockers != 0 || r.Warnings != 0 || r.Percent != 100 {
		t.Fatalf("%+v", r)
	}
}
