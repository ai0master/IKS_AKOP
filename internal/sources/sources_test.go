package sources

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func makeDocx(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body + `</w:body></w:document>`))
	zw.Close()
	return buf.Bytes()
}

func TestExtractDOCX(t *testing.T) {
	d := makeDocx(t, `
<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>1. Профіль програми</w:t></w:r></w:p>
<w:p><w:r><w:t>Програма готує </w:t></w:r><w:r><w:t>фахівців з ІТ.</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>Компонента</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Кредити</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>Бази даних</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>5</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
<w:p><w:r><w:t>Кінець.</w:t></w:r></w:p>`)
	got, err := ExtractDOCX(d)
	if err != nil {
		t.Fatal(err)
	}
	want := "# 1. Профіль програми\nПрограма готує фахівців з ІТ.\nКомпонента | Кредити\nБази даних | 5\nКінець."
	if got != want {
		t.Fatalf("\n%q\n%q", got, want)
	}
}

func TestExtractDOCXBad(t *testing.T) {
	if _, err := ExtractDOCX([]byte("не zip")); err == nil {
		t.Fatal("очікував помилку")
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	zw.Create("other.xml")
	zw.Close()
	if _, err := ExtractDOCX(buf.Bytes()); err == nil || !strings.Contains(err.Error(), "document.xml") {
		t.Fatalf("очікував помилку про document.xml: %v", err)
	}
}

func TestStoreAddDedupDelete(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	d, isNew, err := s.Add("оп.docx", "docx", "  Текст\r\n\r\n\r\nпрограми  ")
	if err != nil || !isNew {
		t.Fatal(err, isNew)
	}
	if txt, _ := s.Text(d.ID); txt != "Текст\n\nпрограми" {
		t.Fatalf("%q", txt)
	}
	d2, isNew, _ := s.Add("копія.docx", "docx", "Текст\n\nпрограми")
	if isNew || d2.ID != d.ID {
		t.Fatal("дубль має повертати наявний запис")
	}
	if _, _, err := s.Add("порожній", "pdf", " \n "); err == nil {
		t.Fatal("порожній текст має відхилятися")
	}
	s2, _ := Open(dir) // перезапуск
	if len(s2.List()) != 1 {
		t.Fatal("індекс не збережено")
	}
	if err := s2.Delete(d.ID); err != nil || len(s2.List()) != 0 {
		t.Fatal("видалення", err)
	}
	if err := s2.Delete("нема"); err == nil {
		t.Fatal("очікував помилку")
	}
}

const sample = `# Профіль освітньої програми
Освітня програма «Інформаційні системи» готує фахівців для роботи в ІТ-компаніях.
# Потреби роботодавців
Опитування роботодавців проводиться щороку. У 2024 році було опитано 12 компаній-партнерів, зокрема ТОВ «Софтсервіс». Роботодавці наголосили на потребі в навичках роботи з базами даних та хмарними сервісами.
# Матеріально-технічне забезпечення
Навчання проводиться у комп'ютерних класах кафедри, обладнаних сучасними ПК і мережевим обладнанням.
# Академічна доброчесність
Перевірка робіт на плагіат виконується за допомогою системи Unicheck.`

func TestSearchFindsRelevant(t *testing.T) {
	chunks := SplitChunks("d1", "оп.docx", sample)
	if len(chunks) < 3 {
		t.Fatalf("мало уривків: %d", len(chunks))
	}
	hits := Search(chunks, "1.3.2 Потреби стейкголдерів: роботодавці", 3000, 3)
	if len(hits) == 0 || !strings.Contains(hits[0].Text, "роботодавц") {
		t.Fatalf("не знайдено уривок про роботодавців: %+v", hits)
	}
	if hits[0].Heading != "Потреби роботодавців" {
		t.Fatalf("заголовок: %q", hits[0].Heading)
	}
	if got := Search(chunks, "квантова хромодинаміка", 3000, 3); len(got) != 0 {
		t.Fatalf("очікував порожньо: %+v", got)
	}
}

func TestSearchBudgetAndOrder(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		b.WriteString("# Розділ про освітню програму\nОсвітня програма передбачає практику та дипломну роботу студентів кафедри інформаційних систем і технологій.\n")
	}
	chunks := SplitChunks("d", "f", b.String())
	hits := Search(chunks, "освітня програма практика", 800, 10)
	if len(hits) == 0 {
		t.Fatal("порожньо")
	}
	total := 0
	for i, h := range hits {
		total += len([]rune(h.Text))
		if i > 0 && hits[i-1].idx > h.idx {
			t.Fatal("порядок має бути за розташуванням у файлі")
		}
	}
	if total > 800+chunkMax {
		t.Fatalf("перевищено бюджет: %d", total)
	}
}

func TestStemmingHandlesCases(t *testing.T) {
	a, b := tokens("стейкхолдерів"), tokens("стейкхолдери")
	if len(a) != 1 || len(b) != 1 || a[0] != b[0] {
		t.Fatalf("%v %v", a, b)
	}
}

func TestChunksKeepPageNumbers(t *testing.T) {
	text := "[с. 1]\nПерша сторінка: вступ до положення про академічну доброчесність.\n[с. 2]\nДруга сторінка: порядок перевірки робіт на плагіат у системі Unicheck.\n[с. 3]\nТретя сторінка: відповідальність за порушення доброчесності."
	ch := SplitChunks("d", "f.pdf", text)
	if len(ch) != 3 {
		t.Fatalf("%d: %+v", len(ch), ch)
	}
	for i, c := range ch {
		if c.Page != i+1 || strings.Contains(c.Text, "[с.") {
			t.Fatalf("уривок %d: %+v", i, c)
		}
	}
}

func TestExtractDOCXTables(t *testing.T) {
	cell := func(s string) string { return `<w:tc><w:p><w:r><w:t>` + s + `</w:t></w:r></w:p></w:tc>` }
	span := func(s string, n string) string {
		return `<w:tc><w:tcPr><w:gridSpan w:val="` + n + `"/></w:tcPr><w:p><w:r><w:t>` + s + `</w:t></w:r></w:p></w:tc>`
	}
	d := makeDocx(t, `<w:p><w:r><w:t>Перед таблицею</w:t></w:r></w:p>
<w:tbl>
<w:tr>`+span("Матриця", "3")+cell("Кредити")+`</w:tr>
<w:tr>`+cell("ОК 1")+cell("")+cell("+")+cell("3")+`</w:tr>
<w:tr><w:tc><w:p><w:r><w:t>ОК 2</w:t></w:r></w:p><w:p><w:r><w:t>(частина)</w:t></w:r></w:p></w:tc>`+cell("")+cell("")+cell("")+`</w:tr>
</w:tbl>
<w:tbl><w:tr>`+cell("Друга")+`</w:tr></w:tbl>`)
	tabs, err := ExtractDOCXTables(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(tabs) != 2 {
		t.Fatalf("таблиць %d", len(tabs))
	}
	t0 := tabs[0]
	if len(t0) != 3 || len(t0[0]) != 4 || t0[0][0] != "Матриця" || t0[0][1] != "" || t0[0][3] != "Кредити" {
		t.Fatalf("gridSpan не розгорнуто: %q", t0[0])
	}
	if len(t0[1]) != 4 || t0[1][1] != "" || t0[1][2] != "+" {
		t.Fatalf("порожні клітинки мають зберігатися: %q", t0[1])
	}
	if t0[2][0] != "ОК 2 (частина)" || len(t0[2]) != 4 {
		t.Fatalf("абзаци клітинки: %q", t0[2])
	}
	if tabs[1][0][0] != "Друга" {
		t.Fatalf("%q", tabs[1])
	}
	if _, err := ExtractDOCXTables([]byte("не docx")); err == nil {
		t.Fatal("очікувалась помилка")
	}
}
