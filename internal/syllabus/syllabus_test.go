package syllabus

import (
	"fmt"
	"strings"
	"testing"
)

const good = `Робоча програма навчальної дисципліни «Бази даних»
Обсяг: 5 кредитів ЄКТС. Програмні результати навчання: ПРН 3, ПРН 5 та ПРН 7.
Методи навчання: лекції, практичні заняття, лабораторні роботи.
Шкала оцінювання: 100-бальна, розподіл балів між модулями наведено в таблиці.
Політика академічної доброчесності: списування заборонено.
Рекомендована література
1. Date C. An Introduction to Database Systems. Pearson, 2019.
2. Garcia-Molina H. Database Systems. Pearson, 2020.
3. Коннолі Т. Бази даних. Київ: Вільямс, 2021.
4. Ullman J. Principles of Database Systems. 2022.
5. Elmasri R. Fundamentals of Database Systems. 2021.
6. Silberschatz A. Database System Concepts. 2019.`

func TestReadAndCheckGood(t *testing.T) {
	text := good + "\n" + strings.Repeat("Додатковий опис змісту дисципліни. ", 40)
	f := Read(text, 2026)
	if f.ECTS != 5 || len(f.Outcomes) != 3 || !f.HasGrading || !f.HasIntegrity || !f.HasMethods {
		t.Fatalf("%+v", f)
	}
	if f.Literature != 6 || f.LitRecent != 6 {
		t.Fatalf("література: %+v", f)
	}
	if got := Check("Бази даних", text, f, 5); len(got) != 0 {
		t.Fatalf("зайві знахідки: %+v", got)
	}
}

func TestCheckFindsProblems(t *testing.T) {
	text := "Робоча програма. Обсяг 4 кредити.\nРекомендована література\n1. Старий підручник, 1998.\n2. Ще один, 2001.\n" + strings.Repeat("Текст. ", 200)
	f := Read(text, 2026)
	got := Check("Курс", text, f, 5)
	have := map[string]bool{}
	for _, x := range got {
		have[x.Severity+"/"+x.Kind+"/"+string(rune('0'+x.Criterion))] = true
	}
	for _, want := range []string{"CRITICAL/TECHNICAL/2", "MINOR/INCOMPLETE/2", "MINOR/INCOMPLETE/5", "MINOR/MISSING_EVIDENCE/5"} {
		if !have[want] {
			t.Errorf("немає %s у %+v", want, got)
		}
	}
	// 2 джерела: «лише 2 джерел» (INFO), без перевірки свіжості
	if !have["INFO/INCOMPLETE/7"] {
		t.Errorf("мало джерел: %+v", got)
	}
}

func TestOutdatedLiterature(t *testing.T) {
	text := "Рекомендована література\n"
	for i := 0; i < 8; i++ {
		text += "1. Автор. Назва книги. Київ: Наука, 200" + string(rune('0'+i)) + ".\n"
	}
	f := Read(text, 2026)
	if f.Literature != 8 || f.LitRecent != 0 {
		t.Fatalf("%+v", f)
	}
	found := false
	for _, x := range Check("К", text, f, 0) {
		found = found || x.Kind == "OUTDATED"
	}
	if !found {
		t.Fatal("застаріла література не знайдена")
	}
}

func gen(prefix string, n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "%s%d ", prefix, i)
	}
	return sb.String()
}

func TestDuplicates(t *testing.T) {
	a, b, c := gen("слово", 200), gen("слово", 200), gen("інше", 200)
	got := Duplicates(map[string]string{"a": a + " кінець першого", "b": b + " кінець другого", "c": c}, 60)
	if len(got) != 1 || got[0].A != "a" || got[0].B != "b" || got[0].Pct < 90 {
		t.Fatalf("%+v", got)
	}
}
