// Package guide — орієнтири НАЗЯВО для кожного поля відомостей про самооцінювання:
// що перевіряють експерти, які докази наводять, які суттєві недоліки можливі, що НЕ є позитивною практикою
// і що має бути в описі. Дані зведено (переказом) з офіційних матеріалів Національного агентства:
// форми ВС 2024, «Роз'яснень щодо застосування Критеріїв» (2024) і «Переліку суттєвих недоліків» (2026).
// Орієнтири — допомога гаранту, а не офіційний документ: остаточні вимоги — в оригіналах за посиланнями.
package guide

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
)

//go:embed guide.json
var data []byte

// Drawback — суттєвий недолік з Переліку (код належить підкритерію: X.Y.Z → X.Y).
type Drawback struct {
	Code string `json:"code"`
	Text string `json:"text"`
}

// Sub — орієнтири одного підкритерію.
type Sub struct {
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Requirement string     `json:"requirement"`
	Checks      []string   `json:"checks"`    // що перевіряють експерти
	Evidence    []string   `json:"evidence"`  // типові докази
	Drawbacks   []Drawback `json:"drawbacks"` // суттєві недоліки
	Notes       []string   `json:"notes"`     // що НЕ є позитивною практикою / недоліком
	Write       []string   `json:"write"`     // що має бути в описі
}

// Source — офіційний матеріал, на якому ґрунтуються орієнтири.
type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type file struct {
	Common  string              `json:"common"`
	Sources []Source            `json:"sources"`
	Subs    []Sub               `json:"subs"`
	Fields  map[string][]string `json:"fields"`
}

// Entry — орієнтири для одного поля форми.
type Entry struct {
	Field   string   `json:"field"`
	Common  string   `json:"common"`
	Subs    []Sub    `json:"subs"`
	Sources []Source `json:"sources"`
}

var (
	once sync.Once
	g    file
	byID map[string]Sub
	err0 error
)

func load() {
	if err0 = json.Unmarshal(data, &g); err0 != nil {
		return
	}
	byID = map[string]Sub{}
	for _, s := range g.Subs {
		byID[s.ID] = s
	}
}

// For повертає орієнтири для поля форми за його кодом (nil, якщо для поля їх немає).
func For(field string) *Entry {
	once.Do(load)
	if err0 != nil {
		return nil
	}
	ids := g.Fields[field]
	if len(ids) == 0 {
		return nil
	}
	e := &Entry{Field: field, Common: g.Common, Sources: g.Sources}
	for _, id := range ids {
		if s, ok := byID[id]; ok {
			e.Subs = append(e.Subs, s)
		}
	}
	if len(e.Subs) == 0 {
		return nil
	}
	return e
}

// Check перевіряє цілісність вбудованих даних (використовується в тестах).
func Check() error {
	once.Do(load)
	if err0 != nil {
		return err0
	}
	for f, ids := range g.Fields {
		for _, id := range ids {
			if _, ok := byID[id]; !ok {
				return fmt.Errorf("поле %s посилається на невідомий підкритерій %s", f, id)
			}
		}
	}
	return nil
}

// Fields — коди полів, для яких є орієнтири.
func Fields() []string {
	once.Do(load)
	out := make([]string, 0, len(g.Fields))
	for f := range g.Fields {
		out = append(out, f)
	}
	return out
}

// DrawbackCodes — допустимі коди недоліків для поля (код → текст).
func (e *Entry) DrawbackCodes() map[string]string {
	m := map[string]string{}
	if e == nil {
		return m
	}
	for _, s := range e.Subs {
		for _, d := range s.Drawbacks {
			m[d.Code] = d.Text
		}
	}
	return m
}

// IsSelfAnalysis — поле розділу 11 (сильні/слабкі сторони, плани): для нього діють принципи SMART.
func (e *Entry) IsSelfAnalysis() bool {
	return e != nil && strings.HasPrefix(e.Field, "11.")
}

func bullets(sb *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(sb, "%s:\n", title)
	for _, it := range items {
		fmt.Fprintf(sb, "- %s\n", it)
	}
}

// Block — текстовий блок орієнтирів для вставки в запит до моделі.
// Якщо withDrawbacks — додаються й суттєві недоліки з кодами (для перевірки тексту).
func (e *Entry) Block(withDrawbacks bool) string {
	if e == nil {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("ОРІЄНТИРИ НАЗЯВО (зведено з офіційних матеріалів Агентства):\n")
	for _, s := range e.Subs {
		fmt.Fprintf(&sb, "\nПідкритерій %s. %s\nВимога: %s\n", s.ID, s.Title, s.Requirement)
		bullets(&sb, "Що перевіряють експерти", s.Checks)
		bullets(&sb, "Типові докази", s.Evidence)
		bullets(&sb, "Чого НЕ вважають позитивною практикою / на що зважати", s.Notes)
		bullets(&sb, "Що має бути в описі", s.Write)
		if withDrawbacks && len(s.Drawbacks) > 0 {
			sb.WriteString("Суттєві недоліки (код — суть):\n")
			for _, d := range s.Drawbacks {
				fmt.Fprintf(&sb, "- %s — %s\n", d.Code, d.Text)
			}
		}
	}
	sb.WriteString("\nЗагальні принципи: " + e.Common + "\n")
	if e.IsSelfAnalysis() {
		sb.WriteString("\nПринципи SMART для заходів і планів: S — конкретність (що, хто, де, як, навіщо; дії в активному стані); M — вимірюваність (очікувані кількісні й якісні результати, індикатори); A — досяжність (повноваження, ресурси, реалістичний строк); R — актуальність (зв'язок із метою ОП, стратегією ЗВО, тенденціями); T — часові межі (строк або етапи з датами й датами перевірки).\n")
	}
	return sb.String()
}
