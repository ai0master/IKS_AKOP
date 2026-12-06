package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// newHTTP — клієнт без повторного використання з'єднань: локальні сервери (зокрема Jan)
// закривають «прості» keep-alive-з'єднання, і повторне використання дає хибне EOF.
func newHTTP() *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableKeepAlives = true
	return &http.Client{Transport: t}
}

// DefaultOllamaURL — типова адреса Ollama.
const DefaultOllamaURL = "http://127.0.0.1:11434"

// Ollama — бекенд для Ollama (/api/chat).
type Ollama struct {
	BaseURL string
	HTTP    *http.Client
	NumCtx  int
}

// NewOllama створює бекенд Ollama.
func NewOllama(baseURL string) *Ollama {
	if baseURL == "" {
		baseURL = DefaultOllamaURL
	}
	return &Ollama{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: newHTTP(), NumCtx: 8192}
}

// Status перевіряє, чи працює Ollama і які моделі встановлено.
func (c *Ollama) Status(ctx context.Context) Status {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var v struct {
		Version string `json:"version"`
	}
	if err := getJSON(ctx, c.HTTP, c.BaseURL+"/api/version", "", &v); err != nil {
		return Status{Provider: "ollama", Error: "Ollama не відповідає за адресою " + c.BaseURL + ". Встановіть і запустіть Ollama (ollama.com)."}
	}
	st := Status{Provider: "ollama", Running: true, Version: v.Version}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := getJSON(ctx, c.HTTP, c.BaseURL+"/api/tags", "", &tags); err != nil {
		st.Error = "не вдалося отримати список моделей: " + err.Error()
		return st
	}
	for _, m := range tags.Models {
		st.Models = append(st.Models, m.Name)
	}
	return st
}

type httpStatusError int

func (e httpStatusError) Error() string { return fmt.Sprintf("HTTP %d", int(e)) }

func getJSON(ctx context.Context, hc *http.Client, url, bearer string, out any) error {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return httpStatusError(resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out)
}

type ollamaReq struct {
	Model     string         `json:"model"`
	Messages  []Message      `json:"messages"`
	Stream    bool           `json:"stream"`
	Format    any            `json:"format,omitempty"`
	Options   map[string]any `json:"options,omitempty"`
	KeepAlive string         `json:"keep_alive,omitempty"`
}

// Chat виконує запит до /api/chat.
func (c *Ollama) Chat(ctx context.Context, model string, msgs []Message, schema any) (string, error) {
	body, _ := json.Marshal(ollamaReq{Model: model, Messages: msgs, Stream: false, Format: schema,
		Options: map[string]any{"temperature": 0.2, "num_ctx": c.NumCtx}, KeepAlive: "10m"})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/chat", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("Ollama недоступна: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode != 200 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		if strings.Contains(e.Error, "not found") {
			return "", fmt.Errorf("модель %q не встановлено: виконайте `ollama pull %s`", model, model)
		}
		return "", errors.New("Ollama: " + e.Error)
	}
	var r struct {
		Message Message `json:"message"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", fmt.Errorf("%w: %v", ErrBadJSON, err)
	}
	return r.Message.Content, nil
}
