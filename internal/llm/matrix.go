package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// MatrixResult — результат одного діагностичного запиту.
type MatrixResult struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Millis int64  `json:"millis"`
	Error  string `json:"error,omitempty"`
}

// Matrixer — бекенд, що вміє виконати розширену діагностику.
type Matrixer interface {
	Matrix(ctx context.Context, model string) []MatrixResult
}

// Matrix надсилає серію мінімальних запитів (max_tokens=1), що відрізняються одним чинником,
// щоб знайти, на чому саме сервер обриває з'єднання. Запити не повторюються.
func (c *OpenAI) Matrix(ctx context.Context, model string) []MatrixResult {
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}, "required": []string{"ok"}}
	msg := func(sys, user string) []Message {
		if sys == "" {
			return []Message{{"user", user}}
		}
		return []Message{{"system", sys}, {"user", user}}
	}
	body := func(m []Message, extra map[string]any) map[string]any {
		b := map[string]any{"model": model, "messages": m, "stream": false, "max_tokens": 1, "temperature": 0.2}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	type variant struct {
		name  string
		body  map[string]any
		ascii bool // тіло з \uXXXX замість кирилиці
	}
	user := "Напиши одне слово: ок"
	base := variant{name: "БАЗА: system «Відповідай коротко.» + user", body: body(msg("Відповідай коротко.", user), nil)}
	xs := []variant{
		{name: "A. system «Відповідай JSON-об’єктом.» (апостроф U+2019)", body: body(msg("Відповідай JSON-об’єктом.", user), nil)},
		{name: "B. без ролі system", body: body(msg("", user), nil)},
		{name: "C. system «Відповідай JSON.»", body: body(msg("Відповідай JSON.", user), nil)},
		{name: "D. system «Відповідай коротко, у форматі JSON.»", body: body(msg("Відповідай коротко, у форматі JSON.", user), nil)},
		{name: "E. без system, але з «Відповідай коротко.» у тексті user", body: body(msg("", user+". Відповідай коротко."), nil)},
		{name: "F. system «Відповідай JSON-об'єктом.» (ASCII-апостроф, як у застосунку)", body: body(msg("Відповідай JSON-об'єктом.", user), nil)},
		{name: "G. system «Відповідай коротко.» + схема response_format", body: body(msg("Відповідай коротко.", user), map[string]any{"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true, "schema": schema}}})},
		{name: "H. як A, але тіло — чистий ASCII (\\uXXXX)", body: body(msg("Відповідай JSON-об’єктом.", user), nil), ascii: true},
		{name: "I. як B (без system), але тіло — чистий ASCII", body: body(msg("", user), nil), ascii: true},
	}
	out := make([]MatrixResult, 0, 3*len(xs)+1)
	run := func(name string, client *http.Client, b map[string]any, ascii bool) {
		t0 := time.Now()
		r := MatrixResult{Name: name}
		var raw []byte
		if ascii {
			raw = asciiJSON(b)
		} else {
			raw, _ = json.Marshal(b)
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if c.APIKey != "" {
			req.Header.Set("Authorization", "Bearer "+c.APIKey)
		}
		resp, err := client.Do(req)
		if err != nil {
			r.Error = err.Error()
		} else {
			data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			if resp.StatusCode == 200 {
				r.OK = true
			} else {
				r.Error = fmt.Sprintf("HTTP %d: %s", resp.StatusCode, errMessage(data))
			}
		}
		r.Millis = time.Since(t0).Milliseconds()
		out = append(out, r)
	}
	// кожен експериментальний запит — двічі й між базовими: видно, чи збій стабільний і чи живий сервер
	for _, x := range xs {
		if ctx.Err() != nil {
			break
		}
		run(base.name, c.HTTP, base.body, false)
		run(x.name+" — 1-й раз", c.HTTP, x.body, x.ascii)
		run(x.name+" — 2-й раз", c.HTTP, x.body, x.ascii)
	}
	if ctx.Err() == nil {
		run(base.name, c.HTTP, base.body, false)
	}
	return out
}
