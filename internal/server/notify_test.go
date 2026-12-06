package server

import (
	"testing"

	"akop/internal/project"
)

type noticeList struct {
	Items  []Notice `json:"items"`
	Unread int      `json:"unread"`
}

func (e *env) notices() noticeList {
	e.t.Helper()
	var n noticeList
	if c := e.json("GET", "/api/notifications", nil, &n); c != 200 {
		e.t.Fatalf("notifications: %d", c)
	}
	return n
}

func has(n noticeList, kind string) bool {
	for _, x := range n.Items {
		if x.Kind == kind {
			return true
		}
	}
	return false
}

func TestNotificationsByRole(t *testing.T) {
	e := newEnv(t)
	e.newProject()
	e.asRole(project.RoleGuarantor, "Гарант")
	e.json("PUT", "/api/answers/1.1/assignee", map[string]string{"name": "Петренко П."}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Текст"}, nil)
	e.json("PUT", "/api/answers/1.2", map[string]string{"text": "Текст 2"}, nil)
	e.json("POST", "/api/answers/1.2/submit", map[string]bool{"on": true}, nil)
	_ = e.json("PUT", "/api/passport", map[string]any{"dates": map[string]string{"kd-fill": "2026-12-06"}}, nil)

	g := e.notices()
	if !has(g, "submitted") {
		t.Fatalf("гарант має бачити подане поле: %+v", g.Items)
	}
	if !has(g, "deadline") {
		t.Fatalf("близькі терміни: %+v", g.Items)
	}
	e.asRole(project.RoleExecutor, "Петренко П.")
	ex := e.notices()
	if !has(ex, "task") || has(ex, "submitted") {
		t.Fatalf("виконавець: %+v", ex.Items)
	}
	if ex.Unread == 0 {
		t.Fatal("мають бути непрочитані")
	}
	// позначка «прочитано» діє лише для цього користувача
	if c := e.json("POST", "/api/notifications/read", map[string]bool{"all": true}, &ex); c != 200 || ex.Unread != 0 {
		t.Fatalf("%d %+v", c, ex)
	}
	e.asRole(project.RoleGuarantor, "Гарант")
	if g2 := e.notices(); g2.Unread == 0 {
		t.Fatal("прочитане виконавцем не має впливати на гаранта")
	}
	e.asRole(project.RoleExpert, "Експерт")
	if n := e.notices(); len(n.Items) != 0 {
		t.Fatalf("експерт не отримує сповіщень: %+v", n.Items)
	}
}
