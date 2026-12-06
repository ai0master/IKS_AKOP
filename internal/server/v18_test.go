package server

import (
	"akop/internal/project"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type mockLLM struct {
	srv  *httptest.Server
	hits int32
	fail atomic.Bool
	risk string // код ризику у відповіді
}

func newMockLLM(t *testing.T, risk string) *mockLLM {
	m := &mockLLM{risk: risk}
	m.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"m"}]}`))
			return
		}
		atomic.AddInt32(&m.hits, 1)
		if m.fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		content, _ := json.Marshal(map[string]any{"verdict": "NEEDS_WORK", "issues": []any{}, "missing": []string{}, "suggestions": []string{},
			"risks": []map[string]string{{"code": m.risk, "text": "x", "reason": "тест"}}})
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}}})
		w.Write(out)
	}))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockLLM) count() int { return int(atomic.LoadInt32(&m.hits)) }

// hybridEnv: локальна й хмарна моделі — два мок-сервери; обидва профілі готові.
func hybridEnv(t *testing.T) (*env, *mockLLM, *mockLLM) {
	e := newEnv(t)
	e.newProject()
	loc, cl := newMockLLM(t, "5.3.1"), newMockLLM(t, "5.3.2")
	e.s.mu.Lock()
	e.s.set.Provider, e.s.set.BaseURL, e.s.set.Model = ProviderOpenAI, loc.srv.URL+"/v1", "local-m"
	e.s.set.CloudURL, e.s.set.CloudKey, e.s.set.CloudModel, e.s.set.CloudConsent = cl.srv.URL+"/v1", "sk-x", "gpt-x", true
	e.s.set.Active = ProfileLocal
	e.s.llm, e.s.cloud = buildClient(e.s.set), buildCloudClient(e.s.set)
	e.s.mu.Unlock()
	return e, loc, cl
}

type reviewVia struct {
	Verdict string `json:"verdict"`
	Via     Via    `json:"via"`
	Risks   []struct{ Code string }
}

func (e *env) review() (int, reviewVia) {
	var rv reviewVia
	code := e.json("POST", "/api/ai/review", map[string]any{"code": "5.6", "text": "Є політика щодо академічної доброчесності."}, &rv)
	return code, rv
}

func TestHybridRouting(t *testing.T) {
	e, loc, cl := hybridEnv(t)
	// типово — активний (локальний) профіль
	if code, rv := e.review(); code != 200 || rv.Via.Profile != "local" || rv.Via.Fallback || loc.count() != 1 || cl.count() != 0 {
		t.Fatalf("%d %+v loc=%d cl=%d", code, rv, loc.count(), cl.count())
	}
	// завдання review закріплено за хмарою, хоча активний — локальний
	var v SettingsView
	if code := e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"review": "cloud"}}, &v); code != 200 || v.Routing["review"] != "cloud" {
		t.Fatalf("%d %+v", code, v)
	}
	if code, rv := e.review(); code != 200 || rv.Via.Profile != "cloud" || rv.Via.Model != "gpt-x" || cl.count() != 1 {
		t.Fatalf("%d %+v", code, rv)
	}
	// інші завдання лишилися за активним профілем, налаштування збережені у файлі й видимі в GET
	e.json("GET", "/api/settings", nil, &v)
	if v.Routing["review"] != "cloud" || len(v.Tasks) != 5 {
		t.Fatalf("%+v", v)
	}
	// зміна локальних налаштувань не скидає розподіл
	e.json("PUT", "/api/settings", map[string]any{"provider": "openai", "baseUrl": loc.srv.URL + "/v1", "model": "local-m"}, nil)
	e.json("GET", "/api/settings", nil, &v)
	if v.Routing["review"] != "cloud" {
		t.Fatalf("розподіл загублено: %+v", v)
	}
}

func TestHybridFallback(t *testing.T) {
	e, loc, cl := hybridEnv(t)
	loc.fail.Store(true)
	// резерв вимкнено: помилка, хмара не зачеплена
	if code, _ := e.review(); code != 502 || cl.count() != 0 {
		t.Fatalf("без резерву: %d cl=%d", code, cl.count())
	}
	// резерв увімкнено: відповідає хмара, позначено як резерв
	e.json("PUT", "/api/settings/hybrid", map[string]any{"fallback": true}, nil)
	code, rv := e.review()
	if code != 200 || rv.Via.Profile != "cloud" || !rv.Via.Fallback {
		t.Fatalf("%d %+v", code, rv)
	}
	// закріплено за локальною: текст у хмару не йде навіть як резерв
	before := cl.count()
	e.json("PUT", "/api/settings/hybrid", map[string]any{"fallback": true, "routing": map[string]string{"review": "local"}}, nil)
	if code, _ := e.review(); code != 502 || cl.count() != before {
		t.Fatalf("закріплене локальне пішло в хмару: %d %d→%d", code, before, cl.count())
	}
	// журнал фіксує, де оброблено
	e.json("PUT", "/api/settings/hybrid", map[string]any{"fallback": true}, nil)
	e.review()
	if !strings.Contains(string(e.rawProject()), "хмара OpenAI, резерв") {
		t.Fatal("в журналі немає позначки про резерв")
	}
}

func (e *env) rawProject() []byte {
	_, b := e.do("GET", "/api/project", nil, nil)
	return b
}

func TestHybridSecondOpinion(t *testing.T) {
	e, loc, cl := hybridEnv(t)
	var out struct {
		Local, Cloud side
		Compare      Compare
	}
	if code := e.json("POST", "/api/ai/review2", map[string]any{"code": "5.6", "text": "Текст."}, &out); code != 200 {
		t.Fatalf("%d", code)
	}
	if loc.count() != 1 || cl.count() != 1 {
		t.Fatalf("обидві моделі мали отримати запит: %d %d", loc.count(), cl.count())
	}
	if out.Local.Review == nil || out.Cloud.Review == nil || len(out.Compare.OnlyLocal) != 1 || out.Compare.OnlyLocal[0] != "5.3.1" || len(out.Compare.OnlyCloud) != 1 || out.Compare.OnlyCloud[0] != "5.3.2" || len(out.Compare.CommonRisks) != 0 || out.Compare.VerdictsDiffer {
		t.Fatalf("%+v", out)
	}
	// одна модель впала — друга все одно показується
	cl.fail.Store(true)
	out.Cloud, out.Local = side{}, side{}
	if code := e.json("POST", "/api/ai/review2", map[string]any{"code": "5.6", "text": "Текст."}, &out); code != 200 || out.Local.Review == nil || out.Cloud.Error == "" {
		t.Fatalf("%d %+v", code, out)
	}
	// обидві впали
	loc.fail.Store(true)
	if code := e.json("POST", "/api/ai/review2", map[string]any{"code": "5.6", "text": "Текст."}, nil); code != 502 {
		t.Fatalf("%d", code)
	}
	// закріплення за локальною забороняє другу думку з хмари
	loc.fail.Store(false)
	cl.fail.Store(false)
	e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"review": "local"}}, nil)
	n := cl.count()
	if code := e.json("POST", "/api/ai/review2", map[string]any{"code": "5.6", "text": "Текст."}, nil); code != 422 || cl.count() != n {
		t.Fatalf("%d", code)
	}
}

func TestHybridValidationAndReadiness(t *testing.T) {
	e := newEnv(t)
	if code := e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"nope": "local"}}, nil); code != 422 {
		t.Fatalf("невідоме завдання: %d", code)
	}
	if code := e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"review": "moon"}}, nil); code != 422 {
		t.Fatalf("невідомий профіль: %d", code)
	}
	if code := e.json("PUT", "/api/settings/hybrid", map[string]any{"routing": map[string]string{"review": "cloud"}}, nil); code != 422 {
		t.Fatalf("хмара без ключа й згоди: %d", code)
	}
	// друга думка без хмари
	e.newProject()
	if code := e.json("POST", "/api/ai/review2", map[string]any{"code": "5.6", "text": "Текст."}, nil); code != 422 {
		t.Fatalf("друга думка без профілів: %d", code)
	}
	// ролі: гарант міняє розподіл, експерт — ні
	e.asRole(project.RoleExpert, "Експерт")
	if code := e.json("PUT", "/api/settings/hybrid", map[string]any{"fallback": true}, nil); code != 403 {
		t.Fatalf("експерт: %d", code)
	}
}
