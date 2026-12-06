// Package llm — клієнти локальних мовних моделей (Jan/OpenAI-сумісні сервери та Ollama)
// і AI-помічник гаранта.
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"akop/internal/framework"
	"akop/internal/guide"
)

// Message — повідомлення чату.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Status — стан сервера моделей.
type Status struct {
	Provider string   `json:"provider"`
	Running  bool     `json:"running"`
	Version  string   `json:"version,omitempty"`
	Models   []string `json:"models"`
	Error    string   `json:"error,omitempty"`
}

// Backend — конкретний сервер моделей.
type Backend interface {
	Status(ctx context.Context) Status
	// Chat повертає текст відповіді; schema (JSON Schema) просить структуровану відповідь.
	Chat(ctx context.Context, model string, msgs []Message, schema any) (string, error)
}

// Client — AI-помічник поверх будь-якого Backend.
type Client struct{ B Backend }

// New створює клієнт.
func New(b Backend) *Client { return &Client{B: b} }

// Status перевіряє сервер і список моделей.
func (c *Client) Status(ctx context.Context) Status { return c.B.Status(ctx) }

// ErrBadJSON — модель повернула невалідний JSON.
var ErrBadJSON = errors.New("модель повернула невалідну відповідь")

var (
	thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)
	fenceRe = regexp.MustCompile("(?s)^```[a-zA-Z]*\\s*(.*?)\\s*```$")
)

// cleanJSON прибирає «міркування» моделей, огорожі коду й текст навколо JSON-об'єкта.
func cleanJSON(s string) string {
	s = thinkRe.ReplaceAllString(s, "")
	if i := strings.Index(s, "</think>"); i >= 0 { // модель обірвала відкриваючий тег
		s = s[i+len("</think>"):]
	}
	s = strings.TrimSpace(s)
	if m := fenceRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if !strings.HasPrefix(s, "{") {
		if a, b := strings.Index(s, "{"), strings.LastIndex(s, "}"); a >= 0 && b > a {
			s = s[a : b+1]
		}
	}
	return s
}

// ChatJSON викликає модель із вимогою відповіді за JSON-схемою і розбирає її в out.
// При невалідному JSON робить один повтор із нагадуванням.
func (c *Client) ChatJSON(ctx context.Context, model, system, user string, schema any, out any) error {
	msgs := []Message{{"system", system}, {"user", user}}
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		content, err := c.B.Chat(ctx, model, msgs, schema)
		if err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(cleanJSON(content)), out); err == nil {
			return nil
		} else {
			lastErr = err
		}
		msgs = append(msgs, Message{"assistant", content}, Message{"user", "Поверни лише валідний JSON за схемою, без пояснень."})
	}
	return fmt.Errorf("%w: %v", ErrBadJSON, lastErr)
}

// Issue — зауваження до тексту.
type Issue struct {
	Severity string `json:"severity"` // CRITICAL, MINOR, INFO
	Message  string `json:"message"`
}

// Review — результат перевірки тексту поля.
type Review struct {
	Verdict     string   `json:"verdict"` // OK, NEEDS_WORK
	Issues      []Issue  `json:"issues"`
	Missing     []string `json:"missing"`
	Suggestions []string `json:"suggestions"`
	Risks       []Risk   `json:"risks"` // ознаки суттєвих недоліків із Переліку НАЗЯВО (лише відомі коди)
}

// Risk — ймовірна ознака суттєвого недоліку з Переліку: код, його суть і чому модель так вважає.
type Risk struct {
	Code   string `json:"code"`
	Text   string `json:"text"` // суть недоліку (підставляється із довідника, не від моделі)
	Reason string `json:"reason"`
}

var reviewSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []string{"OK", "NEEDS_WORK"}},
		"issues": map[string]any{"type": "array", "items": map[string]any{"type": "object",
			"properties": map[string]any{
				"severity": map[string]any{"type": "string", "enum": []string{"CRITICAL", "MINOR", "INFO"}},
				"message":  map[string]any{"type": "string"}},
			"required": []string{"severity", "message"}}},
		"missing":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"suggestions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"risks": map[string]any{"type": "array", "items": map[string]any{"type": "object",
			"properties": map[string]any{
				"code":   map[string]any{"type": "string"},
				"reason": map[string]any{"type": "string"}},
			"required": []string{"code", "reason"}}},
	},
	"required": []string{"verdict", "issues", "missing", "suggestions", "risks"},
}

// ReviewAnswer просить модель оцінити текст поля. Для порожнього тексту модель не викликається.
func (c *Client) ReviewAnswer(ctx context.Context, model string, n framework.Node, text string) (*Review, error) {
	if strings.TrimSpace(text) == "" {
		return nil, errors.New("текст порожній: нічого перевіряти")
	}
	system, user := ReviewPrompt(n, text)
	var r Review
	if err := c.ChatJSON(ctx, model, system, user, reviewSchema, &r); err != nil {
		return nil, err
	}
	if r.Verdict != "OK" && r.Verdict != "NEEDS_WORK" {
		return nil, fmt.Errorf("%w: невідомий verdict %q", ErrBadJSON, r.Verdict)
	}
	for i := range r.Issues {
		switch r.Issues[i].Severity {
		case "CRITICAL", "MINOR", "INFO":
		default:
			r.Issues[i].Severity = "INFO"
		}
	}
	// Ризики лише з відомих кодів поля; суть недоліку беремо з довідника, а не від моделі.
	known := guide.For(n.Code).DrawbackCodes()
	var risks []Risk
	seen := map[string]bool{}
	for _, k := range r.Risks {
		code := strings.TrimSpace(k.Code)
		if t, ok := known[code]; ok && !seen[code] {
			seen[code] = true
			risks = append(risks, Risk{Code: code, Text: t, Reason: strings.TrimSpace(k.Reason)})
		}
	}
	r.Risks = risks
	return &r, nil
}

// Outline — запропонована структура відповіді.
type Outline struct {
	Points []string `json:"points"`
}

var outlineSchema = map[string]any{
	"type":       "object",
	"properties": map[string]any{"points": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}},
	"required":   []string{"points"},
}

// SuggestOutline повертає план відповіді для підкритерію.
func (c *Client) SuggestOutline(ctx context.Context, model string, n framework.Node) (*Outline, error) {
	system, user := OutlinePrompt(n)
	var o Outline
	if err := c.ChatJSON(ctx, model, system, user, outlineSchema, &o); err != nil {
		return nil, err
	}
	if len(o.Points) == 0 {
		return nil, fmt.Errorf("%w: порожній план", ErrBadJSON)
	}
	return &o, nil
}

// Moder — бекенд, що повідомляє, у якому режимі запитів він працює.
type Moder interface{ Mode() string }

// Probe — результат діагностичного запиту до моделі.
type Probe struct {
	OK     bool   `json:"ok"`
	Millis int64  `json:"millis"`
	Text   string `json:"text,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Diagnose виконує три короткі запити: звичайний, повторний звичайний (стабільність сервера)
// і структурований (як у реальній роботі). Помилка одного кроку не зупиняє наступні.
func (c *Client) Diagnose(ctx context.Context, model string) (plain, repeat, structured Probe) {
	run := func(fn func() (string, error)) Probe {
		t0 := time.Now()
		txt, err := fn()
		p := Probe{Millis: time.Since(t0).Milliseconds()}
		if err != nil {
			p.Error = err.Error()
			return p
		}
		p.OK, p.Text = true, strings.TrimSpace(thinkRe.ReplaceAllString(txt, ""))
		return p
	}
	ping := func() (string, error) {
		return c.B.Chat(ctx, model, []Message{{"system", "Відповідай коротко."}, {"user", "Напиши одне слово: ок"}}, nil)
	}
	plain = run(ping)
	repeat = run(ping)
	schema := map[string]any{"type": "object", "properties": map[string]any{"ok": map[string]any{"type": "boolean"}}, "required": []string{"ok"}}
	structured = run(func() (string, error) {
		var out struct {
			Ok bool `json:"ok"`
		}
		return "", c.ChatJSON(ctx, model, "Відповідай JSON-об'єктом.", "Поверни ok=true", schema, &out)
	})
	return plain, repeat, structured
}
