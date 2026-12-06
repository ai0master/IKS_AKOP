package server

import (
	"strings"
	"testing"
	"time"
)

type calResp struct {
	Today  string `json:"today"`
	Events []struct {
		UID  string `json:"uid"`
		Date string `json:"date"`
		Kind string `json:"kind"`
		Late bool   `json:"late"`
	} `json:"events"`
	Done []struct {
		ID string `json:"id"`
	} `json:"done"`
}

func TestCalendarAndDeadlines(t *testing.T) {
	e := newEnv(t)
	e.st.Now = func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) }
	if c := e.json("GET", "/api/calendar", nil, nil); c != 409 {
		t.Fatalf("без проєкту: %d", c)
	}
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B", "edboId": "1"}, nil)

	for _, bad := range []map[string]string{
		{"title": "x", "date": "03.12.2026"},
		{"title": "x", "date": "2026-02-31"},
		{"title": " ", "date": "2026-12-10"},
	} {
		if c := e.json("POST", "/api/deadlines", bad, nil); c != 422 {
			t.Fatalf("%v: %d", bad, c)
		}
	}
	var cal calResp
	if c := e.json("POST", "/api/deadlines", map[string]string{"title": "Подання ВС", "date": "2026-12-20", "note": "до 18:00"}, &cal); c != 200 || len(cal.Events) != 1 || cal.Events[0].Kind != "deadline" {
		t.Fatalf("додавання: %d %+v", c, cal)
	}
	id := strings.TrimPrefix(cal.Events[0].UID, "deadline-")
	e.json("POST", "/api/deadlines", map[string]string{"title": "Раніше", "date": "2026-12-01"}, &cal)
	if len(cal.Events) != 2 || cal.Events[0].Date != "2026-12-01" || !cal.Events[0].Late {
		t.Fatalf("сортування/прострочення: %+v", cal)
	}
	// виконання
	if c := e.json("PUT", "/api/deadlines/"+id, map[string]any{"done": true}, &cal); c != 200 || len(cal.Events) != 1 || len(cal.Done) != 1 {
		t.Fatalf("done: %d %+v", c, cal)
	}
	if c := e.json("PUT", "/api/deadlines/"+id, map[string]any{"date": "bad"}, nil); c != 422 {
		t.Fatalf("некоректна дата: %d", c)
	}
	if c := e.json("PUT", "/api/deadlines/nope", map[string]any{"done": true}, nil); c == 200 {
		t.Fatal("невідомий id")
	}
	// ICS
	code, b := e.do("GET", "/api/calendar.ics", nil, nil)
	if code != 200 || !strings.Contains(string(b), "BEGIN:VCALENDAR") || !strings.Contains(string(b), "SUMMARY:Раніше") {
		t.Fatalf("ics: %d %s", code, b)
	}
	// видалення = ознака, запис лишається у файлі проєкту
	e.json("DELETE", "/api/deadlines/"+id, nil, &cal)
	p, _ := e.st.Get()
	deleted := 0
	for _, d := range p.Case.Deadlines {
		if d.Deleted {
			deleted++
		}
	}
	if deleted != 1 || len(cal.Done) != 0 {
		t.Fatalf("видалення: %d, %+v", deleted, cal)
	}
	if c := e.json("DELETE", "/api/deadlines/"+id, nil, nil); c == 200 {
		t.Fatal("повторне видалення")
	}
}
