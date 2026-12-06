package llm

import (
	"context"
	"strings"
	"testing"

	"akop/internal/framework"
)

type capture struct {
	msgs  []Message
	reply string
}

func (c *capture) Status(context.Context) Status { return Status{Running: true} }
func (c *capture) Chat(_ context.Context, _ string, m []Message, _ any) (string, error) {
	c.msgs = m
	return c.reply, nil
}

func fnode(t *testing.T, code string) framework.Node {
	t.Helper()
	fw, err := framework.Load2024()
	if err != nil {
		t.Fatal(err)
	}
	n, ok := fw.Node(code)
	if !ok {
		t.Fatalf("немає поля %s", code)
	}
	return *n
}

// Запит перевірки містить орієнтири НАЗЯВО, а від моделі приймаються лише відомі коди недоліків.
func TestReviewUsesGuidanceAndFiltersRisks(t *testing.T) {
	b := &capture{reply: `{"verdict":"NEEDS_WORK","issues":[],"missing":["приклади"],"suggestions":[],
		"risks":[{"code":"5.3.2","reason":"немає прикладів"},{"code":"9.9.9","reason":"вигаданий"},{"code":"5.3.2","reason":"дубль"}]}`}
	r, err := New(b).ReviewAnswer(context.Background(), "m", fnode(t, "5.6"), "Конфлікт інтересів розглядає комісія.")
	if err != nil {
		t.Fatal(err)
	}
	sys := b.msgs[0].Content
	for _, want := range []string{"ОРІЄНТИРИ НАЗЯВО", "5.3.1", "5.3.2", "risks"} {
		if !strings.Contains(sys, want) {
			t.Errorf("у системному запиті немає %q", want)
		}
	}
	if len(r.Risks) != 1 || r.Risks[0].Code != "5.3.2" || r.Risks[0].Text == "" {
		t.Fatalf("ризики мають бути відфільтровані й доповнені текстом із довідника: %+v", r.Risks)
	}
}

func TestOutlineDraftComposePrompts(t *testing.T) {
	n := fnode(t, "11.2")
	sys, user := OutlinePrompt(n)
	if !strings.Contains(sys, "SMART") || !strings.Contains(user, "11.2") {
		t.Error("план для розділу 11 має містити SMART")
	}
	sys, _ = DraftPrompt(fnode(t, "7.5"), nil, []Excerpt{{Source: "оп.docx", Text: "пандуси"}})
	if !strings.Contains(sys, "Додатково для цієї чернетки") || !strings.Contains(sys, "Що має бути в описі") {
		t.Error("чернетка має містити орієнтири")
	}
	if strings.Contains(sys, "7.5.1") {
		t.Error("у запиті на чернетку коди недоліків не потрібні")
	}
	_, user = ComposePrompt(fnode(t, "5.6"))
	if !strings.Contains(user, "[ВСТАВТЕ СВОЇ ФАКТИ]") {
		t.Error("у запиті compose має бути місце для фактів")
	}
}
