package calendar

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"akop/internal/project"
)

var now = time.Date(2026, 12, 3, 15, 30, 0, 0, time.UTC)

func sample() *project.Project {
	p := &project.Project{}
	p.Case.Remarks = []project.Remark{
		{ID: "r1", Source: "ger", Criterion: 2, Sub: "2.4", Status: "open", Due: "2026-12-20", Owner: "Петренко", Text: "Узгодити матрицю ПРН і РПНД"},
		{ID: "r2", Source: "eg", Criterion: 1, Status: "progress", Due: "2026-11-30", Text: "Прострочене"},
		{ID: "r3", Source: "eg", Criterion: 1, Status: "done", Due: "2026-12-10", Text: "Усунуте"},
		{ID: "r4", Source: "eg", Criterion: 1, Status: "open", Text: "Без терміну"},
	}
	p.Case.Evidence = []project.Evidence{{ID: "e1", Title: "Договір, з ІТ-компанією; 2026", ValidUntil: "2027-01-15"}, {ID: "e2", Title: "Без терміну"}}
	p.Case.Links = []project.Link{{Answer: "1.1", Evidence: "e1"}}
	p.Case.Deadlines = []project.Deadline{
		{ID: "d1", Date: "2026-12-03", Title: "Засідання кафедри"},
		{ID: "d2", Date: "2026-12-05", Title: "Виконаний", Done: true},
		{ID: "d3", Date: "2026-12-06", Title: "Видалений", Deleted: true},
	}
	return p
}

func TestCollect(t *testing.T) {
	ev := Collect(sample(), now)
	var got []string
	for _, e := range ev {
		got = append(got, e.Date+" "+e.UID)
	}
	want := []string{"2026-11-30 remark-r2", "2026-12-03 deadline-d1", "2026-12-20 remark-r1", "2027-01-15 evidence-e1"}
	if strings.Join(got, ";") != strings.Join(want, ";") {
		t.Fatalf("%v", got)
	}
	if !ev[0].Late || ev[0].Days != -3 || ev[1].Late || ev[1].Days != 0 || ev[2].Days != 17 {
		t.Fatalf("дні/прострочення: %+v", ev[:3])
	}
	if !strings.Contains(ev[2].Detail, "Петренко") || !strings.Contains(ev[2].Title, "2.4") {
		t.Fatalf("%+v", ev[2])
	}
	if ev := Collect(&project.Project{}, now); ev == nil || len(ev) != 0 {
		t.Fatal("порожній список має бути [], не nil")
	}
}

func TestICS(t *testing.T) {
	b := string(ICS(Collect(sample(), now), "КН; тест", now))
	if !strings.HasPrefix(b, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\n") || !strings.HasSuffix(b, "END:VCALENDAR\r\n") {
		t.Fatalf("обрамлення: %q", b[:60])
	}
	if strings.Count(b, "BEGIN:VEVENT") != 4 || strings.Count(b, "END:VEVENT") != 4 {
		t.Fatalf("події: %d", strings.Count(b, "BEGIN:VEVENT"))
	}
	if !strings.Contains(b, "DTSTART;VALUE=DATE:20261220\r\nDTEND;VALUE=DATE:20261221\r\n") {
		t.Fatal("дати події")
	}
	if !strings.Contains(b, "DTSTAMP:20261203T153000Z") || !strings.Contains(b, "UID:remark-r1@akop.local") {
		t.Fatal("DTSTAMP/UID")
	}
	if !strings.Contains(b, `X-WR-CALNAME:КН\; тест`) {
		t.Fatal("екранування назви календаря")
	}
	if !strings.Contains(strings.ReplaceAll(b, "\r\n ", ""), `Договір\, з ІТ-компанією\; 2026`) {
		t.Fatalf("екранування , і ;")
	}
	for _, l := range strings.Split(strings.TrimSuffix(b, "\r\n"), "\r\n") {
		if len(l) > 75 {
			t.Fatalf("рядок довший за 75 октетів (%d): %q", len(l), l)
		}
		if !utf8.ValidString(l) {
			t.Fatalf("розрізано UTF-8: %q", l)
		}
	}
	if strings.Contains(b, "\n") && strings.Count(b, "\n") != strings.Count(b, "\r\n") {
		t.Fatal("усі переноси мають бути CRLF")
	}
}

func TestFoldRoundTrip(t *testing.T) {
	s := "SUMMARY:" + strings.Repeat("Освітньо-професійна програма ", 20)
	var sb strings.Builder
	for i, l := range fold(s) {
		if i > 0 {
			if l[0] != ' ' {
				t.Fatal("продовження має починатися з пробілу")
			}
			l = l[1:]
		}
		sb.WriteString(l)
	}
	if sb.String() != s {
		t.Fatal("після склеювання рядок змінився")
	}
}
