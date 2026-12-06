package guide

import (
	"strings"
	"testing"

	"akop/internal/framework"
)

// Кожне поле довідника форми має орієнтири, а дані цілісні.
func TestEveryFieldHasGuidance(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatal(err)
	}
	fw, err := framework.Load2024()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range fw.Nodes {
		if n.Kind != framework.KindField {
			continue
		}
		e := For(n.Code)
		if e == nil || len(e.Subs) == 0 {
			t.Errorf("для поля %s немає орієнтирів", n.Code)
			continue
		}
		for _, s := range e.Subs {
			if s.Requirement == "" || len(s.Write) == 0 {
				t.Errorf("підкритерій %s порожній", s.ID)
			}
			for _, d := range s.Drawbacks {
				if !strings.HasPrefix(d.Code, s.ID+".") && s.ID != "11" {
					t.Errorf("недолік %s не належить підкритерію %s", d.Code, s.ID)
				}
			}
		}
	}
}

func TestBlock(t *testing.T) {
	e := For("5.6")
	if e == nil {
		t.Fatal("немає орієнтирів 5.6")
	}
	b := e.Block(true)
	for _, want := range []string{"5.3.1", "5.3.2", "конфлікт", "Загальні принципи"} {
		if !strings.Contains(b, want) {
			t.Errorf("у блоці немає %q", want)
		}
	}
	if strings.Contains(e.Block(false), "5.3.1") {
		t.Error("без недоліків блок не має містити коди")
	}
	if !strings.Contains(For("11.2").Block(false), "SMART") {
		t.Error("для розділу 11 мають бути принципи SMART")
	}
	if len(e.DrawbackCodes()) != 2 {
		t.Errorf("коди недоліків: %v", e.DrawbackCodes())
	}
	if For("99.9") != nil {
		t.Error("для невідомого поля орієнтирів бути не має")
	}
}
