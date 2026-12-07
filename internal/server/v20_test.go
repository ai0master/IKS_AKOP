package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"akop/internal/project"
)

type chatMock struct {
	srv  *httptest.Server
	reqs [][]struct{ Role, Content string }
}

func newChatMock(t *testing.T) *chatMock {
	m := &chatMock{}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"m"}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		var req struct {
			Messages []struct{ Role, Content string }
		}
		json.Unmarshal(b, &req)
		m.reqs = append(m.reqs, req.Messages)
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "<think>міркую</think>Ось порада: додайте протокол комісії."}}}})
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *chatMock) last() []struct{ Role, Content string } { return m.reqs[len(m.reqs)-1] }

type chatResp struct {
	Messages []struct {
		Role, Content string
		Via           *Via
		Sources       []DraftSource
	}
}

func TestChat(t *testing.T) {
	m := newChatMock(t)
	e := newEnv(t)
	e.newProject()
	post := func(body map[string]any) (int, chatResp) {
		var out chatResp
		c := e.json("POST", "/api/ai/chat", body, &out)
		return c, out
	}
	// без моделі
	if c, _ := post(map[string]any{"code": "5.6", "message": "Привіт"}); c != 502 {
		t.Fatalf("без моделі: %d", c)
	}
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": m.srv.URL + "/v1", "model": "m"}, nil)
	e.json("PUT", "/api/answers/5.6", map[string]string{"text": "Конфлікт інтересів розглядає етична комісія."}, nil)
	e.addEvidence("order.txt", []byte("Наказ №15: етична комісія розглядає конфлікти інтересів; у 2025 році — два звернення."), "5.6")

	// перше повідомлення: орієнтири, текст поля й докази в контексті; <think> відсікається
	c, out := post(map[string]any{"code": "5.6", "message": "Що ще додати до поля?"})
	if c != 200 || len(out.Messages) != 2 || out.Messages[1].Role != "assistant" || out.Messages[1].Content != "Ось порада: додайте протокол комісії." {
		t.Fatalf("%d %+v", c, out)
	}
	if v := out.Messages[1].Via; v == nil || v.Profile != "local" || v.Model != "m" {
		t.Fatalf("via: %+v", v)
	}
	if len(out.Messages[1].Sources) != 1 || out.Messages[1].Sources[0].Doc != "order.txt" {
		t.Fatalf("джерела: %+v", out.Messages[1].Sources)
	}
	req := m.last()
	sys := req[0].Content
	if req[0].Role != "system" || !strings.Contains(sys, "ОРІЄНТИРИ НАЗЯВО") || !strings.Contains(sys, "етична комісія.") || !strings.Contains(sys, "Наказ №15") {
		t.Fatalf("контекст неповний: %s", sys)
	}
	if len(req) != 2 || req[1].Role != "user" || req[1].Content != "Що ще додати до поля?" {
		t.Fatalf("%+v", req)
	}
	// друге повідомлення: історія йде в запит
	if c, out = post(map[string]any{"code": "5.6", "message": "Напиши стисліше"}); c != 200 || len(out.Messages) != 4 {
		t.Fatalf("%d %d", c, len(out.Messages))
	}
	if req = m.last(); len(req) != 4 || req[1].Content != "Що ще додати до поля?" || req[2].Role != "assistant" {
		t.Fatalf("історія: %+v", req)
	}
	// без тексту поля й без документів
	post(map[string]any{"code": "5.6", "message": "Ще раз", "useText": false, "from": "none"})
	if sys = m.last()[0].Content; strings.Contains(sys, "етична комісія.") || strings.Contains(sys, "Наказ №15") {
		t.Fatalf("контекст мав бути вимкнений: %s", sys)
	}
	// збережено: GET повертає історію, інше поле порожнє, у .akop розмови не потрапляють
	var g chatResp
	if e.json("GET", "/api/chat/5.6", nil, &g); len(g.Messages) != 6 {
		t.Fatalf("історія: %d", len(g.Messages))
	}
	if e.json("GET", "/api/chat/5.7", nil, &g); len(g.Messages) != 0 {
		t.Fatalf("чужа історія: %d", len(g.Messages))
	}
	if _, b := e.do("GET", "/api/export", nil, nil); strings.Contains(string(b), "додайте протокол комісії") {
		t.Fatal("розмова потрапила в експорт")
	}
	// помилки введення
	for name, body := range map[string]map[string]any{
		"порожнє":       {"code": "5.6", "message": "  "},
		"задовге":       {"code": "5.6", "message": strings.Repeat("я", 4001)},
		"невідоме поле": {"code": "9.99", "message": "hi"},
		"джерело":       {"code": "5.6", "message": "hi", "from": "всюди"},
	} {
		if c, _ := post(body); c != 422 && c != 404 {
			t.Fatalf("%s: %d", name, c)
		}
	}
	// очищення
	if c := e.json("DELETE", "/api/chat/5.6", nil, &g); c != 200 || len(g.Messages) != 0 {
		t.Fatalf("очищення: %d", c)
	}
	if e.json("GET", "/api/chat/5.6", nil, &g); len(g.Messages) != 0 {
		t.Fatal("історія лишилась")
	}
}

func TestChatPdfNeedsTextAndRoles(t *testing.T) {
	m := newChatMock(t)
	e := newEnv(t)
	e.newProject()
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": m.srv.URL + "/v1", "model": "m"}, nil)
	_, pv := e.addEvidence("act.pdf", []byte("%PDF-1.4\n%fake"), "5.6")
	var id string
	for _, ev := range pv.Project.Case.Evidence {
		id = ev.ID
	}
	var out map[string]any
	if c := e.json("POST", "/api/ai/chat", map[string]any{"code": "5.6", "message": "Що в акті?"}, &out); c != 409 || out["needText"] != true || len(m.reqs) != 0 {
		t.Fatalf("%d %v", c, out)
	}
	e.json("PUT", "/api/evidence/"+id+"/text", map[string]string{"text": "Акт перевірки: порушень не виявлено."}, nil)
	if c := e.json("POST", "/api/ai/chat", map[string]any{"code": "5.6", "message": "Що в акті?"}, nil); c != 200 || !strings.Contains(m.last()[0].Content, "Акт перевірки") {
		t.Fatalf("%d", c)
	}
	// без документів — PDF не блокує
	if c := e.json("POST", "/api/ai/chat", map[string]any{"code": "5.6", "message": "Без документів", "from": "none"}, nil); c != 200 {
		t.Fatalf("from=none: %d", c)
	}
	// ролі: експерт чату не має, виконавець — лише для призначених полів
	e.asRole(project.RoleExpert, "Експерт")
	if c := e.json("GET", "/api/chat/5.6", nil, nil); c != 403 {
		t.Fatalf("експерт: %d", c)
	}
	e.asRole(project.RoleExecutor, "Іваненко")
	if c := e.json("POST", "/api/ai/chat", map[string]any{"code": "5.6", "message": "hi"}, nil); c != 403 {
		t.Fatalf("виконавець не призначений: %d", c)
	}
}

func TestChatRoutingToCloud(t *testing.T) {
	e, loc, cl := hybridEnv(t)
	e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"chat": "cloud"}}, nil)
	// моки hybridEnv повертають JSON огляду — для чату це просто текст відповіді
	var out chatResp
	if c := e.json("POST", "/api/ai/chat", map[string]any{"code": "5.6", "message": "Привіт"}, &out); c != 200 {
		t.Fatalf("%d", c)
	}
	if v := out.Messages[1].Via; v == nil || v.Profile != "cloud" || cl.count() != 1 || loc.count() != 0 {
		t.Fatalf("%+v loc=%d cl=%d", v, loc.count(), cl.count())
	}
}
