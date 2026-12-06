package matrix

import (
	"strings"
	"testing"

	"akop/internal/project"
)

const tsv = "№ з/п\tКомпонент ОП\tКредити ЄКТС\tПРН 1\tПРН 2\tПРН 3\tПРН 4\n" +
	"Обов'язкові компоненти\t\t\t\t\t\t\n" +
	"ОК 1\tФілософія\t3\t+\t\t\t\n" +
	"ОК 2\tБази даних\t5\t\t+\t+\t\n" +
	"ОК.3\tАлгоритми\t6\t+\t-\t\t+\n" +
	"Вибіркові компоненти\t\t\t\t\t\t\n" +
	"ВК 1\tМашинне навчання\t4\t\t\t+\t\n" +
	"Усього\t\t18\t\t\t\t\n"

func TestParseTSV(t *testing.T) {
	tb, err := TextTable(tsv)
	if err != nil {
		t.Fatal(err)
	}
	m, warns, ok := Parse(tb)
	if !ok || len(warns) != 0 {
		t.Fatalf("ok=%v warns=%v", ok, warns)
	}
	if strings.Join(m.Outcomes, ",") != "1,2,3,4" {
		t.Fatalf("ПРН: %v", m.Outcomes)
	}
	if len(m.Components) != 4 {
		t.Fatalf("компонентів %d: %+v", len(m.Components), m.Components)
	}
	want := []struct {
		code, name string
		cr         float64
		planned    string
		elective   bool
	}{
		{"ОК1", "Філософія", 3, "1", false},
		{"ОК2", "Бази даних", 5, "2,3", false},
		{"ОК3", "Алгоритми", 6, "1,4", false},
		{"ВК1", "Машинне навчання", 4, "3", true},
	}
	for i, w := range want {
		c := m.Components[i]
		if c.Code != w.code || c.Name != w.name || c.Credits != w.cr || strings.Join(c.Planned, ",") != w.planned || c.Elective != w.elective {
			t.Errorf("#%d: %+v", i, c)
		}
	}
}

func TestParseVariants(t *testing.T) {
	// CSV із крапкою з комою, ПРН просто числами, код і назва в одній клітинці
	csv := "Назва;1;2;3\n\"ОК 5. Операційні системи\";x;;1\nОК 6 Мережі;;+;\n"
	tb, err := TextTable(csv)
	if err != nil {
		t.Fatal(err)
	}
	m, _, ok := Parse(tb)
	if !ok || len(m.Components) != 2 {
		t.Fatalf("%v %+v", ok, m)
	}
	if m.Components[0].Code != "ОК5" || m.Components[0].Name != "Операційні системи" || strings.Join(m.Components[0].Planned, ",") != "1,3" {
		t.Errorf("%+v", m.Components[0])
	}
	if m.Components[1].Code != "ОК6" || m.Components[1].Name != "Мережі" {
		t.Errorf("%+v", m.Components[1])
	}
	// не матриця
	if _, _, ok := Parse(Table{{"а", "б"}, {"в", "г"}}); ok {
		t.Error("звичайна таблиця не повинна ставати матрицею")
	}
	if _, err := TextTable("один рядок"); err == nil {
		t.Error("очікувалась помилка")
	}
	// дублікат коду
	tb, _ = TextTable("Код\tНазва\tПРН 1\tПРН 2\tПРН 3\nОК1\tА\t+\t\t\nОК1\tБ\t\t+\t\n")
	m, w, _ := Parse(tb)
	if len(m.Components) != 1 || len(w) != 1 {
		t.Errorf("дубль: %+v %v", m.Components, w)
	}
}

func TestTransposeAndCandidates(t *testing.T) {
	// ПРН у рядках, компоненти в стовпцях
	tr := Table{
		{"ПРН", "ОК1", "ОК2", "ОК3"},
		{"ПРН 1", "+", "", "+"},
		{"ПРН 2", "", "+", ""},
		{"ПРН 3", "", "", "+"},
	}
	junk := Table{{"а", "б"}, {"в", "г"}}
	tb, _ := TextTable(tsv)
	cs := Candidates([]Table{junk, tr, tb})
	if len(cs) != 2 {
		t.Fatalf("кандидатів %d", len(cs))
	}
	if cs[0].Index != 2 || cs[0].Transposed {
		t.Errorf("найкращий має бути звичайна таблиця: %+v", cs[0])
	}
	if cs[1].Index != 1 || !cs[1].Transposed || cs[1].Components != 3 {
		t.Errorf("транспонована: %+v", cs[1])
	}
}

func TestExtractPRN(t *testing.T) {
	cases := map[string]string{
		"Результати: ПРН 1, ПРН 3 та ПРН 05.":   "1,3,5",
		"ПРН1, 2 і 7; Також (ПР 12)":            "1,2,7,12",
		"Програма, професійний 5 процес. Прн 9": "9",
		"нічого про результати":                 "",
	}
	for in, want := range cases {
		got := strings.Join(ExtractPRN(in), ",")
		if got != want {
			t.Errorf("%q: %q, очікувалось %q", in, got, want)
		}
	}
	if got := ExtractPRN("Слово ПРОГРАМА 3 не має збігатися"); len(got) != 0 {
		t.Errorf("хибний збіг усередині слова: %v", got)
	}
}

func TestRussianLiterature(t *testing.T) {
	txt := "Зміст\nЛітература\nвикладено далі\n# 9. Рекомендована література\n" +
		"1. Кормен Т. Алгоритми. К.: Діалектика, 2019.\n" +
		"2. Дейт К. Введение в системы баз данных. М.: Вильямс, 2005.\n" +
		"3. Окремо Издательство Питер.\n"
	n, s, whole := RussianLiterature(txt)
	if n != 2 || whole || !strings.Contains(s, "Введение") {
		t.Fatalf("n=%d whole=%v s=%q", n, whole, s)
	}
	n, _, whole = RussianLiterature("Просто текст із літерою ы десь.")
	if n != 1 || !whole {
		t.Fatalf("без розділу: n=%d whole=%v", n, whole)
	}
	if n, _, _ := RussianLiterature("Літератури\n1. Нормальне українське джерело.\n"); n != 0 {
		t.Fatalf("хибне спрацювання: %d", n)
	}
}

func TestLinkAndScanAndCheck(t *testing.T) {
	tb, _ := TextTable(tsv)
	m, _, _ := Parse(tb)
	docs := []Doc{
		{ID: "d1", Name: "РПНД ОК 2 Бази даних.docx", Text: "Робоча програма\nБази даних\nПРН 2, ПРН 3, ПРН 4\n# Рекомендована література\n1. Дейт К. Введение в системы. М.: Вильямс\n"},
		{ID: "d2", Name: "syllabus_algorithms.docx", Text: "Силабус. Алгоритми (ОК3)\nРезультати: ПРН 1 ПРН 4"},
		{ID: "d3", Name: "Освітня програма.docx", Text: "Перелік: Філософія, Бази даних, Алгоритми, Машинне навчання, Філософія науки, ОК 1, ОК 2, ОК3, ВК 1, ОК 5 тощо"},
		{ID: "d4", Name: "Невідомий файл.docx", Text: "Щось інше"},
	}
	un, multi := Link(&m, docs)
	byCode := map[string]project.Component{}
	for _, c := range m.Components {
		byCode[c.Code] = c
	}
	if byCode["ОК2"].DocID != "d1" || byCode["ОК3"].DocID != "d2" {
		t.Fatalf("зіставлення: ОК2=%q ОК3=%q", byCode["ОК2"].DocID, byCode["ОК3"].DocID)
	}
	if byCode["ОК1"].DocID != "" || byCode["ВК1"].DocID != "" {
		t.Errorf("ОК1/ВК1 не мають мати файлу: %+v", byCode)
	}
	_ = multi
	if len(un) == 0 {
		t.Errorf("є незіставлені файли: %v", un)
	}
	if n := Scan(&m, docs); n != 2 {
		t.Fatalf("прочитано %d", n)
	}
	rep := Check(m, "B")
	got := map[string]int{}
	for _, f := range rep.Findings {
		got[f.Code]++
	}
	// ОК2: матриця 2,3 ↔ РПНД 2,3,4 → розбіжність; ОК3: матриця 1,4 ↔ РПНД 1,4 → збігається
	if got[CodeMismatch] != 1 {
		t.Errorf("розбіжностей %d: %+v", got[CodeMismatch], rep.Findings)
	}
	if got[CodeRuLit] != 1 {
		t.Errorf("російська література: %d", got[CodeRuLit])
	}
	if got[CodeNoRPND] != 1 {
		t.Errorf("NO_RPND: %d", got[CodeNoRPND])
	}
	if got[CodeUncovered] != 0 {
		t.Errorf("усі ПРН покрито, а знайдено %d", got[CodeUncovered])
	}
	if rep.Scanned != 2 || rep.Components != 4 || rep.Outcomes != 4 {
		t.Errorf("%+v", rep)
	}
	// перше — блокувальне
	if rep.Findings[0].Severity != Blocker {
		t.Errorf("сортування: %+v", rep.Findings[0])
	}
}

func TestCheckCoverageElectiveCredits(t *testing.T) {
	m := project.Matrix{Outcomes: []string{"1", "2", "3"}, Components: []project.Component{
		{Code: "ОК1", Name: "А", Credits: 200, Planned: []string{"1"}},
		{Code: "ОК2", Name: "Б", Credits: 20, Planned: nil},
		{Code: "ВК1", Name: "В", Credits: 10, Elective: true, Planned: []string{"2"}},
	}}
	rep := Check(m, "B")
	codes := map[string][]Finding{}
	for _, f := range rep.Findings {
		codes[f.Code] = append(codes[f.Code], f)
	}
	if len(codes[CodeUncovered]) != 1 || codes[CodeUncovered][0].Outcome != "3" {
		t.Errorf("непокритий ПРН: %+v", codes[CodeUncovered])
	}
	if len(codes[CodeNoOutcomes]) != 1 || codes[CodeNoOutcomes][0].Component != "ОК2" {
		t.Errorf("компонент без ПРН: %+v", codes[CodeNoOutcomes])
	}
	if len(codes[CodeElective]) != 1 {
		t.Errorf("частка вибіркових (10/230=4%%): %+v", codes[CodeElective])
	}
	if len(codes[CodeCredits]) != 1 || codes[CodeCredits][0].Severity != Info {
		t.Errorf("сума кредитів 230 ≠ 240/180: %+v", codes[CodeCredits])
	}
	if rep.Coverage[0].Count != 1 || rep.Coverage[2].Count != 0 || len(rep.Coverage[2].By) != 0 {
		t.Errorf("покриття: %+v", rep.Coverage)
	}
	// правильна частка й сума
	m.Components[0].Credits, m.Components[2].Credits = 160, 60
	m.Components[1].Credits = 20
	rep = Check(m, "B")
	for _, f := range rep.Findings {
		if f.Code == CodeElective || f.Code == CodeCredits {
			t.Errorf("зайве: %+v", f)
		}
	}
	if r := Check(project.Matrix{}, "B"); len(r.Findings) != 0 || r.Components != 0 {
		t.Errorf("порожня матриця: %+v", r)
	}
}

func TestParseList(t *testing.T) {
	l, err := ParseList("1, 03; ПРН 7  12,1")
	if err != nil || strings.Join(l, ",") != "1,3,7,12" {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := ParseList("1, abc"); err == nil {
		t.Error("очікувалась помилка")
	}
	if l, err := ParseList(""); err != nil || len(l) != 0 {
		t.Errorf("%v %v", l, err)
	}
}
