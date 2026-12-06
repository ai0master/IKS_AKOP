package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func cloudServer(t *testing.T, rejectSchema bool, bodies *[]map[string]any) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"bad key"}}`))
			return
		}
		w.Write([]byte(`{"data":[{"id":"text-embedding-3-small"},{"id":"gpt-4o-mini"},{"id":"whisper-1"},{"id":"gpt-4o"},{"id":"dall-e-3"},{"id":"o3-mini"},{"id":"gpt-4o-audio-preview"}]}`))
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		*bodies = append(*bodies, m)
		if _, ok := m["response_format"]; ok && rejectSchema {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"Invalid schema for response_format"}}`))
			return
		}
		if _, ok := m["temperature"]; ok && strings.HasPrefix(m["model"].(string), "o3") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"Unsupported value: 'temperature' does not support 0.2"}}`))
			return
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"{\"ok\":true}"}}]}`))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestCloudStatusFiltersModels(t *testing.T) {
	var bodies []map[string]any
	srv := cloudServer(t, false, &bodies)
	st := NewOpenAICloud(srv.URL+"/v1", "sk-test").Status(context.Background())
	if !st.Running || len(st.Models) != 3 || st.Models[0] != "gpt-4o" || st.Models[1] != "gpt-4o-mini" || st.Models[2] != "o3-mini" {
		t.Fatalf("%+v", st)
	}
	bad := NewOpenAICloud(srv.URL+"/v1", "wrong").Status(context.Background())
	if bad.Error == "" || !strings.Contains(bad.Error, "OpenAI") {
		t.Fatalf("%+v", bad)
	}
}

func TestCloudStrictSchemaAndFallback(t *testing.T) {
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}, "n": map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "string"}}}}}
	var bodies []map[string]any
	srv := cloudServer(t, false, &bodies)
	c := New(NewOpenAICloud(srv.URL+"/v1", "sk-test"))
	var out struct{ Ok bool }
	if err := c.ChatJSON(context.Background(), "gpt-4o-mini", "s", "u", schema, &out); err != nil || !out.Ok {
		t.Fatal(err, out)
	}
	if len(bodies) != 1 {
		t.Fatalf("очікувався один запит, було %d", len(bodies))
	}
	rf := bodies[0]["response_format"].(map[string]any)["json_schema"].(map[string]any)
	sc := rf["schema"].(map[string]any)
	if sc["additionalProperties"] != false {
		t.Fatalf("схема не strict: %v", sc)
	}
	if req := sc["required"].([]any); len(req) != 2 {
		t.Fatalf("required: %v", req)
	}
	if nested := sc["properties"].(map[string]any)["n"].(map[string]any); nested["additionalProperties"] != false {
		t.Fatalf("вкладений об'єкт не strict: %v", nested)
	}

	// API відхилило схему → один запасний запит зі схемою в тексті
	bodies = nil
	srv2 := cloudServer(t, true, &bodies)
	c2 := New(NewOpenAICloud(srv2.URL+"/v1", "sk-test"))
	if err := c2.ChatJSON(context.Background(), "gpt-4o-mini", "s", "u", schema, &out); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("запитів: %d", len(bodies))
	}
	if _, ok := bodies[1]["response_format"]; ok {
		t.Fatal("запасний запит має бути без response_format")
	}
}

func TestCloudTemperatureOmittedForReasoningModels(t *testing.T) {
	var bodies []map[string]any
	srv := cloudServer(t, false, &bodies)
	c := New(NewOpenAICloud(srv.URL+"/v1", "sk-test"))
	if _, err := c.B.Chat(context.Background(), "o3-mini", []Message{{"system", "s"}, {"user", "u"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := bodies[0]["temperature"]; ok {
		t.Fatal("для o3 temperature не надсилається")
	}
	bodies = nil
	if _, err := c.B.Chat(context.Background(), "gpt-4o", []Message{{"system", "s"}, {"user", "u"}}, nil); err != nil {
		t.Fatal(err)
	}
	if bodies[0]["temperature"] != 0.2 {
		t.Fatalf("%v", bodies[0]["temperature"])
	}
}

func TestCloudDoesNotUseFallbackLadder(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.WriteHeader(500)
		w.Write([]byte(`{"error":{"message":"boom"}}`))
	}))
	defer srv.Close()
	c := New(NewOpenAICloud(srv.URL+"/v1", "k"))
	if _, err := c.B.Chat(context.Background(), "gpt-4o", []Message{{"system", "s"}, {"user", "u"}}, nil); err == nil {
		t.Fatal("очікувалась помилка")
	}
	if n != 1 {
		t.Fatalf("у хмару має піти рівно один запит, було %d", n)
	}
}
