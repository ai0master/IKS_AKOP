package llm

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

// SyllabusFinding — знахідка моделі.
type SyllabusFinding struct {
	Criterion int    `json:"criterion"`
	Severity  string `json:"severity"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
	Quote     string `json:"quote"`
	Verified  bool   `json:"-"` // цитату знайдено в тексті РПНД
}

// SyllabusReview — результат AI-розбору РПНД.
type SyllabusReview struct {
	Summary  string            `json:"summary"`
	Findings []SyllabusFinding `json:"findings"`
}

var syllabusSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"summary": map[string]any{"type": "string"},
		"findings": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"criterion": map[string]any{"type": "integer", "enum": []int{2, 5, 7}},
				"severity":  map[string]any{"type": "string", "enum": []string{"INFO", "MINOR", "CRITICAL"}},
				"kind":      map[string]any{"type": "string", "enum": []string{"MISSING_EVIDENCE", "OUTDATED", "INCOMPLETE", "TECHNICAL"}},
				"text":      map[string]any{"type": "string"},
				"quote":     map[string]any{"type": "string"},
			},
			"required": []string{"criterion", "severity", "kind", "text", "quote"},
		}},
	},
	"required": []string{"summary", "findings"},
}

const systemSyllabus = `Ти — помічник внутрішнього аудитора освітньої програми. Читаєш робочу програму навчальної дисципліни (РПНД, силабус) і шукаєш проблеми для самооцінювання за критеріями НАЗЯВО:
- критерій 2 (структура й зміст): чи узгоджені зміст, методи навчання й оцінювання із заявленими програмними результатами (ПРН) і компетентностями; чи є очевидні прогалини в темах; чи обсяг годин відповідає кредитам;
- критерій 5 (контрольні заходи, академічна доброчесність): чи зрозуміло, як оцінюють результати, чи оцінювання відповідає результатам навчання, чи описано політику доброчесності й повторне складання;
- критерій 7 (ресурси): чи достатня й актуальна література, програмне забезпечення, матеріали, чи вказано обладнання.
Правила:
1. Спирайся ЛИШЕ на текст РПНД. Не використовуй зовнішніх знань про дисципліну чи університет.
2. Кожна знахідка має містити quote — ДОСЛІВНУ цитату з тексту (до 250 символів), яка показує проблему. Якщо проблема в тому, що чогось немає, цитуй найближчий уривок, де це мало б бути.
3. Не повторюй очевидних формальних перевірок (наявність слова «доброчесність», кількість джерел) — їх уже зроблено окремо. Шукай змістовні невідповідності.
4. Не вигадуй. Якщо суттєвих проблем немає — поверни порожній список findings.
5. summary — одне-два речення: про що дисципліна й чи узгоджена вона з ПРН.
6. severity: CRITICAL — суперечність чи відсутність важливого елементу; MINOR — слабке місце; INFO — порада.
Відповідай лише JSON-об'єктом із полями summary і findings.`

// MaxSyllabusChars — скільки символів РПНД віддаємо моделі.
const MaxSyllabusChars = 14000

// ReviewSyllabus просить модель переглянути РПНД. Знахідки без цитати з тексту лишаються, але позначаються як неперевірені.
func (c *Client) ReviewSyllabus(ctx context.Context, model, name, text, declared string) (*SyllabusReview, error) {
	body := text
	if utf8.RuneCountInString(body) > MaxSyllabusChars {
		body = string([]rune(body)[:MaxSyllabusChars])
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Дисципліна: %s\n", name)
	if declared != "" {
		fmt.Fprintf(&sb, "ПРН за матрицею ОП для цієї дисципліни: %s\n", declared)
	}
	fmt.Fprintf(&sb, "\nТекст РПНД:\n%s\n", body)
	var out SyllabusReview
	if err := c.ChatJSON(ctx, model, systemSyllabus, sb.String(), syllabusSchema, &out); err != nil {
		return nil, err
	}
	norm := squash(text)
	var keep []SyllabusFinding
	for _, f := range out.Findings {
		f.Text = strings.TrimSpace(f.Text)
		if f.Text == "" || (f.Criterion != 2 && f.Criterion != 5 && f.Criterion != 7) {
			continue
		}
		switch f.Severity {
		case "INFO", "MINOR", "CRITICAL":
		default:
			f.Severity = "INFO"
		}
		switch f.Kind {
		case "MISSING_EVIDENCE", "OUTDATED", "INCOMPLETE", "TECHNICAL":
		default:
			f.Kind = "INCOMPLETE"
		}
		q := strings.TrimSpace(f.Quote)
		if q != "" && strings.Contains(norm, squash(q)) {
			f.Verified = true
			if utf8.RuneCountInString(q) > 300 {
				q = string([]rune(q)[:300]) + "…"
			}
			f.Quote = q
		} else {
			f.Quote, f.Verified = "", false
		}
		keep = append(keep, f)
		if len(keep) >= 12 {
			break
		}
	}
	out.Findings = keep
	out.Summary = strings.TrimSpace(out.Summary)
	return &out, nil
}
