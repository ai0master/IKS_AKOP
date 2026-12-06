package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"akop/internal/framework"
)

// Excerpt — уривок з файлу ОП, наданий моделі.
type Excerpt struct {
	Source  string // назва файлу
	Heading string
	Page    int // сторінка PDF, 0 — невідомо
	Text    string
}

// Draft — чернетка відповіді, складена з уривків.
type Draft struct {
	Found   bool     `json:"found"`
	Text    string   `json:"text"`
	Missing []string `json:"missing"`
	Used    []int    `json:"used"` // номери уривків (з 1), на які спирається чернетка
	Clipped bool     `json:"clipped"`
}

var draftSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"found":   map[string]any{"type": "boolean"},
		"draft":   map[string]any{"type": "string"},
		"missing": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"used":    map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
	},
	"required": []string{"found", "draft", "missing", "used"},
}

const systemDraft = `Ти — помічник гаранта освітньої програми. Складаєш ЧЕРНЕТКУ тексту для поля форми відомостей про самооцінювання (ВС) для акредитації в Україні, використовуючи ЛИШЕ надані уривки з документів (файлів освітньої програми або доказів, доданих до цього поля).
Правила:
1. Кожне твердження в чернетці має прямо випливати з уривків. Нічого не вигадуй: жодних цифр, дат, назв, посилань і фактів, яких немає в уривках.
2. Якщо уривки не покривають частину підкритерію — не заповнюй її здогадками, а коротко перелічи у "missing", чого бракує.
3. Якщо жоден уривок не стосується підкритерію — found=false, draft порожній.
4. Пиши діловою українською, від третьої особи («освітня програма…»), без вступів на кшталт «Ось чернетка» і без посилань на номери уривків у тексті. Де доречно, називай документ-джерело за його назвою із заголовка уривка (наприклад, наказ чи протокол), щоб текст відсилав до підтвердження.
5. У "used" вкажи номери уривків, на які спирався.
Відповідай лише JSON-об'єктом із полями found, draft, missing, used.`

// DraftFromSources просить модель скласти чернетку поля з наданих уривків.
func (c *Client) DraftFromSources(ctx context.Context, model string, n framework.Node, path []string, ex []Excerpt) (*Draft, error) {
	if len(ex) == 0 {
		return nil, errors.New("немає уривків для чернетки")
	}
	limit := n.Limit()
	system, user := DraftPrompt(n, path, ex)
	var d Draft
	var raw struct {
		Found   bool     `json:"found"`
		Draft   string   `json:"draft"`
		Missing []string `json:"missing"`
		Used    []int    `json:"used"`
	}
	if err := c.ChatJSON(ctx, model, system, user, draftSchema, &raw); err != nil {
		return nil, err
	}
	return finishDraft(&d, raw.Found, raw.Draft, raw.Missing, raw.Used, len(ex), limit), nil
}

// draftUser — повідомлення користувача для чернетки: поле, обмеження й уривки.
func draftUser(n framework.Node, path []string, ex []Excerpt) string {
	limit := n.Limit()
	var sb strings.Builder
	fmt.Fprintf(&sb, "Підкритерій %s: %s\n", n.Code, n.Title)
	if len(path) > 0 {
		fmt.Fprintf(&sb, "Контекст: %s\n", strings.Join(path, " › "))
	}
	if n.Note != "" {
		fmt.Fprintf(&sb, "Примітка до поля: %s\n", n.Note)
	}
	if limit > 0 {
		fmt.Fprintf(&sb, "Ліміт: %d символів; пиши не більше %d.\n", limit, limit*9/10)
	}
	sb.WriteString("\nУривки з документів програми:\n")
	for i, e := range ex {
		fmt.Fprintf(&sb, "\n[%d] (файл «%s»", i+1, e.Source)
		if e.Heading != "" {
			fmt.Fprintf(&sb, ", розділ «%s»", e.Heading)
		}
		if e.Page > 0 {
			fmt.Fprintf(&sb, ", с. %d", e.Page)
		}
		fmt.Fprintf(&sb, ")\n%s\n", e.Text)
	}
	return sb.String()
}

// finishDraft нормалізує відповідь моделі: обрізає до ліміту, відсікає неіснуючі номери уривків.
func finishDraft(d *Draft, found bool, text string, missing []string, used []int, nEx, limit int) *Draft {
	d.Text = strings.TrimSpace(text)
	d.Found = found && d.Text != ""
	d.Missing = missing
	seen := map[int]bool{}
	for _, u := range used {
		if u >= 1 && u <= nEx && !seen[u] {
			seen[u] = true
			d.Used = append(d.Used, u)
		}
	}
	if limit > 0 && utf8.RuneCountInString(d.Text) > limit {
		d.Text, d.Clipped = ClipToLimit(d.Text, limit), true
	}
	return d
}

// ClipToLimit обрізає текст до limit символів по межі речення (або слова).
func ClipToLimit(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	cut := string(r[:limit])
	if i := strings.LastIndexAny(cut, ".!?"); i >= len(cut)/2 {
		return strings.TrimSpace(cut[:i+1])
	}
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimSpace(cut)
}
