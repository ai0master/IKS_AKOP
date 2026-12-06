package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDraftFromEvidence(t *testing.T) {
	var lastBody string
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"m"}]}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		var req struct{ Messages []struct{ Content string } }
		json.Unmarshal(b, &req)
		lastBody = ""
		for _, m := range req.Messages {
			lastBody += m.Content + "\n"
		}
		content := `{"found":true,"draft":"Конфлікт інтересів розглядає етична комісія.","missing":["приклади розгляду"],"used":[1]}`
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
	}))
	defer llmSrv.Close()
	e := newEnv(t)
	e.newProject()
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL + "/v1", "model": "m"}, nil)
	draft := func(from string) (int, map[string]any) {
		var out map[string]any
		c := e.json("POST", "/api/ai/draft", map[string]string{"code": "5.6", "from": from}, &out)
		return c, out
	}
	if c, _ := draft("bogus"); c != 422 {
		t.Fatalf("невідоме джерело: %d", c)
	}
	// доказів немає
	c, out := draft("evidence")
	if c != 422 || !strings.Contains(out["error"].(string), "не додано доказів") {
		t.Fatalf("%d %v", c, out)
	}
	// докази іншого поля не потрапляють у чернетку цього
	e.addEvidence("other.txt", []byte("СТОРОННІЙ ТЕКСТ про бібліотеку та фонди, що не стосується цього поля."), "5.7")
	if c, _ := draft("evidence"); c != 422 {
		t.Fatalf("докази іншого поля: %d", c)
	}
	// TXT-доказ цього поля
	e.addEvidence("order.txt", []byte("Наказ №15: конфлікт інтересів розглядає етична комісія університету; у 2025 році розглянуто два звернення."), "5.6")
	c, out = draft("evidence")
	if c != 200 || out["found"] != true || out["from"] != "evidence" {
		t.Fatalf("%d %v", c, out)
	}
	if !strings.Contains(lastBody, "етична комісія університету") || !strings.Contains(lastBody, "order.txt") || strings.Contains(lastBody, "СТОРОННІЙ") {
		t.Fatalf("у запит до моделі потрапили не ті матеріали: %s", lastBody)
	}
	srcs := out["sources"].([]any)
	if len(srcs) != 1 || srcs[0].(map[string]any)["doc"] != "order.txt" {
		t.Fatalf("%v", srcs)
	}
	// PDF без тексту: потрібен текст із браузера, потім чернетка враховує і його
	c, pv := e.addEvidence("act.pdf", []byte("%PDF-1.4\n%fake"), "5.6")
	if c != 200 {
		t.Fatalf("pdf: %d", c)
	}
	var pdfID string
	for _, ev := range pv.Project.Case.Evidence {
		if ev.Title == "act.pdf" {
			pdfID = ev.ID
		}
	}
	c, out = draft("evidence")
	if c != 409 || out["needText"] != true {
		t.Fatalf("%d %v", c, out)
	}
	if ids, _ := out["evidence"].([]any); len(ids) != 1 || ids[0] != pdfID {
		t.Fatalf("%v", out)
	}
	if c := e.json("PUT", "/api/evidence/"+pdfID+"/text", map[string]string{"text": "Акт перевірки: порушень щодо конфлікту інтересів не виявлено, звернення розглянуто в строк."}, nil); c != 200 {
		t.Fatalf("put text: %d", c)
	}
	if c, _ = draft("evidence"); c != 200 || !strings.Contains(lastBody, "Акт перевірки") || !strings.Contains(lastBody, "етична комісія") {
		t.Fatalf("%d %s", c, lastBody)
	}
	// журнал фіксує джерело чернетки
	if !strings.Contains(string(e.rawProject()), "з доказів поля") {
		t.Fatal("журнал не показує джерело")
	}
	// без from працює як раніше: потрібні файли ОП
	if c, _ := draft(""); c != 422 {
		t.Fatalf("за замовчуванням — файли ОП: %d", c)
	}
}
