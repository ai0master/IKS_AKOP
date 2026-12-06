// Package syllabus — детермінований розбір РПНД (силабусів) за критеріями 2, 5 і 7 та пошук схожих текстів.
// Нічого не вигадує: кожна знахідка спирається на ознаку, яку видно в тексті, або на її відсутність.
package syllabus

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"akop/internal/matrix"
)

// Знахідка правил (критерій 2, 5 або 7).
type Finding struct {
	Criterion int    `json:"criterion"`
	Severity  string `json:"severity"` // INFO | MINOR | CRITICAL
	Kind      string `json:"kind"`     // MISSING_EVIDENCE | OUTDATED | INCOMPLETE | TECHNICAL
	Text      string `json:"text"`
	Quote     string `json:"quote,omitempty"`
}

// Facts — що вдалося прочитати з тексту.
type Facts struct {
	ECTS         float64  `json:"ects,omitempty"`
	Outcomes     []string `json:"outcomes"`   // ПРН, на які посилається РПНД
	Literature   int      `json:"literature"` // кількість позицій у списку літератури
	LitRecent    int      `json:"litRecent"`  // з них видано за останні 7 років
	HasGrading   bool     `json:"hasGrading"`
	HasIntegrity bool     `json:"hasIntegrity"`
	HasMethods   bool     `json:"hasMethods"`
	Chars        int      `json:"chars"`
}

var (
	reECTS      = regexp.MustCompile(`(?i)(\d{1,2}(?:[.,]\d)?)\s*(?:кредит\p{L}*|ECTS|ЄКТС)|(?:кредит\p{L}*|ECTS|ЄКТС)[^\n\d]{0,40}?(\d{1,2}(?:[.,]\d)?)`)
	reGrading   = regexp.MustCompile(`(?i)шкал\p{L}*\s+оцінюван|100[-\s]*бальн|критері\p{L}*\s+оцінюван|(?:розподіл|структура)\s+балів|оцінюванн\p{L}*\s+(?:результатів|знань)|максимальн\p{L}*\s+кількість\s+балів`)
	reIntegrity = regexp.MustCompile(`(?i)доброчесн`)
	reMethods   = regexp.MustCompile(`(?i)методи\s+(?:навчання|викладання)|форми\s+(?:організації|проведення)|лекці\p{L}*|практичн\p{L}*\s+занят`)
	reLitHead   = regexp.MustCompile(`(?i)^\s*(?:#\s*)?(?:\d+[.)]?\s*)?(?:рекомендован\p{L}*\s+)?(?:літератур\p{L}*|список\s+літератури|перелік\s+(?:рекомендованої\s+)?літератури|джерела\s+інформації|інформаційні\s+ресурси)(?:$|[^\p{L}])`)
	reYear      = regexp.MustCompile(`(?:^|[^\d])((?:19|20)\d{2})(?:[^\d]|$)`)
	reItem      = regexp.MustCompile(`^\s*(?:\[\d+\]|\d{1,3}\s*[.)]|[-–•*])\s*\S`)
)

// Параметри перевірки.
const (
	RecentYears = 7  // «свіжа» література: видана не раніше, ніж за стільки років до поточного
	MinLit      = 5  // менше джерел — зауваження
	MinRecent   = 30 // менше % свіжих джерел — зауваження
)

func quoteAround(text string, re *regexp.Regexp) string {
	loc := re.FindStringIndex(text)
	if loc == nil {
		return ""
	}
	a, b := loc[0], loc[1]
	rs := []rune(text)
	// переводимо байтові зсуви в руни
	ra := utf8.RuneCountInString(text[:a])
	rb := utf8.RuneCountInString(text[:b])
	from, to := ra-40, rb+60
	if from < 0 {
		from = 0
	}
	if to > len(rs) {
		to = len(rs)
	}
	return strings.Join(strings.Fields(string(rs[from:to])), " ")
}

func literature(text string) []string {
	lines := strings.Split(text, "\n")
	start := -1
	for i, l := range lines {
		if utf8.RuneCountInString(l) <= 80 && reLitHead.MatchString(l) {
			start = i
		}
	}
	if start < 0 {
		return nil
	}
	var items []string
	for _, l := range lines[start+1:] {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if reItem.MatchString(l) || (utf8.RuneCountInString(l) > 25 && reYear.MatchString(l)) {
			items = append(items, l)
		}
		if len(items) >= 300 {
			break
		}
	}
	return items
}

// Read витягує факти з тексту РПНД.
func Read(text string, year int) Facts {
	f := Facts{Chars: utf8.RuneCountInString(text), Outcomes: matrix.ExtractPRN(text)}
	if f.Outcomes == nil {
		f.Outcomes = []string{}
	}
	if m := reECTS.FindStringSubmatch(text); m != nil {
		s := m[1]
		if s == "" {
			s = m[2]
		}
		if v, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64); err == nil && v > 0 && v <= 60 {
			f.ECTS = v
		}
	}
	f.HasGrading, f.HasIntegrity, f.HasMethods = reGrading.MatchString(text), reIntegrity.MatchString(text), reMethods.MatchString(text)
	items := literature(text)
	f.Literature = len(items)
	for _, it := range items {
		best := 0
		for _, m := range reYear.FindAllStringSubmatch(it, -1) {
			if y, _ := strconv.Atoi(m[1]); y > best && y <= year+1 {
				best = y
			}
		}
		if best >= year-RecentYears {
			f.LitRecent++
		}
	}
	return f
}

// Check повертає знахідки правил. credits — кредити компонента за матрицею ОП (0 — невідомо).
func Check(name, text string, f Facts, credits float64) []Finding {
	var out []Finding
	add := func(c int, sev, kind, format string, a ...any) {
		out = append(out, Finding{Criterion: c, Severity: sev, Kind: kind, Text: fmt.Sprintf(format, a...)})
	}
	if f.Chars < 800 {
		add(2, "MINOR", "INCOMPLETE", "РПНД «%s» надто короткий (%d символів) — ймовірно, прочитано не весь файл або документ неповний.", name, f.Chars)
	}
	// критерій 2: структура й зміст
	switch {
	case f.ECTS == 0:
		add(2, "MINOR", "INCOMPLETE", "У РПНД «%s» не вказано обсяг у кредитах ЄКТС.", name)
	case credits > 0 && f.ECTS != credits:
		add(2, "CRITICAL", "TECHNICAL", "У РПНД «%s» обсяг %.4g кредитів, а в матриці ОП — %.4g.", name, f.ECTS, credits)
	}
	if len(f.Outcomes) == 0 {
		add(2, "MINOR", "INCOMPLETE", "У РПНД «%s» не названо програмних результатів навчання (ПРН), яких досягає дисципліна.", name)
	}
	if !f.HasMethods {
		add(2, "INFO", "INCOMPLETE", "У РПНД «%s» не видно методів і форм навчання (лекції, практичні тощо).", name)
	}
	// критерій 5: контроль і доброчесність
	if !f.HasGrading {
		add(5, "MINOR", "INCOMPLETE", "У РПНД «%s» не знайдено шкали й критеріїв оцінювання.", name)
	}
	if !f.HasIntegrity {
		add(5, "MINOR", "MISSING_EVIDENCE", "У РПНД «%s» немає згадки про академічну доброчесність.", name)
	}
	// критерій 7: ресурси
	switch {
	case f.Literature == 0:
		add(7, "MINOR", "INCOMPLETE", "У РПНД «%s» не знайдено списку літератури (розділ «Рекомендована література» чи подібний).", name)
	case f.Literature < MinLit:
		add(7, "INFO", "INCOMPLETE", "У РПНД «%s» лише %d джерел у списку літератури.", name, f.Literature)
	default:
		if pct := f.LitRecent * 100 / f.Literature; pct < MinRecent {
			add(7, "MINOR", "OUTDATED", "У РПНД «%s» лише %d%% джерел (%d із %d) видано за останні %d років.", name, pct, f.LitRecent, f.Literature, RecentYears)
		}
	}
	return out
}

// ---------- схожість текстів ----------

var reWord = regexp.MustCompile(`[\p{L}\p{N}']+`)

// shingles повертає множину 6-слівних послідовностей (без чисел-переліків, у нижньому регістрі).
func shingles(text string) map[string]struct{} {
	words := reWord.FindAllString(strings.ToLower(text), -1)
	set := map[string]struct{}{}
	const k = 6
	for i := 0; i+k <= len(words); i++ {
		set[strings.Join(words[i:i+k], " ")] = struct{}{}
	}
	return set
}

// Similar — пара схожих документів.
type Similar struct {
	A, B string
	Pct  int
}

// Duplicates знаходить пари документів зі схожістю не нижче thr відсотків (мірою Жаккара за 6-слівними послідовностями).
func Duplicates(texts map[string]string, thr int) []Similar {
	ids := make([]string, 0, len(texts))
	sh := map[string]map[string]struct{}{}
	for id, t := range texts {
		ids = append(ids, id)
		sh[id] = shingles(t)
	}
	sort.Strings(ids)
	var out []Similar
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			a, b := sh[ids[i]], sh[ids[j]]
			if len(a) < 30 || len(b) < 30 {
				continue
			}
			small, big := a, b
			if len(small) > len(big) {
				small, big = big, small
			}
			inter := 0
			for k := range small {
				if _, ok := big[k]; ok {
					inter++
				}
			}
			union := len(a) + len(b) - inter
			if pct := inter * 100 / union; pct >= thr {
				out = append(out, Similar{ids[i], ids[j], pct})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Pct > out[j].Pct })
	return out
}

// Quote повертає уривок навколо першої ознаки (для показу в знахідці), якщо вона є.
func Quote(text string, kind string) string {
	switch kind {
	case "grading":
		return quoteAround(text, reGrading)
	case "integrity":
		return quoteAround(text, reIntegrity)
	}
	return ""
}
