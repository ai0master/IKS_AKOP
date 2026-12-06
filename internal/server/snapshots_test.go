package server

import (
	"strings"
	"testing"
	"time"
)

type snapList struct {
	Snapshots []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"snapshots"`
}

func TestSnapshotsFlow(t *testing.T) {
	e := newEnv(t)
	if c := e.json("POST", "/api/snapshots", map[string]string{"name": "x"}, nil); c != 409 {
		t.Fatalf("без проєкту: %d", c)
	}
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B", "edboId": "1"}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Перша версія тексту про стандарт."}, nil)

	var created struct {
		Snapshot  struct{ ID string } `json:"snapshot"`
		Snapshots []struct{ ID string }
	}
	if c := e.json("POST", "/api/snapshots", map[string]string{"name": "Версія для кафедри"}, &created); c != 200 || created.Snapshot.ID == "" || len(created.Snapshots) != 1 {
		t.Fatalf("створення: %d %+v", c, created)
	}
	id := created.Snapshot.ID

	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Друга версія тексту про стандарт і НРК."}, nil)
	e.json("PUT", "/api/answers/1.2", map[string]string{"text": "Нове поле."}, nil)

	var d struct {
		From struct{ Name string } `json:"from"`
		Diff struct {
			Total  int `json:"total"`
			Fields []struct {
				Code string `json:"code"`
				Kind string `json:"kind"`
			} `json:"fields"`
		} `json:"diff"`
	}
	if c := e.json("GET", "/api/snapshots/"+id+"/diff", nil, &d); c != 200 {
		t.Fatalf("diff: %d", c)
	}
	if d.From.Name != "Версія для кафедри" || len(d.Diff.Fields) != 2 || d.Diff.Fields[0].Code != "1.1" || d.Diff.Fields[0].Kind != "changed" || d.Diff.Fields[1].Kind != "added" {
		t.Fatalf("%+v", d)
	}

	// повернення поля
	if c := e.json("POST", "/api/snapshots/"+id+"/restore", map[string]string{"code": "1.1"}, nil); c != 200 {
		t.Fatalf("restore: %d", c)
	}
	var pv projectView
	e.json("GET", "/api/project", nil, &pv)
	if pv.Answers["1.1"].Text != "Перша версія тексту про стандарт." || pv.Answers["1.1"].Status.Ready {
		t.Fatalf("текст не повернено: %+v", pv.Answers["1.1"])
	}
	if !strings.Contains(pv.Project.Case.Log[len(pv.Project.Case.Log)-1].Msg, "Версія для кафедри") {
		t.Fatalf("журнал: %+v", pv.Project.Case.Log[len(pv.Project.Case.Log)-1])
	}
	if c := e.json("POST", "/api/snapshots/"+id+"/restore", map[string]string{"code": "1.1"}, nil); c != 422 {
		t.Fatalf("повторне повернення без змін: %d", c)
	}
	if c := e.json("POST", "/api/snapshots/"+id+"/restore", map[string]string{"code": "9.9"}, nil); c != 404 {
		t.Fatalf("невідоме поле: %d", c)
	}
	// перед поверненням створено знімок «state»; на 3-й зміні додався ще й автоматичний
	var l snapList
	e.json("GET", "/api/snapshots", nil, &l)
	if len(l.Snapshots) != 3 || l.Snapshots[0].Kind != "state" || l.Snapshots[2].Kind != "manual" {
		t.Fatalf("%+v", l)
	}
	// порівняння двох знімків
	var d2 struct {
		Diff struct{ Total int } `json:"diff"`
	}
	if c := e.json("GET", "/api/snapshots/"+id+"/diff?against="+l.Snapshots[0].ID, nil, &d2); c != 200 || d2.Diff.Total != 2 {
		t.Fatalf("diff двох знімків: %d %+v", c, d2)
	}
	// некоректні id
	if c := e.json("GET", "/api/snapshots/..%2F..%2Fx/diff", nil, nil); c != 404 {
		t.Fatalf("шлях: %d", c)
	}
	if c := e.json("DELETE", "/api/snapshots/"+id, nil, &l); c != 200 || len(l.Snapshots) != 2 {
		t.Fatalf("видалення: %d %+v", c, l)
	}
	if c := e.json("DELETE", "/api/snapshots/"+id, nil, nil); c != 404 {
		t.Fatalf("повторне видалення: %d", c)
	}
}

func TestAutoSnapshotAndStateSnapshot(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	e.st.Now = func() time.Time { return now }
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B", "edboId": "1"}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "a"}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "a2"}, nil) // ревізія вже ≥ 2: автознімок «до» цієї зміни
	var l snapList
	e.json("GET", "/api/snapshots", nil, &l)
	auto := 0
	for _, s := range l.Snapshots {
		if s.Kind == "auto" {
			auto++
		}
	}
	if auto != 1 {
		t.Fatalf("автознімків %d: %+v", auto, l)
	}
	now = now.Add(2 * time.Hour)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "b"}, nil)
	e.json("GET", "/api/snapshots", nil, &l)
	if len(l.Snapshots) != auto {
		t.Fatalf("раніше ніж за 6 годин нових автознімків не має бути: %+v", l)
	}
	now = now.Add(7 * time.Hour)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "c"}, nil)
	e.json("GET", "/api/snapshots", nil, &l)
	if len(l.Snapshots) != auto+1 {
		t.Fatalf("через 6+ годин має бути ще один: %+v", l)
	}
	// зміна стану → знімок kind=state
	e.json("POST", "/api/case/state", map[string]string{"to": "SELF_ASSESSMENT"}, nil)
	e.json("GET", "/api/snapshots", nil, &l)
	if l.Snapshots[0].Kind != "state" || !strings.Contains(l.Snapshots[0].Name, "SELF_ASSESSMENT") {
		t.Fatalf("%+v", l.Snapshots[0])
	}
	// заборонений перехід знімка не створює
	n := len(l.Snapshots)
	e.json("POST", "/api/case/state", map[string]string{"to": "ARCHIVED"}, nil)
	e.json("GET", "/api/snapshots", nil, &l)
	if len(l.Snapshots) != n {
		t.Fatalf("зайвий знімок при забороненому переході")
	}
}
