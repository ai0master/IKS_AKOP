package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"akop/internal/project"
)

// FactCheck — результат перевірки, чи підтверджує документ твердження.
type FactCheck struct {
	Verdict string `json:"verdict"`
	Quote   string `json:"quote"`
	Note    string `json:"note"`
	Page    int    `json:"page"` // сторінка уривка з цитатою (0 — невідомо)
}

var factSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []string{project.VerdictSupports, project.VerdictPartial, project.VerdictNotFound, project.VerdictContradicts}},
		"quote":   map[string]any{"type": "string"},
		"note":    map[string]any{"type": "string"},
		"used":    map[string]any{"type": "integer"},
	},
	"required": []string{"verdict", "quote", "note", "used"},
}

const systemFact = `Ти — помічник гаранта освітньої програми. Перевіряєш, чи наданий документ (уривки) підтверджує конкретне твердження з самооцінки.
Правила:
1. Спирайся ЛИШЕ на уривки. Нічого не домислюй і не використовуй зовнішні знання.
2. verdict: SUPPORTS — уривки прямо підтверджують усе твердження (включно з числами й датами); PARTIAL — підтверджують лише частину або неточно; NOT_FOUND — у уривках цього немає; CONTRADICTS — уривки суперечать твердженню.
3. quote — ДОСЛІВНА цитата з уривка (до 250 символів), що підтверджує або спростовує твердження; без змін, без пропусків і без перефразування. Якщо цитати немає — порожній рядок.
4. note — одне-два речення: що саме збігається чи не збігається (числа, дати, назви).
5. used — номер уривка, з якого взято цитату (0, якщо немає).
Відповідай лише JSON-об'єктом із полями verdict, quote, note, used.`

// CheckFact просить модель оцінити, чи уривки документа підтверджують твердження.
// Цитату, якої немає дослівно в уривках, відкидаємо, а вердикт SUPPORTS без перевіреної цитати знижуємо до PARTIAL.
func (c *Client) CheckFact(ctx context.Context, model, claim string, ex []Excerpt) (*FactCheck, error) {
	if strings.TrimSpace(claim) == "" {
		return nil, errors.New("твердження порожнє")
	}
	if len(ex) == 0 {
		return &FactCheck{Verdict: project.VerdictNotFound, Note: "У тексті документа не знайдено уривків, пов’язаних із цим твердженням."}, nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Твердження: %s\n\nУривки документа:\n", claim)
	for i, e := range ex {
		fmt.Fprintf(&sb, "\n[%d]", i+1)
		if e.Page > 0 {
			fmt.Fprintf(&sb, " (с. %d)", e.Page)
		}
		fmt.Fprintf(&sb, "\n%s\n", e.Text)
	}
	var raw struct {
		Verdict string `json:"verdict"`
		Quote   string `json:"quote"`
		Note    string `json:"note"`
		Used    int    `json:"used"`
	}
	if err := c.ChatJSON(ctx, model, systemFact, sb.String(), factSchema, &raw); err != nil {
		return nil, err
	}
	switch raw.Verdict {
	case project.VerdictSupports, project.VerdictPartial, project.VerdictNotFound, project.VerdictContradicts:
	default:
		return nil, fmt.Errorf("%w: невідомий verdict %q", ErrBadJSON, raw.Verdict)
	}
	fc := &FactCheck{Verdict: raw.Verdict, Note: strings.TrimSpace(raw.Note)}
	q := strings.TrimSpace(raw.Quote)
	if q != "" {
		found := -1
		nq := squash(q)
		if raw.Used >= 1 && raw.Used <= len(ex) && strings.Contains(squash(ex[raw.Used-1].Text), nq) {
			found = raw.Used - 1
		}
		for i := 0; found < 0 && i < len(ex); i++ {
			if strings.Contains(squash(ex[i].Text), nq) {
				found = i
			}
		}
		if found >= 0 {
			if utf8.RuneCountInString(q) > 300 {
				q = string([]rune(q)[:300]) + "…"
			}
			fc.Quote, fc.Page = q, ex[found].Page
		}
	}
	if fc.Quote == "" && (fc.Verdict == project.VerdictSupports) {
		fc.Verdict = project.VerdictPartial
		fc.Note = strings.TrimSpace("Цитату, наведену моделлю, не вдалося знайти в тексті документа — перевірте вручну. " + fc.Note)
	}
	return fc, nil
}

// squash прибирає розбіжності в пробілах, регістрі та лапках, щоб порівнювати цитату з текстом.
func squash(s string) string {
	r := strings.NewReplacer("«", "\"", "»", "\"", "“", "\"", "”", "\"", "’", "'", "ʼ", "'", "–", "-", "—", "-")
	return strings.ToLower(strings.Join(strings.Fields(r.Replace(s)), " "))
}
