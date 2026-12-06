package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"akop/internal/project"
)

const testGER = `ЕКСПЕРТНИЙ ВИСНОВОК
галузевої експертної ради щодо можливості акредитації освітньої програми
03.02.2023 р. Справа № 1/АС-22
ID освітньої програми в ЄДЕБО 77
Назва ОП Тест
Галузь знань 12 ІТ
РЕКОМЕНДУЄ
ухвалити рішення про умовну (відкладену) акредитацію.
За – 14, Проти – 0
2. Обґрунтування ГЕР
[с. 3]
Критерій 1. Проектування та цілі освітньої програми
Рівень відповідності (експертна група)
Рівень B
Рівень відповідності (ГЕР)
Рівень E
Обґрунтування ГЕР
1.2 Цілі освітньої програми та програмні результати навчання визначаються з урахуванням позицій та потреб заінтересованих сторін
Вибіркові ОК включені до матриць.
3. Рекомендації з подальшого удосконалення освітньої програми
Критерій 1. Проектування та цілі освітньої програми
1. Провести аналіз програм. 2. Залучати випускників.
4. Додатки
`

func TestExpertAndRemarks(t *testing.T) {
	e := newEnv(t)
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B", "edboId": "21227"}, nil)
	e.asRole(project.RoleQuality, "")

	if c := e.json("POST", "/api/expert/import", map[string]string{"name": "x.pdf", "text": "щось не те"}, nil); c != 422 {
		t.Fatalf("невідомий документ: %d", c)
	}
	var out struct {
		Summary struct {
			Kind     string `json:"kind"`
			Added    int    `json:"added"`
			Existing int    `json:"existing"`
			Warning  string `json:"warning"`
		} `json:"summary"`
		View projectView `json:"view"`
	}
	if c := e.json("POST", "/api/expert/import", map[string]string{"name": "ГЕР.pdf", "text": testGER}, &out); c != 200 {
		t.Fatalf("імпорт: %d", c)
	}
	if out.Summary.Kind != "ger" || out.Summary.Added != 3 || out.Summary.Existing != 0 || !strings.Contains(out.Summary.Warning, "77") {
		t.Fatalf("%+v", out.Summary)
	}
	cs := out.View.Project.Case
	if len(cs.Remarks) != 3 || cs.Expert.GERDecision != "умовну (відкладену) акредитацію" || len(cs.Expert.Levels) != 1 || cs.Expert.Levels[0].GER != "E" {
		t.Fatalf("%+v", cs.Expert)
	}
	// повторний імпорт не дублює, а правки зберігаються
	rid := cs.Remarks[0].ID
	e.json("PUT", "/api/remarks/"+rid, map[string]any{"status": "done", "owner": "Іваненко", "due": "2026-12-31", "action": "Оновлено матрицю"}, &out.View)
	if c := e.json("POST", "/api/expert/import", map[string]string{"name": "ГЕР.pdf", "text": testGER}, &out); c != 200 || out.Summary.Added != 0 || out.Summary.Existing != 3 {
		t.Fatalf("повтор: %d %+v", c, out.Summary)
	}
	m := out.View.Project.Case.Remarks[0]
	if m.Status != "done" || m.Owner != "Іваненко" || m.Due != "2026-12-31" || m.Action == "" {
		t.Fatalf("%+v", m)
	}

	// валідація
	for _, body := range []map[string]any{
		{"status": "бозна-що"}, {"due": "31.12.2026"}, {"due": "2026-13-45"}, {"text": "правка"}, {"factIds": []string{"нема"}}, {"owner": strings.Repeat("я", 201)},
	} {
		if c := e.json("PUT", "/api/remarks/"+rid, body, nil); c != 422 {
			t.Fatalf("%v: %d", body, c)
		}
	}
	if c := e.json("PUT", "/api/remarks/нема", map[string]any{"status": "open"}, nil); c != 422 {
		t.Fatalf("невідоме: %d", c)
	}

	// власне зауваження
	if c := e.json("POST", "/api/remarks", map[string]any{"criterion": 11, "text": "x"}, nil); c != 422 {
		t.Fatalf("критерій 11: %d", c)
	}
	if c := e.json("POST", "/api/remarks", map[string]any{"criterion": 2, "sub": "3.1", "text": "x"}, nil); c != 422 {
		t.Fatalf("чужий підкритерій: %d", c)
	}
	if c := e.json("POST", "/api/remarks", map[string]any{"criterion": 2, "sub": "2.4", "text": "Додати вибіркові ОК"}, &out.View); c != 200 || len(out.View.Project.Case.Remarks) != 4 {
		t.Fatalf("own: %d", c)
	}
	own := out.View.Project.Case.Remarks[3]
	if own.Source != "own" || e.json("PUT", "/api/remarks/"+own.ID, map[string]any{"text": "Змінено"}, &out.View) != 200 || out.View.Project.Case.Remarks[3].Text != "Змінено" {
		t.Fatalf("own edit: %+v", own)
	}

	// картка факту → прив'язка до зауваження; видалення факту прибирає посилання
	_, pv := e.addEvidence("Наказ.docx", docxBytes("Наказ про зміни"), "1.3.2")
	evID := pv.Project.Case.Evidence[0].ID
	e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": evID, "claim": "Наказ затверджує нову матрицю"}, &pv)
	fid := pv.Project.Case.Facts[0].ID
	if c := e.json("PUT", "/api/remarks/"+rid, map[string]any{"factIds": []string{fid, fid}}, &pv); c != 200 || len(pv.Project.Case.Remarks[0].FactIDs) != 1 {
		t.Fatalf("факти: %d %+v", c, pv.Project.Case.Remarks[0])
	}
	e.json("DELETE", "/api/facts/"+fid, nil, &pv)
	if len(pv.Project.Case.Remarks[0].FactIDs) != 0 {
		t.Fatalf("посилання на видалений факт лишилось: %+v", pv.Project.Case.Remarks[0])
	}

	// звіт .docx
	e.json("POST", "/api/facts", map[string]any{"code": "1.3.2", "evidence": evID, "claim": "Наказ затверджує нову матрицю", "locator": "п. 2"}, &pv)
	e.json("PUT", "/api/remarks/"+rid, map[string]any{"factIds": []string{pv.Project.Case.Facts[0].ID}}, &pv)
	c, body := e.do("GET", "/api/remarks/report", nil, nil)
	if c != 200 {
		t.Fatalf("report: %d", c)
	}
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		t.Fatal(err)
	}
	var doc string
	for _, f := range zr.File {
		if f.Name == "word/document.xml" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			doc = string(b)
			if err := json.Unmarshal([]byte("{}"), &struct{}{}); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, want := range []string{"Звіт про усунення зауважень експертів", "умовну (відкладену) акредитацію", "Усунуто", "Іваненко", "31.12.2026", "Оновлено матрицю", "Наказ затверджує нову матрицю", "п. 2", "Критерій 1 (ЕГ: B, ГЕР: E)", "Змінено"} {
		if !strings.Contains(doc, want) {
			t.Fatalf("у звіті немає %q", want)
		}
	}

	// видалення
	if c := e.json("DELETE", "/api/remarks/"+own.ID, nil, &pv); c != 200 || len(pv.Project.Case.Remarks) != 3 {
		t.Fatalf("delete: %d", c)
	}
}

func TestReadinessEndpoint(t *testing.T) {
	e := newEnv(t)
	if c := e.json("GET", "/api/readiness", nil, nil); c != 409 {
		t.Fatalf("без проєкту: %d", c)
	}
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B", "edboId": "1"}, nil)
	var rep struct {
		Blockers  int  `json:"blockers"`
		Fields    int  `json:"fields"`
		CanSubmit bool `json:"canSubmit"`
		Issues    []struct {
			Code string `json:"code"`
		} `json:"issues"`
	}
	if c := e.json("GET", "/api/readiness", nil, &rep); c != 200 {
		t.Fatalf("код %d", c)
	}
	if rep.Fields != 74 || rep.Blockers != 74 || rep.CanSubmit || len(rep.Issues) == 0 || rep.Issues[0].Code != "EMPTY" {
		t.Fatalf("%+v", rep)
	}
}
