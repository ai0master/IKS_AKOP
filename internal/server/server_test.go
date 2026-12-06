package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
	"akop/internal/store"
)

type env struct {
	t   *testing.T
	srv *httptest.Server
	st  *store.Store
	s   *Server
}

func newEnv(t *testing.T) *env {
	t.Helper()
	fw, _ := framework.Load2024()
	st, err := store.Open(t.TempDir(), "PC", fw)
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{"index.html": {Data: []byte("<h1>ui</h1>")}}
	s := New(st, ui, "test")
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return &env{t, ts, st, s}
}

func (e *env) do(method, path string, body any, hdr map[string]string) (int, []byte) {
	e.t.Helper()
	var rd io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		rd = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		rd = bytes.NewReader(j)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	if method != "GET" {
		req.Header.Set("X-Akop", "1")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b
}

func (e *env) json(method, path string, body any, out any) int {
	e.t.Helper()
	code, b := e.do(method, path, body, nil)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			e.t.Fatalf("%s %s: %v: %s", method, path, err, b)
		}
	}
	return code
}

// setState напряму виставляє стан справи (для тестів, що перевіряють не сам перехід).
func (e *env) setState(st string) {
	e.t.Helper()
	if err := e.st.Update(func(p *project.Project, now time.Time) error {
		p.Case.State = st
		return nil
	}); err != nil {
		e.t.Fatal(err)
	}
}

// asRole перемикає роль користувача.
func (e *env) asRole(role, name string) {
	e.t.Helper()
	if code := e.json("PUT", "/api/me", map[string]string{"role": role, "name": name}, nil); code != 200 {
		e.t.Fatalf("роль %s: %d", role, code)
	}
}

func TestStaticAndGuards(t *testing.T) {
	e := newEnv(t)
	if code, b := e.do("GET", "/", nil, nil); code != 200 || !strings.Contains(string(b), "ui") {
		t.Fatalf("%d %s", code, b)
	}
	if code, _ := e.do("GET", "/що-небудь/клієнтський-маршрут", nil, nil); code != 200 {
		t.Fatal("SPA fallback")
	}
	// без службового заголовка зміни забороняються
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/project", strings.NewReader(`{"name":"x","level":"B"}`))
	resp, _ := http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("CSRF: %d", resp.StatusCode)
	}
	// чужий Host (DNS rebinding)
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/project", nil)
	req.Host = "evil.example.com"
	resp, _ = http.DefaultClient.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("Host: %d", resp.StatusCode)
	}
}

func TestFullFlow(t *testing.T) {
	e := newEnv(t)
	var pv projectView
	if e.json("GET", "/api/project", nil, &pv); pv.HasProject {
		t.Fatal("проєкту ще не має бути")
	}
	if code := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "x"}, nil); code != 409 {
		t.Fatalf("без проєкту: %d", code)
	}
	if code := e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, &pv); code != 200 || !pv.HasProject {
		t.Fatalf("create: %d", code)
	}
	if len(pv.Answers) != 74 || pv.Totals.Total != 74 {
		t.Fatalf("полів: %d", len(pv.Answers))
	}
	// текст і лічильник
	var ans struct {
		Answer answerView
	}
	text := strings.Repeat("я", 1501)
	if code := e.json("PUT", "/api/answers/1.1", map[string]string{"text": text}, &ans); code != 200 || !ans.Answer.Status.Over || ans.Answer.Status.Length != 1501 {
		t.Fatalf("%d %+v", code, ans)
	}
	if code := e.json("POST", "/api/answers/1.1/ready", map[string]bool{"ready": true}, nil); code != 422 {
		t.Fatalf("ready понад ліміт: %d", code)
	}
	if code := e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Нормальний текст"}, &ans); code != 200 {
		t.Fatal(code)
	}
	if code := e.json("POST", "/api/answers/1.1/ready", map[string]bool{"ready": true}, &ans); code != 200 || !ans.Answer.Status.Ready {
		t.Fatalf("%d %+v", code, ans)
	}
	if code := e.json("POST", "/api/answers/1.1/mark", map[string]bool{"on": true}, nil); code != 422 {
		t.Fatalf("позначка поза станом «Готово до подання»: %d", code)
	}
	e.setState(project.StateReady)
	if code := e.json("POST", "/api/answers/1.1/mark", map[string]bool{"on": true}, &ans); code != 200 || !ans.Answer.Status.Transfer {
		t.Fatalf("mark: %d", code)
	}
	if code := e.json("PUT", "/api/answers/10.1", map[string]string{"text": "x"}, nil); code != 404 {
		t.Fatalf("PhD-поле для B: %d", code)
	}
	if code := e.json("PUT", "/api/answers/2.1", map[string]string{"text": "abc"}, nil); code != 422 {
		t.Fatalf("число: %d", code)
	}
	// БП-09
	if code := e.json("POST", "/api/case/submission", map[string]string{"ref": "№1"}, nil); code != 422 {
		t.Fatalf("БП-09: %d", code)
	}
	var tr struct {
		Rows     []transferRow
		Done     int
		Total    int
		Complete bool
	}
	e.json("GET", "/api/transfer", nil, &tr)
	if tr.Done != 1 || tr.Total != 74 || tr.Complete {
		t.Fatalf("%+v", tr)
	}
	if tr.Rows[0].Type != "section" || !strings.HasPrefix(tr.Rows[0].Count, "перенесено 1 з ") {
		t.Fatalf("%+v", tr.Rows[0])
	}
}

func TestEvidenceAndExportImport(t *testing.T) {
	e := newEnv(t)
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Текст A"}, nil)
	// файл-доказ
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("file", "Положення.pdf")
	fw.Write([]byte("%PDF-1.4 test"))
	mw.WriteField("title", "Положення про ВЗЯО")
	mw.WriteField("code", "1.1")
	mw.Close()
	code, b := e.do("POST", "/api/evidence/file", buf.Bytes(), map[string]string{"Content-Type": mw.FormDataContentType()})
	if code != 200 {
		t.Fatalf("%d %s", code, b)
	}
	var pv projectView
	json.Unmarshal(b, &pv)
	if len(pv.Project.Case.Evidence) != 1 || len(pv.Project.Case.Links) != 1 {
		t.Fatalf("%+v", pv.Project.Case)
	}
	id := pv.Project.Case.Evidence[0].ID
	if code, b := e.do("GET", "/api/evidence/"+id+"/file", nil, nil); code != 200 || string(b) != "%PDF-1.4 test" {
		t.Fatalf("%d %s", code, b)
	}
	if code := e.json("POST", "/api/evidence/url", map[string]string{"title": "Сайт", "url": "javascript:alert(1)"}, nil); code != 422 {
		t.Fatalf("небезпечне посилання: %d", code)
	}
	if code := e.json("POST", "/api/evidence/url", map[string]string{"title": "Сайт", "url": "https://example.edu.ua/op", "code": "3.1"}, nil); code != 200 {
		t.Fatal(code)
	}
	// експорт → імпорт у другому середовищі як новий проєкт
	code, data := e.do("GET", "/api/export", nil, nil)
	if code != 200 || len(data) < 100 {
		t.Fatalf("%d", code)
	}
	e2 := newEnv(t)
	var info struct {
		Token       string
		SameProject bool
		HasLocal    bool
	}
	if code := e2.json("POST", "/api/import", data, &info); code != 200 || info.HasLocal {
		t.Fatalf("%d %+v", code, info)
	}
	var pv2 projectView
	if code := e2.json("POST", "/api/import/replace", map[string]string{"token": info.Token}, &pv2); code != 200 {
		t.Fatal(code)
	}
	if pv2.Answers["1.1"].Text != "Текст A" || len(pv2.Project.Case.Evidence) != 2 {
		t.Fatalf("%+v", pv2.Answers["1.1"])
	}
	if code, b := e2.do("GET", "/api/evidence/"+id+"/file", nil, nil); code != 200 || string(b) != "%PDF-1.4 test" {
		t.Fatalf("файл після імпорту: %d %s", code, b)
	}
	// сміття замість файлу
	if code := e2.json("POST", "/api/import", []byte("garbage"), nil); code != 422 {
		t.Fatalf("%d", code)
	}
}

func TestAIEndpointsJan(t *testing.T) {
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"qwen3-8b"}]}`))
		case "/v1/chat/completions":
			var req struct{ Messages []struct{ Content string } }
			json.NewDecoder(r.Body).Decode(&req)
			content := `{"verdict":"OK","issues":[],"missing":[],"suggestions":["ок"]}`
			if strings.Contains(req.Messages[0].Content, "структуру") {
				content = `{"points":["Висновок","Докази"]}`
			}
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
		}
	}))
	defer llmSrv.Close()
	e := newEnv(t)
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)

	// типові налаштування — Jan
	var set SettingsView
	e.json("GET", "/api/settings", nil, &set)
	if set.Provider != "openai" || set.BaseURL != "http://127.0.0.1:1337/v1" || set.APIKeySet {
		t.Fatalf("%+v", set)
	}
	// без вибраної моделі AI не викликається
	if code := e.json("POST", "/api/ai/review", map[string]any{"code": "1.1", "text": "x"}, nil); code != 502 {
		t.Fatalf("без моделі: %d", code)
	}
	if code := e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": "ftp://x"}, nil); code != 422 {
		t.Fatalf("settings: %d", code)
	}
	if code := e.json("PUT", "/api/settings", map[string]string{"provider": "x", "baseUrl": llmSrv.URL}, nil); code != 422 {
		t.Fatalf("provider: %d", code)
	}
	// неправильний ключ
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL, "apiKey": "wrong", "model": "qwen3-8b"}, &set)
	var st struct {
		ModelInstalled bool
		Status         struct {
			Running bool
			Error   string
		}
	}
	e.json("GET", "/api/ai/status", nil, &st)
	if !strings.Contains(st.Status.Error, "ключ") {
		t.Fatalf("%+v", st)
	}
	// правильний ключ; ключ не повертається в API
	code, raw := e.do("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL, "apiKey": "secret", "model": "qwen3-8b"}, nil)
	if code != 200 || strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), `"apiKeySet":true`) {
		t.Fatalf("%d %s", code, raw)
	}
	// порожній ключ у запиті = не змінювати
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": llmSrv.URL, "model": "qwen3-8b"}, nil)
	st.Status.Error = ""
	e.json("GET", "/api/ai/status", nil, &st)
	if !st.Status.Running || !st.ModelInstalled || st.Status.Error != "" {
		t.Fatalf("%+v", st)
	}
	var rv struct{ Verdict string }
	if code := e.json("POST", "/api/ai/review", map[string]any{"code": "1.1", "text": "Є текст"}, &rv); code != 200 || rv.Verdict != "OK" {
		t.Fatalf("%d %+v", code, rv)
	}
	if code := e.json("POST", "/api/ai/review", map[string]any{"code": "1.1", "text": " "}, nil); code != 502 {
		t.Fatalf("порожній текст: %d", code)
	}
	var o struct{ Points []string }
	if code := e.json("POST", "/api/ai/outline", map[string]any{"code": "1.1"}, &o); code != 200 || len(o.Points) != 2 {
		t.Fatalf("%d %+v", code, o)
	}
	if code := e.json("POST", "/api/ai/review", map[string]any{"code": "99"}, nil); code != 404 {
		t.Fatalf("невідоме поле: %d", code)
	}
	// налаштування (разом із ключем) переживають перезапуск
	s2 := New(e.st, nil, "test")
	if _, got := s2.client(); got.BaseURL != llmSrv.URL || got.APIKey != "secret" || got.Model != "qwen3-8b" {
		t.Fatalf("%+v", got)
	}
	// стерти ключ
	e.json("PUT", "/api/settings", map[string]any{"provider": "openai", "baseUrl": llmSrv.URL, "clearApiKey": true, "model": "qwen3-8b"}, &set)
	if set.APIKeySet {
		t.Fatal("ключ має бути стертий")
	}
}

func TestLegacyOllamaSettingsMigrate(t *testing.T) {
	e := newEnv(t)
	os.WriteFile(filepath.Join(e.st.Dir(), "settings.json"), []byte(`{"ollamaUrl":"http://127.0.0.1:11434","model":"qwen3:8b"}`), 0o600)
	s := New(e.st, nil, "test")
	if _, got := s.client(); got.Provider != "ollama" || got.BaseURL != "http://127.0.0.1:11434" || got.Model != "qwen3:8b" {
		t.Fatalf("%+v", got)
	}
}

func TestTwoProfilesCloudAndLocal(t *testing.T) {
	e := newEnv(t)
	var cloudHits int
	var gotAuth string
	cloud := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cloudHits++
		gotAuth = r.Header.Get("Authorization")
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"data":[{"id":"gpt-4o-mini"},{"id":"whisper-1"}]}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"verdict\":\"OK\",\"issues\":[],\"missing\":[],\"suggestions\":[]}"}}]}`))
	}))
	defer cloud.Close()

	// адреса хмари має бути https
	if code := e.json("PUT", "/api/settings/cloud", map[string]any{"baseUrl": "http://x", "apiKey": "sk-1", "consent": true}, nil); code != 422 {
		t.Fatalf("http-адреса хмари: %d", code)
	}
	// без ключа й згоди хмару увімкнути не можна
	if code := e.json("PUT", "/api/settings/active", map[string]string{"active": "cloud"}, nil); code != 422 {
		t.Fatalf("активація без ключа: %d", code)
	}
	// тестовий сервер — http, тому записуємо адресу напряму у файл налаштувань
	b, _ := json.Marshal(Settings{Provider: "openai", BaseURL: "http://127.0.0.1:1/v1", Model: "local-m", CloudURL: cloud.URL + "/v1", CloudKey: "sk-secret", CloudModel: "gpt-4o-mini"})
	os.WriteFile(filepath.Join(e.st.Dir(), "settings.json"), b, 0o600)
	ns := New(e.st, nil, "test")
	e.s.mu.Lock()
	e.s.set, e.s.llm, e.s.cloud = ns.set, ns.llm, ns.cloud
	e.s.mu.Unlock()

	var v SettingsView
	e.json("GET", "/api/settings", nil, &v)
	if !v.CloudKeySet || v.CloudConsent || v.CloudConfigured || v.Active != "local" {
		t.Fatalf("%+v", v)
	}
	// ключ ніколи не повертається
	_, raw := e.do("GET", "/api/settings", nil, nil)
	if strings.Contains(string(raw), "sk-secret") {
		t.Fatal("ключ хмари витік в інтерфейс")
	}
	// ключ є, згоди немає → активувати не можна
	if code := e.json("PUT", "/api/settings/active", map[string]string{"active": "cloud"}, nil); code != 422 {
		t.Fatalf("активація без згоди: %d", code)
	}
	// згода (https не потрібен для тесту: cloudUrl не змінюємо — передаємо https-адресу, а потім підміняємо файл)
	e.s.mu.Lock()
	e.s.set.CloudConsent = true
	e.s.mu.Unlock()
	if code := e.json("PUT", "/api/settings/active", map[string]string{"active": "cloud"}, &v); code != 200 || v.Active != "cloud" || !v.CloudConfigured {
		t.Fatalf("%d %+v", code, v)
	}

	// стан активного (хмарного) та локального профілів окремо
	var st struct {
		Status struct {
			Running bool
			Models  []string
		}
		Provider, Model, Profile string
		ModelInstalled           bool
	}
	e.json("GET", "/api/ai/status", nil, &st)
	if st.Profile != "cloud" || st.Provider != "cloud" || !st.Status.Running || len(st.Status.Models) != 1 || !st.ModelInstalled {
		t.Fatalf("%+v", st)
	}
	if gotAuth != "Bearer sk-secret" {
		t.Fatalf("auth: %q", gotAuth)
	}
	e.json("GET", "/api/ai/status?profile=local", nil, &st)
	if st.Profile != "local" || st.Status.Running {
		t.Fatalf("локальний профіль має бути недоступний: %+v", st)
	}

	// AI-запит іде в хмару й потрапляє в журнал із позначкою
	e.json("POST", "/api/project", map[string]string{"name": "ІПЗ", "level": "B"}, nil)
	e.json("PUT", "/api/answers/1.1", map[string]string{"text": "Текст для перевірки."}, nil)
	before := cloudHits
	if code := e.json("POST", "/api/ai/review", map[string]string{"code": "1.1"}, nil); code != 200 {
		t.Fatalf("review: %d", code)
	}
	if cloudHits != before+1 {
		t.Fatalf("запит мав піти в хмару: %d → %d", before, cloudHits)
	}
	cloudLogged := false
	for _, l := range e.view().Project.Case.Log {
		if strings.Contains(l.Msg, "хмара OpenAI") {
			cloudLogged = true
		}
	}
	if !cloudLogged {
		t.Fatal("у журналі немає позначки про хмару")
	}

	// стерти ключ → хмара вимикається, активним стає локальний профіль
	e.json("PUT", "/api/settings/cloud", map[string]any{"baseUrl": "https://api.openai.com/v1", "clearApiKey": true, "consent": true, "model": "gpt-4o-mini"}, &v)
	if v.CloudKeySet || v.Active != "local" || v.CloudConfigured {
		t.Fatalf("%+v", v)
	}
	// збереження локальних налаштувань не чіпає хмарні
	e.s.mu.Lock()
	e.s.set.CloudKey = "sk-keep"
	e.s.mu.Unlock()
	e.json("PUT", "/api/settings", map[string]string{"provider": "openai", "baseUrl": "http://127.0.0.1:2/v1", "model": "m2"}, &v)
	if !v.CloudKeySet || v.CloudModel != "gpt-4o-mini" {
		t.Fatalf("локальне збереження зіпсувало хмарні поля: %+v", v)
	}
}

func TestCloudNotReadyMessage(t *testing.T) {
	for _, c := range []struct {
		s    Settings
		want string
	}{
		{Settings{Active: "cloud"}, "ключ"},
		{Settings{Active: "cloud", CloudKey: "k"}, "згода"},
		{Settings{Active: "cloud", CloudKey: "k", CloudConsent: true}, "модель"},
		{Settings{}, "модель"},
	} {
		if err := noModel(c.s); !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v", c.s, err)
		}
	}
}
