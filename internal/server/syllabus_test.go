package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"akop/internal/project"
)

func genText(prefix string, n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "%s%d ", prefix, i)
	}
	return sb.String()
}

func (e *env) addSource(name, text string) string {
	e.t.Helper()
	var r struct {
		Doc struct{ ID string }
	}
	if c := e.json("POST", "/api/sources/text", map[string]string{"name": name, "kind": "txt", "text": text}, &r); c != 200 {
		e.t.Fatalf("source %s: %d", name, c)
	}
	return r.Doc.ID
}

func TestSyllabusRulesDuplicatesAndComments(t *testing.T) {
	const quote = "оцінювання проводиться виключно усно"
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		content := `{"summary":"Курс про бази даних.","findings":[` +
			`{"criterion":5,"severity":"MINOR","kind":"INCOMPLETE","text":"Оцінювання лише усне.","quote":"` + quote + `"},` +
			`{"criterion":7,"severity":"INFO","kind":"OUTDATED","text":"Вигадана проблема.","quote":"цього рядка немає в тексті"}]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
	}))
	defer llmSrv.Close()

	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL + "/v1", "model": "m"}, nil)

	common := genText("слово", 300)
	d1 := e.addSource("ОК1.txt", "Робоча програма. 4 кредити ЄКТС. "+common+" Контроль: "+quote+".")
	d2 := e.addSource("ОК2.txt", "Робоча програма. 4 кредити ЄКТС. "+common+" Інший кінець.")
	d3 := e.addSource("ОК3.txt", "Робоча програма. "+genText("унікальне", 300))
	_ = e.st.Update(func(p *project.Project, now time.Time) error {
		p.Case.Matrix.Components = []project.Component{
			{Code: "ОК1", Name: "Бази даних", Credits: 5, DocID: d1},
			{Code: "ОК2", Name: "Алгоритми", Credits: 4, DocID: d2},
			{Code: "ОК3", Name: "Мережі", DocID: d3},
		}
		return nil
	})
	if c := e.json("POST", "/api/syllabus/analyze", map[string]any{"all": true}, nil); c != 200 {
		t.Fatal(c)
	}
	syl := map[string]project.Syllabus{}
	for _, x := range e.view().Project.Case.Syllabi {
		syl[x.Key] = x
	}
	if len(syl) != 3 {
		t.Fatalf("%d аналізів", len(syl))
	}
	has := func(key, src, sub string) bool {
		for _, f := range syl[key].Findings {
			if f.Source == src && strings.Contains(f.Text, sub) {
				return true
			}
		}
		return false
	}
	if !has("ОК1", "RULE", "матриці ОП — 5") { // ЄКТС 4 у тексті, 5 у матриці
		t.Errorf("розбіжність кредитів: %+v", syl["ОК1"].Findings)
	}
	if !has("ОК1", "DUP", "ОК2") || !has("ОК2", "DUP", "ОК1") || has("ОК3", "DUP", "") {
		t.Errorf("схожість: %+v", syl)
	}
	if !has("ОК3", "RULE", "кредитах ЄКТС") {
		t.Errorf("немає ЄКТС: %+v", syl["ОК3"].Findings)
	}

	// AI: цитату, якої немає в тексті, знахідка лишається, але неперевірена
	if c := e.json("POST", "/api/syllabus/analyze", map[string]any{"key": "ОК1", "ai": true}, nil); c != 200 {
		t.Fatal(c)
	}
	var ai []project.SyllabusFinding
	var ok1 project.Syllabus
	for _, x := range e.view().Project.Case.Syllabi {
		if x.Key == "ОК1" {
			ok1 = x
		}
	}
	for _, f := range ok1.Findings {
		if f.Source == "AI" {
			ai = append(ai, f)
		}
	}
	if len(ai) != 2 || !ai[0].Verified || ai[0].Quote == "" || ai[1].Verified || ai[1].Quote != "" || ok1.Summary == "" {
		t.Fatalf("AI: %+v", ok1)
	}
	// зауваження — лише за рішенням людини
	if n := len(e.view().Project.Case.Comments); n != 0 {
		t.Fatalf("зауваження створено без запиту: %d", n)
	}
	idx := -1
	for i, f := range ok1.Findings {
		if f.Source == "AI" && f.Verified {
			idx = i
		}
	}
	var res struct{ Created int }
	if c := e.json("POST", "/api/syllabus/comments", map[string]any{"key": "ОК1", "indexes": []int{idx}}, &res); c != 200 || res.Created != 1 {
		t.Fatalf("%d %+v", c, res)
	}
	cm := e.view().Project.Case.Comments
	if len(cm) != 1 || cm[0].Kind != "INCOMPLETE" || !strings.Contains(cm[0].Text, "Фрагмент") || e.s.St.FW.Section(cm[0].Code) != "5" {
		t.Fatalf("%+v", cm)
	}
	// повторно не дублюється
	e.json("POST", "/api/syllabus/comments", map[string]any{"key": "ОК1", "indexes": []int{idx}}, &res)
	if res.Created != 0 || len(e.view().Project.Case.Comments) != 1 {
		t.Fatal("зауваження продубльовано")
	}
	// повторний аналіз зберігає позначку про створене зауваження
	e.json("POST", "/api/syllabus/analyze", map[string]any{"key": "ОК1", "ai": true}, nil)
	for _, x := range e.view().Project.Case.Syllabi {
		if x.Key == "ОК1" {
			n := 0
			for _, f := range x.Findings {
				if f.Comment != "" {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("позначку зауваження втрачено: %+v", x.Findings)
			}
		}
	}
	e.asRole(project.RoleExecutor, "Виконавець")
	if c := e.json("POST", "/api/syllabus/analyze", map[string]any{"all": true}, nil); c != 403 {
		t.Fatalf("виконавець: %d", c)
	}
}

func TestSyllabusNeedsLinkedFiles(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	if c := e.json("POST", "/api/syllabus/analyze", map[string]any{"all": true}, nil); c != 422 {
		t.Fatalf("без прив'язаних РПНД: %d", c)
	}
	if c := e.json("POST", "/api/syllabus/analyze", map[string]any{"key": "x", "ai": true}, nil); c != 422 && c != 502 {
		t.Fatalf("%d", c)
	}
}
