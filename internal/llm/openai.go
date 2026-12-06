package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultOpenAIURL — типова адреса локального сервера Jan.
const DefaultOpenAIURL = "http://127.0.0.1:1337/v1"

// DefaultCloudURL — адреса хмарного API OpenAI.
const DefaultCloudURL = "https://api.openai.com/v1"

// OpenAI — бекенд для будь-якого OpenAI-сумісного сервера (Jan, LM Studio, llama.cpp server…).
type OpenAI struct {
	BaseURL string // що закінчується на /v1
	APIKey  string
	HTTP    *http.Client
	tier    atomic.Int32 // індекс форми запиту, що спрацювала останньою
	// Cloud — справжній хмарний API (OpenAI): сувора JSON-схема, без «драбини» запасних форм
	// (кожен запит платний і передає дані назовні), без temperature для моделей, що її не приймають.
	Cloud bool
}

// NormalizeOpenAIURL додає /v1, якщо адресу вказано без шляху.
func NormalizeOpenAIURL(raw string) string {
	raw = strings.TrimRight(strings.TrimSpace(raw), "/")
	if raw == "" {
		return DefaultOpenAIURL
	}
	if u, err := url.Parse(raw); err == nil && (u.Path == "" || u.Path == "/") {
		return raw + "/v1"
	}
	return raw
}

// NewOpenAI створює бекенд.
func NewOpenAI(baseURL, apiKey string) *OpenAI {
	return &OpenAI{BaseURL: NormalizeOpenAIURL(baseURL), APIKey: strings.TrimSpace(apiKey), HTTP: newHTTP()}
}

// NewOpenAICloud створює бекенд для хмарного OpenAI API.
func NewOpenAICloud(baseURL, apiKey string) *OpenAI {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultCloudURL
	}
	c := NewOpenAI(baseURL, apiKey)
	c.Cloud = true
	return c
}

var nonChatModel = regexp.MustCompile(`(?i)embed|tts|whisper|dall-e|moderation|audio|realtime|transcribe|image|search|davinci|babbage|instruct|computer-use|codex`)
var chatModel = regexp.MustCompile(`(?i)^(gpt-|chatgpt-|o\d)`)

// noTemperature: моделі «міркування» (o-серія, gpt-5) приймають лише типове значення temperature.
func noTemperature(model string) bool {
	m := strings.ToLower(model)
	return regexp.MustCompile(`^(o\d|gpt-5)`).MatchString(m)
}

// Status перевіряє сервер і повертає список моделей (GET /models).
func (c *OpenAI) Status(ctx context.Context) Status {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var r struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := getJSON(ctx, c.HTTP, c.BaseURL+"/models", c.APIKey, &r); err != nil {
		var he httpStatusError
		if c.Cloud {
			if errors.As(err, &he) && (he == 401 || he == 403) {
				return Status{Provider: "openai", Running: true, Error: "OpenAI відхилив ключ API: перевірте ключ (platform.openai.com → API keys)."}
			}
			return Status{Provider: "openai", Error: "Немає зв'язку з " + c.BaseURL + ": перевірте інтернет, проксі чи брандмауер."}
		}
		if errors.As(err, &he) && (he == 401 || he == 403) {
			return Status{Provider: "openai", Running: true, Error: "Сервер відхилив ключ API. У Jan: Settings → Local API Server → API Key; той самий ключ впишіть тут."}
		}
		return Status{Provider: "openai", Error: "Сервер не відповідає за адресою " + c.BaseURL + ". У Jan: Settings → Local API Server → Start Server."}
	}
	st := Status{Provider: "openai", Running: true}
	for _, m := range r.Data {
		if c.Cloud && (!chatModel.MatchString(m.ID) || nonChatModel.MatchString(m.ID)) {
			continue // у списку OpenAI багато моделей не для чату (ембединги, звук, зображення)
		}
		st.Models = append(st.Models, m.ID)
	}
	if c.Cloud {
		sort.Strings(st.Models)
	}
	return st
}

type openaiReq struct {
	Model          string         `json:"model"`
	Messages       []Message      `json:"messages"`
	Stream         bool           `json:"stream"`
	Temperature    *float64       `json:"temperature,omitempty"`
	ResponseFormat map[string]any `json:"response_format,omitempty"`
}

type apiError struct {
	status int
	msg    string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("сервер моделей: %s (HTTP %d)", e.msg, e.status)
}

var errAuth = errors.New("сервер відхилив ключ API: перевірте його в «Налаштуваннях»")

// tier — спосіб сформувати запит. Деякі збірки Jan/llama.cpp миттєво обривають з'єднання (EOF)
// на певні комбінації повідомлень; застосунок послідовно пробує запасні форми й запам'ятовує робочу.
type tier struct {
	name  string
	rf    bool // просити структурований вивід через response_format
	shape int
}

const (
	shapeOrig  = iota // повідомлення як є
	shapeFold1        // system «Відповідай коротко.», справжні інструкції — у повідомленні user
	shapeFold2        // те саме із system «Відповідай JSON.»
	shapePad          // як є, але з переведенням рядка наприкінці
)

var tiers = []tier{
	{"стандартний", true, shapeOrig},
	{"без response_format (схема в тексті)", false, shapeOrig},
	{"інструкції в повідомленні user (system «Відповідай коротко.»)", false, shapeFold1},
	{"інструкції в повідомленні user (system «Відповідай JSON.»)", false, shapeFold2},
	{"із додатковим переведенням рядка", false, shapePad},
}

func applyShape(msgs []Message, shape int) ([]Message, bool) {
	out := append([]Message(nil), msgs...)
	switch shape {
	case shapeFold1, shapeFold2:
		if len(out) < 2 || out[0].Role != "system" {
			return msgs, false
		}
		sys := "Відповідай коротко."
		if shape == shapeFold2 {
			sys = "Відповідай JSON."
		}
		out[1].Content = out[0].Content + "\n\n" + out[1].Content
		out[0].Content = sys
		return out, true
	case shapePad:
		out[len(out)-1].Content += "\n"
		return out, true
	}
	return msgs, shape == shapeOrig
}

// Mode — опис режиму запитів, що спрацював останнім.
func (c *OpenAI) Mode() string { return tiers[int(c.tier.Load())].name }

// Chat виконує /chat/completions, перебираючи форми запиту (див. tiers), поки сервер не відповість.
func (c *OpenAI) Chat(ctx context.Context, model string, msgs []Message, schema any) (string, error) {
	if c.Cloud {
		return c.chatCloud(ctx, model, msgs, schema)
	}
	start := int(c.tier.Load())
	var firstErr, lastErr error
	for k := 0; k < len(tiers); k++ {
		i := (start + k) % len(tiers)
		t := tiers[i]
		if t.rf && schema == nil {
			continue
		}
		prompt := msgs
		if schema != nil && !t.rf {
			prompt = withSchemaInPrompt(msgs, schema)
		}
		prompt, changed := applyShape(prompt, t.shape)
		if !changed {
			continue
		}
		var rf map[string]any
		if t.rf {
			rf = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true, "schema": schema}}
		}
		out, err := c.do(ctx, model, prompt, rf)
		if err == nil {
			c.tier.Store(int32(i))
			return out, nil
		}
		var ae *apiError
		if errors.As(err, &ae) && modelMissing(ae) {
			return "", fmt.Errorf("модель %q недоступна на сервері. Завантажте її в Jan (Hub) і запустіть, або виберіть іншу в «Налаштуваннях»", model)
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if errors.Is(err, errAuth) {
			return "", err
		}
		if firstErr == nil {
			firstErr = err
		}
		lastErr = err
	}
	if lastErr == nil {
		return "", errors.New("сервер моделей: жодна форма запиту не підійшла")
	}
	if firstErr != lastErr {
		return "", fmt.Errorf("%v; запасні форми запиту теж невдалі, остання помилка: %w", firstErr, lastErr)
	}
	return "", lastErr
}

// chatCloud: сувора JSON-схема; якщо API її не прийняв (400) — один запасний запит зі схемою в тексті.
func (c *OpenAI) chatCloud(ctx context.Context, model string, msgs []Message, schema any) (string, error) {
	var rf map[string]any
	if schema != nil {
		rf = map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "answer", "strict": true, "schema": Strictify(schema)}}
	}
	out, err := c.do(ctx, model, msgs, rf)
	var ae *apiError
	if err != nil && schema != nil && errors.As(err, &ae) && ae.status == 400 && !modelMissing(ae) {
		first := err
		out, err = c.do(ctx, model, withSchemaInPrompt(msgs, schema), nil)
		if err != nil {
			return "", fmt.Errorf("%v; запасний запит теж невдалий: %w", first, err)
		}
	}
	if errors.As(err, &ae) {
		switch {
		case modelMissing(ae):
			return "", fmt.Errorf("модель %q недоступна для вашого ключа OpenAI: оберіть іншу в «Налаштуваннях»", model)
		case ae.status == 429:
			return "", fmt.Errorf("OpenAI: перевищено ліміт запитів або вичерпано кошти на рахунку (%s)", ae.msg)
		}
	}
	return out, err
}

// Strictify готує JSON-схему до strict-режиму OpenAI: у кожному об'єкті additionalProperties=false
// і всі властивості обов'язкові.
func Strictify(v any) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t)+2)
		for k, x := range t {
			out[k] = Strictify(x)
		}
		if props, ok := out["properties"].(map[string]any); ok {
			keys := make([]string, 0, len(props))
			for k := range props {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			out["required"] = keys
			out["additionalProperties"] = false
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = Strictify(x)
		}
		return out
	}
	return v
}

func withSchemaInPrompt(msgs []Message, schema any) []Message {
	sb, _ := json.Marshal(schema)
	alt := append([]Message(nil), msgs...)
	alt[0].Content += "\nВідповідай ЛИШЕ одним JSON-об'єктом за такою JSON Schema, без жодного іншого тексту:\n" + string(sb)
	return alt
}

func modelMissing(e *apiError) bool {
	m := strings.ToLower(e.msg)
	return e.status == 404 || strings.Contains(m, "model") && (strings.Contains(m, "not found") || strings.Contains(m, "not loaded") || strings.Contains(m, "does not exist"))
}

func (c *OpenAI) do(ctx context.Context, model string, msgs []Message, rf map[string]any) (string, error) {
	temp := 0.2
	req0 := openaiReq{Model: model, Messages: msgs, Temperature: &temp, ResponseFormat: rf}
	if c.Cloud && noTemperature(model) {
		req0.Temperature = nil
	}
	body := asciiJSON(req0)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	t0 := time.Now()
	resp, err := c.HTTP.Do(req)
	if err != nil && ctx.Err() == nil && time.Since(t0) > 200*time.Millisecond {
		// обрив після помітного часу (бекенд міг перезапускатись): коротка пауза й один повтор.
		// Миттєві обриви детерміновані (сервер відкидає саме цей запит) — їх лікує зміна форми запиту.
		select {
		case <-time.After(1500 * time.Millisecond):
		case <-ctx.Done():
		}
		req2, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
		req2.Header = req.Header.Clone()
		resp, err = c.HTTP.Do(req2)
	}
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("сервер моделей недоступний (%s): %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != 200 {
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return "", errAuth
		}
		ae := &apiError{resp.StatusCode, errMessage(raw)}
		if c.Cloud && resp.StatusCode == 400 && req0.Temperature != nil && strings.Contains(strings.ToLower(ae.msg), "temperature") {
			req0.Temperature = nil
			body = asciiJSON(req0)
			req3, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
			req3.Header = req.Header.Clone()
			resp3, err3 := c.HTTP.Do(req3)
			if err3 != nil {
				return "", fmt.Errorf("сервер моделей недоступний (%s): %w", c.BaseURL, err3)
			}
			defer resp3.Body.Close()
			raw, _ = io.ReadAll(io.LimitReader(resp3.Body, 16<<20))
			if resp3.StatusCode != 200 {
				return "", &apiError{resp3.StatusCode, errMessage(raw)}
			}
			return parseChat(raw)
		}
		return "", ae
	}
	return parseChat(raw)
}

func parseChat(raw []byte) (string, error) {
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &r); err != nil || len(r.Choices) == 0 {
		return "", fmt.Errorf("%w: некоректна відповідь сервера", ErrBadJSON)
	}
	return r.Choices[0].Message.Content, nil
}

// errMessage дістає текст помилки з {"error":"..."} або {"error":{"message":"..."}}.
func errMessage(raw []byte) string {
	var e struct {
		Error json.RawMessage `json:"error"`
		Msg   string          `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil {
		var s string
		if json.Unmarshal(e.Error, &s) == nil && s != "" {
			return s
		}
		var o struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(e.Error, &o) == nil && o.Message != "" {
			return o.Message
		}
		if e.Msg != "" {
			return e.Msg
		}
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}

// asciiJSON серіалізує значення в JSON, де всі не-ASCII символи записано як \uXXXX.
// Тіло запиту стає чистим ASCII: сервер, що ріже або аналізує тіло за байтами
// (прокси Jan, схоже, обривається на кирилиці), не може зачепити середину символу.
func asciiJSON(v any) []byte {
	raw, _ := json.Marshal(v)
	var b bytes.Buffer
	b.Grow(len(raw) + len(raw)/2)
	for _, r := range string(raw) {
		switch {
		case r < 0x80:
			b.WriteByte(byte(r))
		case r < 0x10000:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xD800+(r>>10), 0xDC00+(r&0x3FF))
		}
	}
	return b.Bytes()
}
