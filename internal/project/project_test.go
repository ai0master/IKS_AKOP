package project

import (
	"errors"
	"strings"
	"testing"
	"time"

	"akop/internal/framework"
)

var t0 = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func newP(t *testing.T, level string) (*Project, *framework.Framework) {
	t.Helper()
	fw, err := framework.Load2024()
	if err != nil {
		t.Fatal(err)
	}
	return New("p1", Program{EdboID: "1", Name: "ІПЗ", Level: level}, fw, t0), fw
}

func TestFrameworkShape(t *testing.T) {
	fw, _ := framework.Load2024()
	if n := len(fw.Fields("B")); n != 74 {
		t.Fatalf("поля для B: %d, очікувалось 74", n)
	}
	if n := len(fw.Fields("PhD")); n != 82 {
		t.Fatalf("поля для PhD: %d, очікувалось 82", n)
	}
}

func TestSetTextResetsReadyAndMark(t *testing.T) {
	p, fw := newP(t, "B")
	if err := p.SetText(fw, "1.1", "Текст відповіді", t0); err != nil {
		t.Fatal(err)
	}
	if err := p.SetReady(fw, "1.1", true, t0); err != nil {
		t.Fatal(err)
	}
	if err := p.SetMark(fw, "1.1", true, t0); err != nil {
		t.Fatal(err)
	}
	n, _ := fw.Node("1.1")
	if st := p.StatusOf(*n); !st.Ready || !st.Transfer {
		t.Fatalf("очікувалось ready+transfer: %+v", st)
	}
	_ = p.SetText(fw, "1.1", "Інший текст", t0)
	if st := p.StatusOf(*n); st.Ready || st.Transfer {
		t.Fatalf("після зміни тексту статуси мали скинутись: %+v", st)
	}
	if p.Find("1.1").Version != 3 { // текст, ready, текст
		t.Fatalf("version=%d", p.Find("1.1").Version)
	}
}

func TestLimitAndValidation(t *testing.T) {
	p, fw := newP(t, "B")
	long := strings.Repeat("я", 1501) // кирилиця: рахуємо символи, не байти
	if err := p.SetText(fw, "1.1", long, t0); err != nil {
		t.Fatal(err)
	}
	if err := p.SetReady(fw, "1.1", true, t0); !errors.Is(err, ErrOverLimit) {
		t.Fatalf("очікувалось ErrOverLimit, отримано %v", err)
	}
	if err := p.SetText(fw, "2.1", "abc", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("число: %v", err)
	}
	if err := p.SetText(fw, "2.1", "240", t0); err != nil {
		t.Fatal(err)
	}
	if err := p.SetText(fw, "3.1", "example.com", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("url: %v", err)
	}
	if err := p.SetText(fw, "3.1", "https://example.edu.ua/rules", t0); err != nil {
		t.Fatal(err)
	}
	if err := p.SetReady(fw, "1.2", true, t0); !errors.Is(err, ErrEmpty) {
		t.Fatalf("порожнє: %v", err)
	}
}

func TestPhDOnlyField(t *testing.T) {
	p, fw := newP(t, "B")
	if err := p.SetText(fw, "10.1", "x", t0); !errors.Is(err, ErrUnknownField) {
		t.Fatalf("10.1 для B: %v", err)
	}
	p2, fw := newP(t, "PhD")
	if err := p2.SetText(fw, "10.1", "x", t0); err != nil {
		t.Fatal(err)
	}
}

func TestBP09AndBP05(t *testing.T) {
	p, fw := newP(t, "B")
	for _, s := range []string{StateSelfAssessment, StateInternalAudit, StateApprovalPending, StateReady} {
		if err := p.SetState(s, t0); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	if err := p.SetState(StateExternalReview, t0); !errors.Is(err, ErrNoSubmission) {
		t.Fatalf("БП-05: %v", err)
	}
	if err := p.RecordSubmission(fw, "№123", t0); !errors.Is(err, ErrNotTransfer) {
		t.Fatalf("БП-09: %v", err)
	}
	for _, n := range fw.Fields("B") {
		txt := "текст " + n.Code
		switch n.FieldType {
		case "NUMERIC":
			txt = "60"
		case "URL":
			txt = "https://example.edu.ua/" + n.Code
		}
		if err := p.SetText(fw, n.Code, txt, t0); err != nil {
			t.Fatal(n.Code, err)
		}
		if err := p.SetMark(fw, n.Code, true, t0); err != nil {
			t.Fatal(n.Code, err)
		}
	}
	if d, tot, ok := p.AllTransferred(fw); !ok || d != 74 || tot != 74 {
		t.Fatalf("%d/%d %v", d, tot, ok)
	}
	if err := p.RecordSubmission(fw, "", t0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("порожнє підтвердження: %v", err)
	}
	if err := p.RecordSubmission(fw, "№123", t0); err != nil {
		t.Fatal(err)
	}
	if p.Case.State != StateExternalReview {
		t.Fatalf("фіксація подання має перевести у зовнішню експертизу: %s", p.Case.State)
	}
	// зміна тексту після подання скидає перенесення
	_ = p.SetText(fw, "1.1", "правка", t0)
	if _, _, ok := p.AllTransferred(fw); ok {
		t.Fatal("після правки тексту перенесення має бути неповним")
	}
}

func TestTransitionRejected(t *testing.T) {
	p, _ := newP(t, "B")
	if err := p.SetState(StateReady, t0); !errors.Is(err, ErrTransition) {
		t.Fatalf("%v", err)
	}
}
