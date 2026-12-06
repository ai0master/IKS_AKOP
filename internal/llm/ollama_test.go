package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"akop/internal/framework"
)

func node() framework.Node {
	return framework.Node{Code: "1.1", Title: "Відповідність стандарту", Kind: framework.KindField, FieldType: "SHORT", MaxChars: 1500}
}

func fake(t *testing.T, replies []string, calls *int) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/api/version", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"version":"0.9.0"}`)) })
	mux.HandleFunc("/api/tags", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"models":[{"name":"qwen3:8b"},{"name":"bge-m3:latest"}]}`))
	})
	mux.HandleFunc("/api/chat", func(w http.ResponseWriter, r *http.Request) {
		var req ollamaReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if req.Stream || req.Format == nil || req.Options["num_ctx"] == nil {
			t.Errorf("некоректний запит: %+v", req)
		}
		i := *calls
		*calls++
		if req.Model == "відсутня" {
			w.WriteHeader(404)
			w.Write([]byte(`{"error":"model 'відсутня' not found"}`))
			return
		}
		if i >= len(replies) {
			i = len(replies) - 1
		}
		json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"role": "assistant", "content": replies[i]}, "done": true})
	})
	return httptest.NewServer(mux)
}

func TestStatus(t *testing.T) {
	n := 0
	s := fake(t, []string{"{}"}, &n)
	defer s.Close()
	st := New(NewOllama(s.URL)).Status(context.Background())
	if !st.Running || st.Version != "0.9.0" || len(st.Models) != 2 {
		t.Fatalf("%+v", st)
	}
	down := New(NewOllama("http://127.0.0.1:1")).Status(context.Background())
	if down.Running || !strings.Contains(down.Error, "Ollama не відповідає") {
		t.Fatalf("%+v", down)
	}
}

func TestReviewOK(t *testing.T) {
	n := 0
	s := fake(t, []string{`{"verdict":"NEEDS_WORK","issues":[{"severity":"CRITICAL","message":"немає фактів"},{"severity":"???","message":"x"}],"missing":["назва стандарту"],"suggestions":["додайте посилання"]}`}, &n)
	defer s.Close()
	r, err := New(NewOllama(s.URL)).ReviewAnswer(context.Background(), "qwen3:8b", node(), "текст")
	if err != nil {
		t.Fatal(err)
	}
	if r.Verdict != "NEEDS_WORK" || len(r.Issues) != 2 || r.Issues[1].Severity != "INFO" {
		t.Fatalf("%+v", r)
	}
}

func TestRetryOnBadJSON(t *testing.T) {
	n := 0
	s := fake(t, []string{`ось ваш аналіз...`, `{"points":["a","b"]}`}, &n)
	defer s.Close()
	o, err := New(NewOllama(s.URL)).SuggestOutline(context.Background(), "m", node())
	if err != nil || len(o.Points) != 2 || n != 2 {
		t.Fatalf("err=%v o=%+v calls=%d", err, o, n)
	}
}

func TestBadJSONTwice(t *testing.T) {
	n := 0
	s := fake(t, []string{`не json`, `знову не json`}, &n)
	defer s.Close()
	_, err := New(NewOllama(s.URL)).SuggestOutline(context.Background(), "m", node())
	if err == nil || !strings.Contains(err.Error(), "невалідну") {
		t.Fatalf("%v", err)
	}
}

func TestModelMissingMessage(t *testing.T) {
	n := 0
	s := fake(t, []string{"{}"}, &n)
	defer s.Close()
	_, err := New(NewOllama(s.URL)).SuggestOutline(context.Background(), "відсутня", node())
	if err == nil || !strings.Contains(err.Error(), "ollama pull") {
		t.Fatalf("%v", err)
	}
}

func TestEmptyTextNotSent(t *testing.T) {
	n := 0
	s := fake(t, []string{"{}"}, &n)
	defer s.Close()
	if _, err := New(NewOllama(s.URL)).ReviewAnswer(context.Background(), "m", node(), "  "); err == nil || n != 0 {
		t.Fatalf("err=%v calls=%d", err, n)
	}
}

func TestContextCancel(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(2 * time.Second) }))
	defer slow.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := New(NewOllama(slow.URL)).SuggestOutline(ctx, "m", node())
	if err == nil || time.Since(start) > time.Second {
		t.Fatalf("очікувалось скасування: %v (%v)", err, time.Since(start))
	}
}
