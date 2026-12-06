// Package matrix розбирає матрицю забезпечення ПРН освітніми компонентами з таблиць ОП (Word, CSV, вставлений текст),
// знаходить у РПНД посилання на ПРН і перевіряє узгодженість матриці з робочими програмами.
package matrix

import (
	"encoding/csv"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"akop/internal/project"
)

// Table — таблиця: рядки клітинок.
type Table [][]string

// Candidate — таблиця, з якої вдалося прочитати матрицю.
type Candidate struct {
	Index      int            `json:"index"`
	Transposed bool           `json:"transposed"` // ПРН були в рядках, а компоненти в стовпцях
	Outcomes   int            `json:"outcomes"`
	Components int            `json:"components"`
	Links      int            `json:"links"` // скільки зв'язків «компонент — ПРН»
	Sample     []string       `json:"sample"`
	Warnings   []string       `json:"warnings"`
	Matrix     project.Matrix `json:"-"`
}

var (
	reHead   = regexp.MustCompile(`(?i)^\s*(?:ПРН|ПР|РН)?\s*[-.№]?\s*0*(\d{1,2})\s*\.?\s*$`)
	reCode   = regexp.MustCompile(`(?i)^([\p{L}]{1,3})\s*\.?\s*[-]?\s*(\d+(?:\.\d+)*)$`)
	rePrefix = regexp.MustCompile(`(?i)^(ОК|ВК|ВБ|ПП|ЗК|ФК|ВД|НК)\s*\.?\s*[-]?\s*(\d+(?:\.\d+)*)[\s.:–—-]+(\S.*)$`)
	reNum    = regexp.MustCompile(`^\d+(?:[.,]\d+)?$`)
	reTotal  = regexp.MustCompile(`(?i)^\s*(усього|всього|разом|загальн|total)`)
)

// isMark: у матрицях будь-який знак («+», «х», «1») означає зв'язок; прочерк, 0 і порожня клітинка — ні.
func isMark(cell string) bool {
	c := strings.TrimSpace(cell)
	switch strings.ToLower(c) {
	case "", "-", "–", "—", "0", "ні", "нi", "no", "немає":
		return false
	}
	return true
}

func normCode(letters, num string) string {
	return strings.ToUpper(strings.TrimSpace(letters)) + num
}

// Parse розбирає одну таблицю. ok=false, якщо в ній немає схожого на матрицю заголовка (≥3 стовпців ПРН).
func Parse(t Table) (m project.Matrix, warns []string, ok bool) {
	hdr, cols := -1, []int(nil)
	for i, row := range t {
		var c []int
		for j, cell := range row {
			if reHead.MatchString(cell) && strings.TrimSpace(cell) != "" {
				c = append(c, j)
			}
		}
		if len(c) >= 3 {
			hdr, cols = i, c
			break
		}
	}
	if hdr < 0 {
		return m, nil, false
	}
	first := cols[0]
	// стовпець кредитів — за заголовком (в одному з рядків до заголовка ПРН включно)
	creditCol := -1
	for i := 0; i <= hdr; i++ {
		for j, cell := range t[i] {
			l := strings.ToLower(cell)
			if j < first && (strings.Contains(l, "кредит") || strings.Contains(l, "єктс") || strings.Contains(l, "ects")) {
				creditCol = j
			}
		}
	}
	seen := map[string]bool{}
	var outs []string
	colOut := map[int]string{}
	for _, j := range cols {
		n := reHead.FindStringSubmatch(t[hdr][j])[1]
		n = strings.TrimLeft(n, "0")
		if n == "" || seen[n] {
			if n != "" {
				warns = append(warns, fmt.Sprintf("ПРН %s у заголовку повторюється — зайвий стовпець пропущено", n))
			}
			continue
		}
		seen[n] = true
		outs = append(outs, n)
		colOut[j] = n
	}
	sort.Slice(outs, func(i, j int) bool { a, _ := strconv.Atoi(outs[i]); b, _ := strconv.Atoi(outs[j]); return a < b })
	m.Outcomes = outs

	elective := false
	codes := map[string]bool{}
	for _, row := range t[hdr+1:] {
		if len(row) == 0 {
			continue
		}
		pre := row
		if first < len(row) {
			pre = row[:first]
		}
		var planned []string
		marks := 0
		for _, j := range cols {
			if j < len(row) && isMark(row[j]) {
				if n, ok := colOut[j]; ok {
					planned = append(planned, n)
				}
				marks++
			}
		}
		text := strings.TrimSpace(strings.Join(pre, " "))
		if text == "" || reTotal.MatchString(text) {
			continue
		}
		code, name := "", ""
		var credits float64
		for j, c := range pre {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			if j == creditCol && reNum.MatchString(c) {
				credits, _ = strconv.ParseFloat(strings.ReplaceAll(c, ",", "."), 64)
				continue
			}
			if code == "" {
				if g := reCode.FindStringSubmatch(c); g != nil {
					code = normCode(g[1], g[2])
					continue
				}
				if g := rePrefix.FindStringSubmatch(c); g != nil {
					code = normCode(g[1], g[2])
					if utf8.RuneCountInString(g[3]) > utf8.RuneCountInString(name) {
						name = strings.TrimSpace(g[3])
					}
					continue
				}
			}
			if reNum.MatchString(c) {
				if code == "" && j == 0 {
					code = c // порядковий номер без префікса
				}
				continue
			}
			if utf8.RuneCountInString(c) > utf8.RuneCountInString(name) {
				name = c
			}
		}
		if code == "" && name == "" {
			continue
		}
		// рядок без ПРН і без коду — заголовок підрозділу («Вибіркові компоненти»)
		if marks == 0 && code == "" {
			l := strings.ToLower(name)
			switch {
			case strings.Contains(l, "вибірков") || strings.Contains(l, "за вибором"):
				elective = true
			case strings.Contains(l, "обов"):
				elective = false
			}
			continue
		}
		if code == "" {
			code = fmt.Sprintf("К%d", len(m.Components)+1)
			warns = append(warns, fmt.Sprintf("«%s»: у таблиці немає коду компонента, присвоєно %s", name, code))
		}
		if codes[code] {
			warns = append(warns, fmt.Sprintf("код %s зустрічається двічі — другий рядок («%s») пропущено", code, name))
			continue
		}
		codes[code] = true
		c := project.Component{Code: code, Name: name, Credits: credits, Planned: planned}
		upper := strings.ToUpper(code)
		c.Elective = elective || strings.HasPrefix(upper, "ВК") || strings.HasPrefix(upper, "ВБ")
		sort.Slice(c.Planned, func(i, j int) bool { return less(c.Planned[i], c.Planned[j]) })
		m.Components = append(m.Components, c)
	}
	return m, warns, len(m.Components) > 0
}

func less(a, b string) bool {
	x, _ := strconv.Atoi(a)
	y, _ := strconv.Atoi(b)
	return x < y
}

func transpose(t Table) Table {
	w := 0
	for _, r := range t {
		if len(r) > w {
			w = len(r)
		}
	}
	out := make(Table, w)
	for j := 0; j < w; j++ {
		out[j] = make([]string, len(t))
		for i, r := range t {
			if j < len(r) {
				out[j][i] = r[j]
			}
		}
	}
	return out
}

// Candidates розбирає всі таблиці й повертає ті, що схожі на матрицю, найкращі — першими.
func Candidates(tables []Table) []Candidate {
	var out []Candidate
	for i, t := range tables {
		tr := false
		m, w, ok := Parse(t)
		if !ok {
			m, w, ok = Parse(transpose(t))
			tr = ok
		}
		if !ok || len(m.Outcomes) < 3 {
			continue
		}
		c := Candidate{Index: i, Transposed: tr, Outcomes: len(m.Outcomes), Components: len(m.Components), Warnings: w, Matrix: m}
		if c.Warnings == nil {
			c.Warnings = []string{}
		}
		for _, k := range m.Components {
			c.Links += len(k.Planned)
		}
		for k, comp := range m.Components {
			if k >= 4 {
				break
			}
			c.Sample = append(c.Sample, fmt.Sprintf("%s %s — ПРН: %s", comp.Code, comp.Name, joinOr(comp.Planned, "немає")))
		}
		if c.Sample == nil {
			c.Sample = []string{}
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Links != out[j].Links {
			return out[i].Links > out[j].Links
		}
		return out[i].Index < out[j].Index
	})
	return out
}

func joinOr(l []string, empty string) string {
	if len(l) == 0 {
		return empty
	}
	return strings.Join(l, ", ")
}

// TextTable перетворює вставлений текст (з Excel/Word — табуляції; CSV; «|») на таблицю.
func TextTable(text string) (Table, error) {
	text = strings.TrimPrefix(text, "\uFEFF")
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n"), "\n")
	var keep []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) < 2 {
		return nil, fmt.Errorf("замало рядків: потрібні заголовок із номерами ПРН і хоча б один компонент")
	}
	count := func(sep string) int {
		n := 0
		for _, l := range keep {
			if strings.Contains(l, sep) {
				n++
			}
		}
		return n
	}
	sep := ""
	best := 0
	for _, s := range []string{"\t", ";", " | ", ","} {
		if c := count(s); c > best {
			best, sep = c, s
		}
	}
	if sep == "" {
		return nil, fmt.Errorf("не знайдено роздільників: вставте таблицю з Excel/Word або збережіть її як CSV")
	}
	var t Table
	switch sep {
	case " | ":
		for _, l := range keep {
			parts := strings.Split(l, " | ")
			for i := range parts {
				parts[i] = strings.TrimSpace(parts[i])
			}
			t = append(t, parts)
		}
	default:
		r := csv.NewReader(strings.NewReader(strings.Join(keep, "\n")))
		r.Comma = rune(sep[0])
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		recs, err := r.ReadAll()
		if err != nil {
			return nil, fmt.Errorf("таблицю не розібрано: %v", err)
		}
		for _, rec := range recs {
			for i := range rec {
				rec[i] = strings.TrimSpace(rec[i])
			}
			t = append(t, rec)
		}
	}
	return t, nil
}
