package diff

import (
	"strings"
	"testing"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
)

func join(segs []Seg, op string) string {
	var out []string
	for _, s := range segs {
		if s.Op == op {
			out = append(out, s.Text)
		}
	}
	return strings.Join(out, "|")
}

// відновлення вихідних текстів із сегментів: old = Eq+Del, new = Eq+Add
func rebuild(segs []Seg) (old, nw string) {
	for _, s := range segs {
		if s.Op != Add {
			old += s.Text
		}
		if s.Op != Del {
			nw += s.Text
		}
	}
	return
}

func TestWords(t *testing.T) {
	a := "Програма має три спеціалізації та одну спеціальність"
	b := "Програма має одну спеціалізацію та одну спеціальність, акредитовану"
	segs := Words(a, b)
	o, n := rebuild(segs)
	if o != a || n != b {
		t.Fatalf("відновлення не збіглося:\n%q\n%q\n%+v", o, n, segs)
	}
	if !strings.Contains(join(segs, Del), "три") || !strings.Contains(join(segs, Add), "акредитовану") {
		t.Fatalf("%+v", segs)
	}
	ad, rm := Stat(segs)
	if ad == 0 || rm == 0 {
		t.Fatalf("stat %d %d", ad, rm)
	}
}

func TestWordsEdges(t *testing.T) {
	if Words("", "") != nil {
		t.Fatal("порожні")
	}
	if s := Words("", "новий"); len(s) != 1 || s[0].Op != Add {
		t.Fatalf("%+v", s)
	}
	if s := Words("старий", ""); len(s) != 1 || s[0].Op != Del {
		t.Fatalf("%+v", s)
	}
	if s := Words("той самий", "той самий"); len(s) != 1 || s[0].Op != Eq {
		t.Fatalf("%+v", s)
	}
	// дуже різні великі тексти не повинні вішати й мають відновлюватися
	var x, y strings.Builder
	for i := 0; i < 3000; i++ {
		x.WriteString("а" + string(rune('a'+i%20)) + " ")
		y.WriteString("б" + string(rune('a'+(i*7)%20)) + " ")
	}
	segs := Words(x.String(), y.String())
	o, n := rebuild(segs)
	if o != x.String() || n != y.String() {
		t.Fatal("великі тексти: відновлення")
	}
}

func TestProjects(t *testing.T) {
	fw, _ := framework.Load2024()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	old := project.New("p", project.Program{Name: "КН", Level: "B"}, fw, t0)
	_ = old.SetText(fw, "1.1", "Старий текст про стандарт", t0)
	_ = old.SetText(fw, "1.2", "Текст без змін", t0)
	_ = old.SetText(fw, "1.4", "Буде видалено", t0)
	old.Case.Evidence = []project.Evidence{{ID: "e1", Title: "Старий доказ"}}
	old.Case.Remarks = []project.Remark{{ID: "r1", Criterion: 2, Sub: "2.4", Status: "open", Text: "Матриця"}}
	old.Case.Facts = []project.Fact{{ID: "f1", Answer: "1.1", Evidence: "e1", Claim: "А"}}

	cur := &project.Project{Program: old.Program, Case: old.Case}
	cur.Case.Answers = append([]project.Answer(nil), old.Case.Answers...)
	cur.Case.Evidence = []project.Evidence{{ID: "e2", Title: "Новий доказ"}}
	cur.Case.Remarks = []project.Remark{{ID: "r1", Criterion: 2, Sub: "2.4", Status: "done", Text: "Матриця"}, {ID: "r2", Criterion: 3, Status: "open", Text: "Нове"}}
	cur.Case.Facts = []project.Fact{{ID: "f1", Answer: "1.1", Evidence: "e2", Claim: "А", Verified: true}}
	cur.Case.State = project.StateInternalAudit
	_ = cur.SetText(fw, "1.1", "Новий текст про стандарт та НРК", t0)
	_ = cur.SetText(fw, "1.3.1", "Зовсім нове поле", t0)
	_ = cur.SetText(fw, "1.4", "", t0)
	_ = cur.SetText(fw, "1.2", "Текст без змін", t0)

	s := Projects(old, cur, fw)
	kinds := map[string]string{}
	for _, f := range s.Fields {
		kinds[f.Code] = f.Kind
	}
	want := map[string]string{"1.1": "changed", "1.3.1": "added", "1.4": "removed"}
	if len(kinds) != 3 {
		t.Fatalf("%v", kinds)
	}
	for k, v := range want {
		if kinds[k] != v {
			t.Errorf("%s: %q", k, kinds[k])
		}
	}
	if s.Fields[0].Code != "1.1" || s.Fields[0].Added == 0 || s.Fields[0].Removed == 0 {
		t.Errorf("порядок/статистика: %+v", s.Fields[0])
	}
	if len(s.EvidenceAdded) != 1 || len(s.EvidenceRemoved) != 1 || len(s.FactsChanged) != 1 || len(s.FactsAdded) != 0 {
		t.Errorf("докази/факти: %+v", s)
	}
	if len(s.Remarks) != 2 {
		t.Fatalf("зауваження: %+v", s.Remarks)
	}
	if s.StateFrom != project.StateDraft || s.StateTo != project.StateInternalAudit {
		t.Errorf("стан: %q → %q", s.StateFrom, s.StateTo)
	}
	if s.Total != 3+1+1+1+2+1 {
		t.Errorf("total %d", s.Total)
	}
	same := Projects(old, old, fw)
	if same.Total != 0 {
		t.Errorf("однакові стани: %d", same.Total)
	}
}
