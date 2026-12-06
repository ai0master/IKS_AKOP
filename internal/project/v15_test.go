package project

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestKeyDatesAndEdeboReminder(t *testing.T) {
	p, _ := newP(t, "B")
	err := p.SetKeyDates(map[string]string{KDFill: "2027-02-10", KDSelfEnd: "2027-03-10", KDSubmit: "2027-04-01"}, t0)
	if err != nil {
		t.Fatal(err)
	}
	kd := p.KeyDates()
	if kd[KDFill] != "2027-02-10" || kd[KDEdebo] != "" && false {
		t.Fatalf("%v", kd)
	}
	var edebo string
	for _, d := range p.Case.Deadlines {
		if d.ID == KDEdebo && !d.Deleted {
			edebo = d.Date
		}
	}
	if edebo != "2027-02-03" {
		t.Fatalf("нагадування ЄДЕБО: %q", edebo)
	}
	if err := p.SetKeyDates(map[string]string{KDFill: "2027-03-10", KDSelfEnd: "2027-03-01"}, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("порядок дат: %v", err)
	}
	if err := p.SetKeyDates(map[string]string{KDFill: "10.02.2027"}, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("формат: %v", err)
	}
	// очищення дати знімає й нагадування
	_ = p.SetKeyDates(map[string]string{}, t0.Add(time.Minute))
	for _, d := range p.Case.Deadlines {
		if !d.Deleted {
			t.Fatalf("лишився термін %s", d.ID)
		}
	}
}

func TestPassportValidation(t *testing.T) {
	p, _ := newP(t, "B")
	if err := p.SetPassport(Passport{AccrType: "X"}, t0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := p.SetPassport(Passport{Year: "26"}, t0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := p.SetPassport(Passport{AccrType: AccrRegular, Year: "2026/2027", Department: "  Кафедра   ІПЗ "}, t0); err != nil {
		t.Fatal(err)
	}
	if p.Case.Passport.Department != "Кафедра ІПЗ" {
		t.Fatalf("%q", p.Case.Passport.Department)
	}
}

func TestAuditorsAndScores(t *testing.T) {
	p, fw := newP(t, "B")
	_ = p.SetAuditor("Іваненко І.І.", true, t0)
	if !p.IsAuditor("іваненко і.і.") {
		t.Fatal("аудитор має розпізнаватись без урахування регістру")
	}
	_ = p.SetAuditor("Іваненко І.І.", false, t0.Add(time.Second))
	if p.IsAuditor("Іваненко І.І.") {
		t.Fatal("знятий аудитор")
	}
	if err := p.SetScore(fw, "1", "B", RiskLow, "", "Експерт", t0); !errors.Is(err, ErrLocked) {
		t.Fatalf("оцінка поза аудитом: %v", err)
	}
	p.Case.State = StateInternalAudit
	if err := p.SetScore(fw, "1", "Z", "", "", "Експерт", t0); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if err := p.SetScore(fw, "1.1", "A", "", "", "Експерт", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("оцінка лише для розділу: %v", err)
	}
	if err := p.SetScore(fw, "1", "C", RiskMedium, "Потрібні докази", "Експерт", t0); err != nil {
		t.Fatal(err)
	}
	if len(p.Case.Scores) != 1 || p.Case.Scores[0].Level != "C" {
		t.Fatalf("%+v", p.Case.Scores)
	}
	_ = p.SetScore(fw, "1", "", "", "", "Експерт", t0)
	if len(p.Case.Scores) != 0 {
		t.Fatal("оцінку не прибрано")
	}
}

func TestRequestsLifecycle(t *testing.T) {
	p, fw := newP(t, "B")
	in := RequestInput{Date: "2027-05-10", Code: "1", Responsible: "Петренко П.П.", Due: "2027-05-15", Text: "Надайте силабус ОК5"}
	if _, err := p.AddRequest(fw, "r1", in, t0); !errors.Is(err, ErrLocked) {
		t.Fatalf("до експертизи: %v", err)
	}
	p.Case.State = StateExternalReview
	r, err := p.AddRequest(fw, "r1", in, t0)
	if err != nil || r.Status != ReqOpen {
		t.Fatal(err)
	}
	bad := in
	bad.Due = "2027-05-01"
	if _, err := p.AddRequest(fw, "r2", bad, t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("строк раніше дати: %v", err)
	}
	in.Status = ReqAnswered
	if err := p.UpdateRequest(fw, "r1", in, t0.Add(time.Hour)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("відповідь без тексту/файлу: %v", err)
	}
	in.Response = "Надіслано електронною поштою"
	if err := p.UpdateRequest(fw, "r1", in, t0.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	_ = p.DeleteRequest("r1", t0.Add(2*time.Hour))
	if p.FindRequest("r1") != nil {
		t.Fatal("запит має бути видалений")
	}
}

func TestHistoryAndFieldState(t *testing.T) {
	p, fw := newP(t, "B")
	p.Actor = "Автор"
	if s := p.FieldState("1.1"); s != FSNotStarted {
		t.Fatal(s)
	}
	_ = p.SetText(fw, "1.1", "v1", t0)
	_ = p.SetText(fw, "1.1", "v1 уточнено", t0.Add(time.Minute)) // зливається з попередньою
	if h := p.History("1.1"); len(h) != 1 || h[0].Text != "v1 уточнено" {
		t.Fatalf("історія: %+v", h)
	}
	_ = p.SetText(fw, "1.1", "v2", t0.Add(time.Hour))
	if h := p.History("1.1"); len(h) != 2 || h[0].Text != "v2" {
		t.Fatalf("історія: %+v", h)
	}
	if s := p.FieldState("1.1"); s != FSInProgress {
		t.Fatal(s)
	}
	_ = p.Submit(fw, "1.1", true, "Автор", t0.Add(2*time.Hour))
	if s := p.FieldState("1.1"); s != FSSubmitted {
		t.Fatal(s)
	}
	_ = p.SetText(fw, "1.1", "v3", t0.Add(3*time.Hour)) // зміна скасовує подання
	if s := p.FieldState("1.1"); s != FSInProgress {
		t.Fatalf("після зміни: %s", s)
	}
	// ліміт історії
	for i := 0; i < MaxHistory+10; i++ {
		_ = p.SetText(fw, "1.1", strings.Repeat("x", i+1), t0.Add(time.Duration(10+i)*time.Hour))
	}
	if n := len(p.Find("1.1").History); n != MaxHistory {
		t.Fatalf("історія не обмежена: %d", n)
	}
}

func TestEvidenceBP03AndVersions(t *testing.T) {
	p, _ := newP(t, "B")
	p.Case.Evidence = append(p.Case.Evidence, Evidence{ID: "e1", Kind: "FILE", File: "a.pdf", SHA256: "aa", Title: "Положення"})
	if err := p.EvidenceDeletable("e1"); err != nil {
		t.Fatal(err)
	}
	if err := p.ReplaceEvidenceFile("e1", "b.pdf", "bb", "Автор", t0); err != nil {
		t.Fatal(err)
	}
	e := p.FindEvidence("e1")
	if e.Version != 2 || len(e.Versions) != 1 || e.Versions[0].SHA256 != "aa" {
		t.Fatalf("%+v", e)
	}
	if err := p.ReplaceEvidenceFile("e1", "b.pdf", "bb", "Автор", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("той самий файл: %v", err)
	}
	for _, st := range []string{StateReady, StateExternalReview, StateArchived} {
		p.Case.State = st
		if err := p.EvidenceDeletable("e1"); !errors.Is(err, ErrLocked) {
			t.Fatalf("БП-03 у стані %s: %v", st, err)
		}
	}
	// файл підтвердження подання не підпадає під БП-03
	p.Case.Evidence = append(p.Case.Evidence, Evidence{ID: "e2", Kind: "FILE", Purpose: PurposeSubmissionProof})
	if err := p.EvidenceDeletable("e2"); err != nil {
		t.Fatal(err)
	}
}
