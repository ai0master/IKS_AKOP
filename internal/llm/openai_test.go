package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type oaServer struct {
	*httptest.Server
	chatCalls int
	lastReq   map[string]any
	rejectRF  bool
	replies   []string
}

func newOA(t *testing.T, key string, replies ...string) *oaServer {
	t.Helper()
	o := &oaServer{replies: replies}
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if key != "" && r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":"unauthorized"}`))
			return false
		}
		return true
	}
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			w.Write([]byte(`{"object":"list","data":[{"id":"qwen3-8b"},{"id":"gemma-3-4b"}]}`))
		}
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		o.lastReq = req
		i := o.chatCalls
		o.chatCalls++
		if req["model"] == "нема" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"message":"model not found"}}`))
			return
		}
		if _, has := req["response_format"]; has && o.rejectRF {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"response_format is not supported"}}`))
			return
		}
		if i >= len(o.replies) {
			i = len(o.replies) - 1
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"role": "assistant", "content": o.replies[i]}}}})
	})
	o.Server = httptest.NewServer(mux)
	t.Cleanup(o.Close)
	return o
}

func TestOpenAIStatus(t *testing.T) {
	o := newOA(t, "k1", "{}")
	// адреса без /v1 нормалізується
	st := New(NewOpenAI(o.URL, "k1")).Status(context.Background())
	if !st.Running || len(st.Models) != 2 || st.Models[0] != "qwen3-8b" || st.Error != "" {
		t.Fatalf("%+v", st)
	}
	bad := New(NewOpenAI(o.URL, "wrong")).Status(context.Background())
	if !bad.Running || !strings.Contains(bad.Error, "ключ API") {
		t.Fatalf("%+v", bad)
	}
	down := New(NewOpenAI("http://127.0.0.1:1", "")).Status(context.Background())
	if down.Running || !strings.Contains(down.Error, "Start Server") {
		t.Fatalf("%+v", down)
	}
}

func TestNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		"": DefaultOpenAIURL, "http://localhost:1337": "http://localhost:1337/v1", "http://localhost:1337/": "http://localhost:1337/v1",
		"http://localhost:1337/v1/": "http://localhost:1337/v1", "http://h:8000/api/v1": "http://h:8000/api/v1",
	} {
		if got := NormalizeOpenAIURL(in); got != want {
			t.Errorf("%q → %q, очікувалось %q", in, got, want)
		}
	}
}

func TestOpenAIReviewStructuredAndThink(t *testing.T) {
	// модель з «міркуванням» і огорожею коду — типово для Qwen3 та ін.
	reply := "<think>Спершу подумаю…</think>\n```json\n{\"verdict\":\"OK\",\"issues\":[],\"missing\":[],\"suggestions\":[\"ок\"]}\n```"
	o := newOA(t, "k", reply)
	r, err := New(NewOpenAI(o.URL, "k")).ReviewAnswer(context.Background(), "qwen3-8b", node(), "текст")
	if err != nil || r.Verdict != "OK" || len(r.Suggestions) != 1 {
		t.Fatalf("%v %+v", err, r)
	}
	rf, _ := o.lastReq["response_format"].(map[string]any)
	if rf["type"] != "json_schema" || o.lastReq["stream"] != false {
		t.Fatalf("запит: %+v", o.lastReq)
	}
}

func TestOpenAIFallbackWithoutResponseFormat(t *testing.T) {
	o := newOA(t, "", `Ось результат: {"points":["a","b"]}`)
	o.rejectRF = true
	out, err := New(NewOpenAI(o.URL, "")).SuggestOutline(context.Background(), "m", node())
	if err != nil || len(out.Points) != 2 {
		t.Fatalf("%v %+v", err, out)
	}
	if o.chatCalls != 2 {
		t.Fatalf("очікувалось 2 виклики (з і без response_format), було %d", o.chatCalls)
	}
	if _, has := o.lastReq["response_format"]; has {
		t.Fatal("повтор має бути без response_format")
	}
	msgs := o.lastReq["messages"].([]any)
	if !strings.Contains(msgs[0].(map[string]any)["content"].(string), "JSON Schema") {
		t.Fatal("схема має бути в промпті")
	}
}

func TestOpenAIModelMissingAndKey(t *testing.T) {
	o := newOA(t, "k", "{}")
	_, err := New(NewOpenAI(o.URL, "k")).SuggestOutline(context.Background(), "нема", node())
	if err == nil || !strings.Contains(err.Error(), "Jan") || o.chatCalls != 1 {
		t.Fatalf("%v calls=%d", err, o.chatCalls)
	}
	_, err = New(NewOpenAI(o.URL, "bad")).SuggestOutline(context.Background(), "m", node())
	if err == nil || !strings.Contains(err.Error(), "ключ API") {
		t.Fatalf("%v", err)
	}
}

func TestCleanJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1}`:                       `{"a":1}`,
		"<think>x {y}</think>{\"a\":1}": `{"a":1}`,
		"думки без тегу</think>\n{\"a\":1}":   `{"a":1}`,
		"```\n{\"a\":1}\n```":                 `{"a":1}`,
		"Ось: {\"a\":{\"b\":2}} Гарного дня!": `{"a":{"b":2}}`,
	} {
		if got := cleanJSON(in); got != want {
			t.Errorf("%q → %q", in, got)
		}
	}
}

// Сервер, що обриває з'єднання (EOF) на запити з response_format — як спостерігалось з Jan.
func TestOpenAIFallbackOnConnectionDrop(t *testing.T) {
	var withRF, withoutRF int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req map[string]any
		json.NewDecoder(r.Body).Decode(&req)
		if _, has := req["response_format"]; has {
			withRF++
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		withoutRF++
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"points":["a"]}`}}}})
	}))
	defer srv.Close()
	c := New(NewOpenAI(srv.URL, ""))
	for i := 0; i < 2; i++ {
		o, err := c.SuggestOutline(context.Background(), "m", node())
		if err != nil || len(o.Points) != 1 {
			t.Fatalf("виклик %d: %v %+v", i, err, o)
		}
	}
	// перший виклик: спроба зі схемою (з повтором), потім запасна; другий — одразу запасна
	if withRF != 1 || withoutRF != 2 { // перший виклик: стандартна форма (миттєвий обрив) → запасна; другий — одразу запасна
		t.Fatalf("withRF=%d withoutRF=%d", withRF, withoutRF)
	}
}

func TestOpenAIBothFail(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte(`{"error":{"message":"model crashed"}}`))
	}))
	defer srv.Close()
	_, err := New(NewOpenAI(srv.URL, "")).SuggestOutline(context.Background(), "m", node())
	if err == nil || !strings.Contains(err.Error(), "model crashed") || !strings.Contains(err.Error(), "запасні") {
		t.Fatalf("%v", err)
	}
}

func TestDiagnose(t *testing.T) {
	o := newOA(t, "", `{"ok":true}`)
	plain, rep, st := New(NewOpenAI(o.URL, "")).Diagnose(context.Background(), "qwen3-8b")
	if !plain.OK || !rep.OK || !st.OK {
		t.Fatalf("%+v %+v %+v", plain, rep, st)
	}
	_, _, st2 := New(NewOpenAI(o.URL, "")).Diagnose(context.Background(), "нема")
	if st2.OK || st2.Error == "" {
		t.Fatalf("%+v", st2)
	}
}

// Сервер закриває з'єднання після кожної відповіді, але заявляє keep-alive (поведінка, що давала хибний EOF).
func TestOpenAIServerClosesIdleConnections(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"points":["a"]}`}}}})
	}))
	srv.Config.SetKeepAlivesEnabled(true)
	srv.Start()
	defer srv.Close()
	c := New(NewOpenAI(srv.URL, ""))
	for i := 0; i < 4; i++ {
		if _, err := c.SuggestOutline(context.Background(), "m", node()); err != nil {
			t.Fatalf("виклик %d: %v", i, err)
		}
	}
}

// Один обрив із наступним успіхом (бекенд перезапускається) не має ламати запит.
func TestOpenAIRetryOnceOnDrop(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if n == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "ok"}}}})
	}))
	defer srv.Close()
	out, err := NewOpenAI(srv.URL, "").Chat(context.Background(), "m", []Message{{"user", "hi"}}, nil)
	if err != nil || out != "ok" || n != 2 {
		t.Fatalf("%v %q n=%d", err, out, n)
	}
}

func TestMatrix(t *testing.T) {
	// сервер обриває з'єднання, якщо в запиті є «JSON-об» (обидва апострофи) — матриця має це показати
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "JSON-об") {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		var req map[string]any
		json.Unmarshal(b, &req)
		if req["max_tokens"] != float64(1) {
			t.Errorf("max_tokens: %v", req["max_tokens"])
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "о"}}}})
	}))
	defer srv.Close()
	res := NewOpenAI(srv.URL, "").Matrix(context.Background(), "m")
	if len(res) != 28 || n != 28 {
		t.Fatalf("%d результатів, %d запитів", len(res), n)
	}
	for _, r := range res {
		bad := strings.HasPrefix(r.Name, "A.") || strings.HasPrefix(r.Name, "F.")
		if r.OK == bad {
			t.Errorf("%s: ok=%v err=%s", r.Name, r.OK, r.Error)
		}
	}
}

// Сервер миттєво обриває з'єднання, якщо немає system «Відповідай коротко.» (як спостерігалось у Jan):
// застосунок має знайти робочу форму запиту й надалі користуватись нею одразу.
func TestOpenAILadderFindsWorkingShape(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		var req struct {
			Messages []Message `json:"messages"`
			RF       any       `json:"response_format"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if len(req.Messages) < 2 || req.Messages[0].Content != "Відповідай коротко." {
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		if !strings.Contains(req.Messages[1].Content, "Довга інструкція") {
			t.Errorf("інструкція мала перейти в повідомлення user: %q", req.Messages[1].Content)
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": `{"points":["a"]}`}}}})
	}))
	defer srv.Close()
	c := NewOpenAI(srv.URL, "")
	cl := New(c)
	msgs := []Message{{"system", "Довга інструкція системи."}, {"user", "Питання"}}
	for i := 0; i < 2; i++ {
		out, err := cl.B.Chat(context.Background(), "m", msgs, map[string]any{"type": "object"})
		if err != nil || !strings.Contains(out, "points") {
			t.Fatalf("виклик %d: %v %q", i, err, out)
		}
	}
	// 1-й виклик: стандартна, без RF, fold1 (успіх) = 3 запити; 2-й: одразу fold1 = 1 запит
	if n != 4 {
		t.Fatalf("запитів %d, очікувалось 4", n)
	}
	if !strings.Contains(c.Mode(), "Відповідай коротко") {
		t.Fatalf("режим: %s", c.Mode())
	}
}

func TestAsciiJSON(t *testing.T) {
	in := map[string]any{"s": "Відповідай JSON-об’єктом 😀 \"q\" <b>"}
	raw := asciiJSON(in)
	for _, b := range raw {
		if b >= 0x80 {
			t.Fatalf("не-ASCII байт у тілі: %s", raw)
		}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out["s"] != in["s"] {
		t.Fatalf("круговий обмін зламано: %v %v", out, err)
	}
}

// Сервер, що обриває з'єднання, якщо в тілі є байти поза ASCII (як підозрюваний прокси Jan).
func TestOpenAINonASCIIBodySafe(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		calls.Add(1)
		b, _ := io.ReadAll(r.Body)
		for _, c := range b {
			if c >= 0x80 {
				hj, _, _ := w.(http.Hijacker).Hijack()
				hj.Close()
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`)
	}))
	defer srv.Close()
	c := NewOpenAI(srv.URL+"/v1", "")
	out, err := c.Chat(context.Background(), "m", []Message{{"system", "Відповідай JSON-об'єктом."}, {"user", "привіт"}}, nil)
	if err != nil || out == "" {
		t.Fatalf("очікував успіх з першого разу: %v %q", err, out)
	}
	if calls.Load() != 1 {
		t.Fatalf("мало бути 1 запит, було %d", calls.Load())
	}
}

func TestDraftFromSources(t *testing.T) {
	var gotUser string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []Message `json:"messages"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &req)
		for _, m := range req.Messages {
			if m.Role == "user" {
				gotUser = m.Content
			}
		}
		content, _ := json.Marshal(map[string]any{"found": true, "draft": "Роботодавці опитуються щороку. " + strings.Repeat("Довгий текст. ", 400), "missing": []string{"перелік компаній"}, "used": []int{1, 1, 7, 0}})
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": string(content)}}}})
	}))
	defer srv.Close()
	n := node()
	d, err := New(NewOpenAI(srv.URL+"/v1", "")).DraftFromSources(context.Background(), "m", n, []string{"1 Розділ"}, []Excerpt{{Source: "оп.docx", Heading: "Потреби", Text: "Опитування щороку."}})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Found || !strings.HasPrefix(d.Text, "Роботодавці") {
		t.Fatalf("%+v", d)
	}
	if lim := n.Limit(); lim > 0 && (len([]rune(d.Text)) > lim || !d.Clipped) {
		t.Fatalf("не обрізано до ліміту %d: %d", lim, len([]rune(d.Text)))
	}
	if len(d.Used) != 1 || d.Used[0] != 1 {
		t.Fatalf("used має бути відфільтровано: %v", d.Used)
	}
	for _, want := range []string{"[1] (файл «оп.docx», розділ «Потреби»)", "Опитування щороку.", n.Code} {
		if !strings.Contains(gotUser, want) {
			t.Errorf("у запиті немає %q:\n%s", want, gotUser)
		}
	}
	if _, err := New(NewOpenAI(srv.URL+"/v1", "")).DraftFromSources(context.Background(), "m", n, nil, nil); err == nil {
		t.Fatal("без уривків має бути помилка")
	}
}

func TestClipToLimit(t *testing.T) {
	if got := ClipToLimit("Перше речення. Друге речення довше за ліміт", 25); got != "Перше речення." {
		t.Fatalf("%q", got)
	}
	if got := ClipToLimit("слово слово слово", 12); got != "слово слово" {
		t.Fatalf("%q", got)
	}
	if got := ClipToLimit("коротко", 100); got != "коротко" {
		t.Fatal(got)
	}
}

func factServer(t *testing.T, reply map[string]any) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		content, _ := json.Marshal(reply)
		json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": string(content)}}}})
	}))
}

func TestCheckFactQuoteVerified(t *testing.T) {
	ex := []Excerpt{{Text: "Інший абзац.", Page: 1}, {Text: "У 2024 році опитано 12 компаній-партнерів, зокрема ТОВ «Софтсервіс».", Page: 4}}
	srv := factServer(t, map[string]any{"verdict": "SUPPORTS", "quote": "опитано  12 компаній-партнерів", "note": "числа збігаються", "used": 2})
	defer srv.Close()
	fc, err := New(NewOpenAI(srv.URL+"/v1", "")).CheckFact(context.Background(), "m", "Опитано 12 роботодавців", ex)
	if err != nil {
		t.Fatal(err)
	}
	if fc.Verdict != "SUPPORTS" || fc.Page != 4 || fc.Quote == "" {
		t.Fatalf("%+v", fc)
	}
}

func TestCheckFactFabricatedQuoteDowngraded(t *testing.T) {
	ex := []Excerpt{{Text: "У 2024 році опитано 9 компаній.", Page: 2}}
	srv := factServer(t, map[string]any{"verdict": "SUPPORTS", "quote": "опитано 12 компаній-партнерів", "note": "ок", "used": 1})
	defer srv.Close()
	fc, err := New(NewOpenAI(srv.URL+"/v1", "")).CheckFact(context.Background(), "m", "Опитано 12 компаній", ex)
	if err != nil {
		t.Fatal(err)
	}
	if fc.Verdict != "PARTIAL" || fc.Quote != "" || !strings.Contains(fc.Note, "не вдалося знайти") {
		t.Fatalf("вигадану цитату має бути відкинуто: %+v", fc)
	}
}

func TestCheckFactNoExcerptsAndBadVerdict(t *testing.T) {
	fc, err := New(NewOpenAI("http://127.0.0.1:1/v1", "")).CheckFact(context.Background(), "m", "твердження", nil)
	if err != nil || fc.Verdict != "NOT_FOUND" {
		t.Fatalf("без уривків модель не викликається: %+v %v", fc, err)
	}
	srv := factServer(t, map[string]any{"verdict": "МОЖЛИВО", "quote": "", "note": "", "used": 0})
	defer srv.Close()
	if _, err := New(NewOpenAI(srv.URL+"/v1", "")).CheckFact(context.Background(), "m", "т", []Excerpt{{Text: "текст"}}); err == nil {
		t.Fatal("невідомий verdict має бути помилкою")
	}
}
