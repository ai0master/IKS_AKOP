// Package framework завантажує довідник «Форма ВС» (критерії, підкритерії, поля).
package framework

import (
	"bytes"
	_ "embed"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"
)

//go:embed form2024.csv
var form2024 []byte

// Kind — вид вузла довідника.
type Kind string

const (
	KindSection Kind = "SECTION"
	KindGroup   Kind = "GROUP"
	KindField   Kind = "FIELD"
)

// Node — розділ, група або поле форми ВС.
type Node struct {
	Code      string `json:"code"`
	Parent    string `json:"parent"`
	Title     string `json:"title"`
	Kind      Kind   `json:"kind"`
	FieldType string `json:"fieldType"` // SHORT, LONG, NUMERIC, URL (лише для FIELD)
	MaxChars  int    `json:"maxChars"`
	PhDOnly   bool   `json:"phdOnly"`
	Note      string `json:"note"`
}

// Framework — повний довідник.
type Framework struct {
	Version string `json:"version"`
	Nodes   []Node `json:"nodes"`
	byCode  map[string]*Node
}

// Load2024 повертає вбудований довідник форми 2024 (чернетка, потребує звірки з НАЗЯВО).
func Load2024() (*Framework, error) { return Parse("2024-draft", form2024) }

// Parse розбирає CSV довідника.
func Parse(version string, data []byte) (*Framework, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	r := csv.NewReader(bytes.NewReader(data))
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("csv: %w", err)
	}
	if len(rows) < 2 {
		return nil, fmt.Errorf("csv: порожній довідник")
	}
	idx := map[string]int{}
	for i, h := range rows[0] {
		idx[strings.TrimSpace(h)] = i
	}
	for _, need := range []string{"code", "parent", "title", "field_type", "max_chars", "applicable_levels", "note"} {
		if _, ok := idx[need]; !ok {
			return nil, fmt.Errorf("csv: немає колонки %q", need)
		}
	}
	f := &Framework{Version: version, byCode: map[string]*Node{}}
	for ln, row := range rows[1:] {
		get := func(k string) string {
			if i := idx[k]; i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		n := Node{Code: get("code"), Parent: get("parent"), Title: get("title"), Note: get("note"),
			FieldType: get("field_type"), PhDOnly: strings.EqualFold(get("applicable_levels"), "PHD")}
		if n.Code == "" {
			return nil, fmt.Errorf("csv: рядок %d без коду", ln+2)
		}
		if m := get("max_chars"); m != "" {
			v, err := strconv.Atoi(m)
			if err != nil {
				return nil, fmt.Errorf("csv: рядок %d: max_chars %q", ln+2, m)
			}
			n.MaxChars = v
		}
		switch {
		case n.FieldType != "":
			switch n.FieldType {
			case "SHORT", "LONG", "NUMERIC", "URL":
			default:
				return nil, fmt.Errorf("csv: рядок %d: невідомий тип %q", ln+2, n.FieldType)
			}
			n.Kind = KindField
		case n.Parent == "":
			n.Kind = KindSection
		default:
			n.Kind = KindGroup
			n.Title = strings.TrimSpace(strings.TrimSuffix(n.Title, "(група)"))
		}
		if _, dup := f.byCode[n.Code]; dup {
			return nil, fmt.Errorf("csv: дубль коду %q", n.Code)
		}
		f.Nodes = append(f.Nodes, n)
		f.byCode[n.Code] = &f.Nodes[len(f.Nodes)-1]
	}
	// після додавання зсувів слайсу перебудовуємо покажчики
	f.byCode = map[string]*Node{}
	for i := range f.Nodes {
		f.byCode[f.Nodes[i].Code] = &f.Nodes[i]
	}
	for _, n := range f.Nodes {
		if n.Parent != "" {
			if _, ok := f.byCode[n.Parent]; !ok {
				return nil, fmt.Errorf("csv: %q посилається на відсутній %q", n.Code, n.Parent)
			}
		}
	}
	return f, nil
}

// Node повертає вузол за кодом.
func (f *Framework) Node(code string) (*Node, bool) { n, ok := f.byCode[code]; return n, ok }

// Section повертає код розділу верхнього рівня для вузла.
func (f *Framework) Section(code string) string {
	n, ok := f.byCode[code]
	for ok && n.Parent != "" {
		n, ok = f.byCode[n.Parent]
	}
	if ok {
		return n.Code
	}
	return ""
}

// Fields повертає поля, застосовні для рівня освіти (level: "B", "M" або "PhD"), у порядку форми.
func (f *Framework) Fields(level string) []Node {
	var out []Node
	for _, n := range f.Nodes {
		if n.Kind != KindField {
			continue
		}
		if n.PhDOnly && !strings.EqualFold(level, "PhD") {
			continue
		}
		out = append(out, n)
	}
	return out
}

// Limit повертає ліміт символів поля: 0 — без ліміту (числа, посилання).
func (n Node) Limit() int {
	if n.Kind != KindField {
		return 0
	}
	switch n.FieldType {
	case "SHORT", "LONG":
		return n.MaxChars
	}
	return 0
}
