package matrix

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"akop/internal/project"
)

var (
	// «ПРН 1», «ПРН01», «ПРН 1, 2 та 5», «ПР 7»; перед скороченням — не буква, щоб не чіпати середину слів.
	rePRN  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:ПРН|ПР)[\s№.\-]*(\d{1,2}(?:\s*(?:,|;|та|і|й)\s*(?:(?:ПРН|ПР)[\s№.\-]*)?\d{1,2})*)`)
	reNum2 = regexp.MustCompile(`\d{1,2}`)

	reLitHead = regexp.MustCompile(`(?i)^\s*(?:#\s*)?(?:\d+[.)]?\s*)?(?:рекомендован\p{L}*\s+)?(?:літератур\p{L}*|список\s+літератури|перелік\s+(?:рекомендованої\s+)?літератури|джерела\s+інформації)(?:$|[^\p{L}])`)
	reRusLtr  = regexp.MustCompile(`[ыъэёЫЪЭЁ]`)
	reRusPub  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(москва|санкт-петербург|издательство|издат\.|спб|питер|эксмо|наука)(?:[^\p{L}]|$)|(?:^|\s)М\.\s*:`)
)

// ExtractPRN повертає номери ПРН, на які посилається текст РПНД (за зростанням, без повторів).
func ExtractPRN(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range rePRN.FindAllStringSubmatch(text, -1) {
		for _, d := range reNum2.FindAllString(m[1], -1) {
			n := strings.TrimLeft(d, "0")
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// RussianLiterature шукує в розділі літератури РПНД джерела з ознаками російської мови (літери ы ъ э ё, російські видавці).
// Повертає кількість таких рядків і приклад. Якщо розділу літератури не знайдено — перевіряється весь текст (inWhole=true).
func RussianLiterature(text string) (count int, sample string, inWhole bool) {
	lines := strings.Split(text, "\n")
	start := -1
	for i, l := range lines {
		if utf8.RuneCountInString(l) <= 80 && reLitHead.MatchString(l) {
			start = i // беремо останній такий заголовок: перші збіги — зміст
		}
	}
	scan := lines
	if start >= 0 {
		scan = lines[start+1:]
	} else {
		inWhole = true
	}
	if len(scan) > 600 {
		scan = scan[:600]
	}
	for _, l := range scan {
		if reRusLtr.MatchString(l) || reRusPub.MatchString(l) {
			count++
			if sample == "" {
				l = strings.Join(strings.Fields(l), " ")
				if utf8.RuneCountInString(l) > 140 {
					l = string([]rune(l)[:140]) + "…"
				}
				sample = l
			}
		}
	}
	return
}

// Doc — файл РПНД (або інший файл ОП) для зіставлення з компонентами.
type Doc struct {
	ID   string
	Name string
	Text string
}

func norm(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.NewReplacer("«", "", "»", "", "\"", "", "“", "", "”", "", "'", "", "’", "", "ʼ", "").Replace(s)
}

func codeRe(code string) *regexp.Regexp {
	letters, digits := "", ""
	for i, r := range code {
		if r >= '0' && r <= '9' {
			letters, digits = code[:i], code[i:]
			break
		}
	}
	if digits == "" || letters == "" {
		return nil // числові коди без префікса надто неоднозначні
	}
	d := strings.ReplaceAll(regexp.QuoteMeta(digits), `\.`, `\s*\.\s*`)
	return regexp.MustCompile(`(?i)(?:^|[^\p{L}\d])` + regexp.QuoteMeta(letters) + `[\s.\-]*` + d + `(?:[^\d.]|\.(?:[^\d]|$)|$)`)
}

// maxHits — з якої кількості збігів файл уважається не РПНД однієї дисципліни, а ОП чи навчальним планом.
const maxHits = 3

const headChars = 2500

func head(d Doc) string {
	t := d.Text
	if r := []rune(t); len(r) > headChars {
		t = string(r[:headChars])
	}
	return norm(d.Name + "\n" + t)
}

// Link визначає, який файл є РПНД якого компонента. Вручну призначені (DocID, що є серед docs) не змінюються.
// Повертає id файлів, що не зіставлено, і тих, що підходять до надто багатьох компонентів (це, найімовірніше, сама ОП чи навчальний план).
func Link(m *project.Matrix, docs []Doc) (unmatched, multi []string) {
	byID := map[string]Doc{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	type pair struct {
		comp  int
		doc   string
		score int
	}
	var pairs []pair
	hits := map[string]int{}
	heads := map[string]string{}
	for _, d := range docs {
		heads[d.ID] = head(d)
	}
	taken := map[string]bool{}
	for i := range m.Components {
		if d, ok := byID[m.Components[i].DocID]; ok && m.Components[i].DocID != "" {
			m.Components[i].DocName = d.Name
			taken[d.ID] = true
		} else {
			m.Components[i].DocID, m.Components[i].DocName = "", ""
		}
	}
	for i, c := range m.Components {
		if c.DocID != "" {
			continue
		}
		re := codeRe(c.Code)
		name := norm(c.Name)
		for _, d := range docs {
			if taken[d.ID] {
				continue
			}
			h := heads[d.ID]
			sc := 0
			if re != nil && re.MatchString(h) {
				sc += 3
			}
			if utf8.RuneCountInString(name) >= 6 && strings.Contains(h, name) {
				sc += 2
				if strings.Contains(norm(d.Name), name) {
					sc += 2
				}
			}
			if sc >= 2 {
				pairs = append(pairs, pair{i, d.ID, sc})
				hits[d.ID]++
			}
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool { return pairs[i].score > pairs[j].score })
	used := map[string]bool{}
	for _, p := range pairs {
		if hits[p.doc] > maxHits { // файл підходить до багатьох компонентів — не РПНД
			continue
		}
		c := &m.Components[p.comp]
		if c.DocID != "" || used[p.doc] {
			continue
		}
		c.DocID, c.DocName = p.doc, byID[p.doc].Name
		used[p.doc] = true
	}
	for _, d := range docs {
		switch {
		case hits[d.ID] > maxHits:
			multi = append(multi, d.Name)
		case !used[d.ID] && !taken[d.ID]:
			unmatched = append(unmatched, d.Name)
		}
	}
	return unmatched, multi
}

// Scan читає призначені файли: які ПРН названо в РПНД і чи є російськомовна література.
func Scan(m *project.Matrix, docs []Doc) (scanned int) {
	byID := map[string]Doc{}
	for _, d := range docs {
		byID[d.ID] = d
	}
	for i := range m.Components {
		c := &m.Components[i]
		d, ok := byID[c.DocID]
		if !ok {
			continue
		}
		c.Declared = ExtractPRN(d.Text)
		c.Scanned = true
		n, sample, whole := RussianLiterature(d.Text)
		c.RuLit, c.RuSample = n, sample
		if whole && n > 0 {
			c.RuSample = "(розділ літератури не знайдено, перевірено весь текст) " + sample
		}
		scanned++
	}
	return scanned
}

// Describe — короткий опис списку ПРН для повідомлень.
func Describe(l []string) string {
	if len(l) == 0 {
		return "жодного"
	}
	return strings.Join(l, ", ")
}

func diffSets(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// ParseList розбирає «1, 3 5;7» у відсортований список номерів ПРН.
func ParseList(s string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' }) {
		f = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(f), "ПРН"), "ПР"))
		if f == "" {
			continue
		}
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || n > 99 {
			return nil, fmt.Errorf("«%s» — не номер ПРН (очікується число від 1 до 99)", f)
		}
		k := strconv.Itoa(n)
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out, nil
}
