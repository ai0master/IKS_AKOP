// Package expert розбирає текст звіту експертної групи (ЕГ) і експертного висновку ГЕР з порталу НАЗЯВО.
// Вхід — текст PDF, витягнутий у браузері: рядки через \n і позначки сторінок «[с. N]».
package expert

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"akop/internal/project"
)

// Вид документа.
const (
	KindEG  = "eg"
	KindGER = "ger"
)

// ErrUnknown — текст не схожий на звіт ЕГ чи висновок ГЕР.
var ErrUnknown = errors.New("це не схоже на звіт експертної групи чи експертний висновок ГЕР")

// Result — розібраний документ.
type Result struct {
	Kind        string
	ProgramID   string
	ProgramName string
	Visit       string // ЕГ: дати візиту
	Decision    string // ЕГ: «акредитація»; ГЕР: «умовну (відкладену) акредитацію»
	Date        string // ГЕР: дата висновку
	CaseNo      string // ГЕР: номер справи
	Votes       string // ГЕР: голосування
	Levels      []project.CritLevel
	Remarks     []project.Remark
}

type line struct {
	s    string
	page int
}

var (
	reFooter   = regexp.MustCompile(`^Сторінка \d+$`)
	rePage     = regexp.MustCompile(`^\[с\. (\d+)\]$`)
	reCrit     = regexp.MustCompile(`^Критерій (\d{1,2})\.?\s+[А-ЯІЇЄҐA-Z]`)
	reLevel    = regexp.MustCompile(`^Рівень\s+([A-FАВСЕ])\b`)
	reSubStart = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\s+(\S.*)$`)
	reNA       = regexp.MustCompile(`(?i)^(не застосовується|не застосовна|відсутні|відсутня|не виявлено|дані відсутні|немає)\.?$`)
)

func clean(text string) []line {
	var out []line
	page := 0
	for _, raw := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		s := strings.Join(strings.Fields(raw), " ")
		if s == "" || reFooter.MatchString(s) {
			continue
		}
		if m := rePage.FindStringSubmatch(s); m != nil {
			page, _ = strconv.Atoi(m[1])
			continue
		}
		out = append(out, line{s, page})
	}
	return out
}

func join(ls []line) string {
	parts := make([]string, len(ls))
	for i, l := range ls {
		parts[i] = l.s
	}
	return strings.Join(parts, " ")
}

func isNA(s string) bool { return s == "" || reNA.MatchString(strings.TrimSpace(s)) }

// Parse визначає вид документа і розбирає його.
func Parse(text string) (*Result, error) {
	ls := clean(text)
	head := ""
	for i, l := range ls {
		if i >= 60 {
			break
		}
		head += l.s + "\n"
	}
	low := strings.ToLower(head)
	switch {
	case strings.Contains(low, "експертний висновок") && strings.Contains(low, "експертної ради"):
		return parseGER(ls)
	case strings.Contains(low, "про результати акредитаційної експертизи"):
		return parseEG(ls)
	}
	return nil, ErrUnknown
}

func meta(r *Result, all string) {
	if m := regexp.MustCompile(`ID освітньої програми в ЄДЕБО\s+(\d+)`).FindStringSubmatch(all); m != nil {
		r.ProgramID = m[1]
	}
	if m := regexp.MustCompile(`Назва ОП\s+(.+?)\s+Галузь знань`).FindStringSubmatch(all); m != nil {
		r.ProgramName = strings.TrimSpace(m[1])
	}
}

func setLevel(r *Result, n int, f func(*project.CritLevel)) {
	for i := range r.Levels {
		if r.Levels[i].N == n {
			f(&r.Levels[i])
			return
		}
	}
	c := project.CritLevel{N: n}
	f(&c)
	r.Levels = append(r.Levels, c)
}

func levelOf(s string) string {
	s = strings.TrimSpace(s)
	if m := reLevel.FindStringSubmatch(s); m != nil {
		return strings.NewReplacer("А", "A", "В", "B", "С", "C", "Е", "E").Replace(m[1])
	}
	if reNA.MatchString(s) {
		return "—"
	}
	return ""
}

// ───────────────────────────── звіт ЕГ ─────────────────────────────

var (
	reEGStrength = regexp.MustCompile(`^Сильні сторони та позитивні практики у контексті Критерію (\d+)\.?$`)
	reEGWeak     = regexp.MustCompile(`^Слабкі сторони, недоліки та рекомендації щодо удосконалення у контексті Критерію (\d+)\.?$`)
	reEGLevel    = regexp.MustCompile(`^Рівень відповідності Критерію (\d+)\.?$`)
	reEGReason   = regexp.MustCompile(`^Обґрунтування рівня відповідності Критерію (\d+)\.?$`)
	reEGAnalysis = regexp.MustCompile(`^Загальний аналіз щодо Критерію (\d+):?$`)
	reSecIII     = regexp.MustCompile(`^III\.?\s*Аналіз`)
	reSecIV      = regexp.MustCompile(`^IV\.?\s*Інші спостереження`)
)

func parseEG(ls []line) (*Result, error) {
	r := &Result{Kind: KindEG}
	all := join(ls)
	meta(r, all)
	if m := regexp.MustCompile(`Дати візиту до ЗВО\s+(\d{2}\.\d{2}\.\d{4})\s*р?\.?\s*[–—-]\s*(\d{2}\.\d{2}\.\d{4})`).FindStringSubmatch(all); m != nil {
		r.Visit = m[1] + " – " + m[2]
	}
	if m := regexp.MustCompile(`рішенням експертної групи є\s+([^.]+?)\.`).FindStringSubmatch(all); m != nil {
		r.Decision = strings.TrimSpace(m[1])
	}
	start, end := -1, len(ls)
	for i, l := range ls {
		if start < 0 && reSecIII.MatchString(l.s) {
			start = i + 1
		} else if start >= 0 && reSecIV.MatchString(l.s) {
			end = i
			break
		}
	}
	if start < 0 {
		return nil, fmt.Errorf("%w: не знайдено розділ «III. Аналіз»", ErrUnknown)
	}
	type buf struct {
		strengths, weak, level, reason []line
	}
	bufs := map[int]*buf{}
	var order []int
	crit, field, expect := 0, "", 1
	for _, l := range ls[start:end] {
		if m := reCrit.FindStringSubmatch(l.s); m != nil {
			if n, _ := strconv.Atoi(m[1]); n == expect {
				crit, field, expect = n, "", expect+1
				bufs[n] = &buf{}
				order = append(order, n)
				continue
			}
		}
		if crit == 0 {
			continue
		}
		if m := reEGStrength.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == crit {
			field = "strengths"
			continue
		}
		if m := reEGWeak.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == crit {
			field = "weak"
			bufs[crit].weak = append(bufs[crit].weak, line{"", l.page}) // запам'ятати сторінку початку
			continue
		}
		if m := reEGLevel.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == crit {
			field = "level"
			continue
		}
		if m := reEGReason.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == crit {
			field = "reason"
			continue
		}
		if m := reEGAnalysis.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == crit {
			field = ""
			continue
		}
		b := bufs[crit]
		switch field {
		case "strengths":
			b.strengths = append(b.strengths, l)
		case "weak":
			b.weak = append(b.weak, l)
		case "level":
			b.level = append(b.level, l)
		case "reason":
			b.reason = append(b.reason, l)
		}
	}
	if len(order) == 0 {
		return nil, fmt.Errorf("%w: не знайдено жодного критерію", ErrUnknown)
	}
	for _, n := range order {
		b := bufs[n]
		lv := levelOf(join(b.level))
		strengths, reason := join(b.strengths), join(b.reason)
		setLevel(r, n, func(c *project.CritLevel) {
			c.EG = lv
			if !isNA(strengths) {
				c.Strengths = strengths
			}
			if !isNA(reason) {
				c.Reason = reason
			}
		})
		page := 0
		if len(b.weak) > 0 {
			page = b.weak[0].page
			b.weak = b.weak[1:]
		}
		if txt := join(b.weak); !isNA(txt) {
			r.Remarks = append(r.Remarks, newRemark(project.RemarkEG, n, "", project.KindWeakness, txt, page))
		}
	}
	return r, nil
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func newRemark(source string, crit int, sub, kind, text string, page int) project.Remark {
	return project.Remark{
		ID: project.RemarkID(source, crit, sub, kind, text), Source: source, Criterion: crit, Sub: sub,
		Kind: kind, Page: page, Status: project.StatusOpen, Text: text,
	}
}

// ───────────────────────────── висновок ГЕР ─────────────────────────────

var (
	reGERSec2 = regexp.MustCompile(`^2\.\s*Обґрунтування ГЕР$`)
	reGERSec3 = regexp.MustCompile(`^3\.\s*Рекомендації з подальшого`)
	reGERSec4 = regexp.MustCompile(`^4\.\s*Додатки`)
)

func parseGER(ls []line) (*Result, error) {
	r := &Result{Kind: KindGER}
	all := join(ls)
	meta(r, all)
	if m := regexp.MustCompile(`(\d{2}\.\d{2}\.\d{4})\s*р\.\s+Справа\s*№\s*(\S+)`).FindStringSubmatch(all); m != nil {
		r.Date, r.CaseNo = m[1], m[2]
	}
	if m := regexp.MustCompile(`РЕКОМЕНДУЄ\s+ухвалити рішення про\s+([^.]+?)\.`).FindStringSubmatch(all); m != nil {
		r.Decision = strings.TrimSpace(m[1])
	}
	if m := regexp.MustCompile(`За\s*[–—-]\s*(\d+)\s*,\s*Проти\s*[–—-]\s*(\d+)`).FindStringSubmatch(all); m != nil {
		r.Votes = "за " + m[1] + ", проти " + m[2]
	}
	s2, s3, s4 := -1, -1, len(ls)
	for i, l := range ls {
		switch {
		case s2 < 0 && reGERSec2.MatchString(l.s):
			s2 = i + 1
		case s2 >= 0 && s3 < 0 && reGERSec3.MatchString(l.s):
			s3 = i + 1
		case s3 >= 0 && reGERSec4.MatchString(l.s):
			s4 = i
		}
		if s4 != len(ls) {
			break
		}
	}
	if s2 < 0 {
		return nil, fmt.Errorf("%w: не знайдено розділ «Обґрунтування ГЕР»", ErrUnknown)
	}
	end2 := len(ls)
	if s3 >= 0 {
		end2 = s3 - 1
	}
	if err := parseGERSubs(r, ls[s2:end2]); err != nil {
		return nil, err
	}
	if s3 >= 0 {
		parseGERRecs(r, ls[s3:s4])
	}
	return r, nil
}

func parseGERSubs(r *Result, ls []line) error {
	crit, expect := 0, 1
	mode := "" // "eg", "ger" — наступний рядок є рівнем; "subs" — читаємо підкритерії
	lastMinor := 0
	type sub struct {
		code string
		page int
		text []line
	}
	var cur *sub
	flush := func() {
		if cur == nil {
			return
		}
		if txt := join(cur.text); !isNA(txt) {
			r.Remarks = append(r.Remarks, newRemark(project.RemarkGER, crit, cur.code, project.KindDefect, txt, cur.page))
		}
		cur = nil
	}
	found := 0
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		if m := reCrit.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == expect {
			flush()
			crit, expect, mode, lastMinor = expect, expect+1, "", 0
			found++
			continue
		}
		if crit == 0 {
			continue
		}
		switch {
		case l.s == "Рівень відповідності (експертна група)":
			flush()
			mode = "eg"
			continue
		case l.s == "Рівень відповідності (ГЕР)":
			mode = "ger"
			continue
		case l.s == "Обґрунтування ГЕР":
			mode = "subs"
			continue
		}
		switch mode {
		case "eg", "ger":
			lv := levelOf(l.s)
			n := crit
			setLevel(r, n, func(c *project.CritLevel) {
				if mode == "eg" {
					c.EG = lv
				} else {
					c.GER = lv
				}
			})
			mode = ""
		case "subs":
			m := reSubStart.FindStringSubmatch(l.s)
			if m != nil && atoi(m[1]) == crit && atoi(m[2]) > lastMinor && atoi(m[2]) <= lastMinor+3 {
				flush()
				lastMinor = atoi(m[2])
				code := m[1] + "." + m[2]
				rest := m[3]
				// заголовок підкритерію може займати кілька рядків; відокремлюємо його за еталонним формулюванням
				consumeTitle(code, &rest, ls, &i)
				cur = &sub{code: code, page: l.page}
				if rest != "" {
					cur.text = append(cur.text, line{rest, l.page})
				}
				continue
			}
			if cur != nil {
				cur.text = append(cur.text, l)
			}
		}
	}
	flush()
	if found == 0 {
		return fmt.Errorf("%w: не знайдено жодного критерію", ErrUnknown)
	}
	return nil
}

// consumeTitle забирає з рядків (починаючи з поточного) заголовок підкритерію і лишає в rest початок обґрунтування.
// Індекс *i пересувається на останній рядок заголовка.
func consumeTitle(code string, rest *string, ls []line, i *int) int {
	title, ok := subTitles[code]
	if !ok {
		// невідома редакція: заголовок — перший рядок і наступні, що продовжують речення з малої літери
		for *i+1 < len(ls) {
			nx := ls[*i+1].s
			r, _ := utf8.DecodeRuneInString(nx)
			if !unicode.IsLower(r) || reSubStart.MatchString(nx) {
				break
			}
			*rest += " " + nx
			*i++
		}
		// спроба відрізати «не застосовується», приклеєне до заголовка
		if k := strings.LastIndex(*rest, " не застосовується"); k > 0 && strings.HasSuffix(*rest, "не застосовується") {
			*rest = "не застосовується"
		} else {
			*rest = ""
		}
		return 0
	}
	need := key(title)
	got := key(*rest)
	cur := *rest
	for len([]rune(got)) < len([]rune(need)) && *i+1 < len(ls) {
		nx := ls[*i+1].s
		if !strings.HasPrefix(need, key(cur+" "+nx)) && !strings.HasPrefix(key(cur+" "+nx), need) {
			break // рядок не продовжує заголовок
		}
		cur += " " + nx
		got = key(cur)
		*i++
	}
	if len([]rune(got)) >= len([]rune(need)) && strings.HasPrefix(got, need) {
		*rest = strings.TrimSpace(cutKey(cur, len([]rune(need))))
		return 1
	}
	*rest = ""
	return 0
}

// key лишає в рядку тільки літери й цифри в нижньому регістрі.
func key(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// cutKey повертає залишок рядка після n значущих (літер і цифр) символів.
func cutKey(s string, n int) string {
	cnt := 0
	for i, r := range s {
		alnum := unicode.IsLetter(r) || unicode.IsDigit(r)
		if cnt >= n && alnum {
			return s[i:]
		}
		if alnum {
			cnt++
		}
	}
	return ""
}

func parseGERRecs(r *Result, ls []line) {
	crit, expect, critPage := 0, 1, 0
	var cur []line
	flush := func() {
		if crit == 0 {
			return
		}
		txt := join(cur)
		cur = nil
		if isNA(txt) {
			return
		}
		for _, item := range splitNumbered(txt) {
			r.Remarks = append(r.Remarks, newRemark(project.RemarkGER, crit, "", project.KindRecommendation, item, critPage))
		}
	}
	for _, l := range ls {
		if m := reCrit.FindStringSubmatch(l.s); m != nil && atoi(m[1]) == expect {
			flush()
			crit, expect, critPage = expect, expect+1, l.page
			continue
		}
		if crit > 0 {
			cur = append(cur, l)
		}
	}
	flush()
}

// splitNumbered ділить «1. … 2. … 3. …» на пункти; нумерація має йти підряд.
func splitNumbered(s string) []string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "1. ") {
		return []string{s}
	}
	var pos []int
	idx, next := 0, 1
	for {
		pat := strconv.Itoa(next) + ". "
		at := 0
		if next > 1 {
			found := false
			from := idx
			for from < len(s) {
				k := strings.Index(s[from:], " "+pat)
				if k < 0 {
					break
				}
				a := from + k + 1
				if r, _ := utf8.DecodeRuneInString(s[a+len(pat):]); r != utf8.RuneError && !unicode.IsLower(r) {
					at, found = a, true
					break
				}
				from = a + len(pat)
			}
			if !found {
				break
			}
		}
		pos = append(pos, at)
		idx = at + len(pat)
		next++
	}
	var items []string
	for k, p := range pos {
		e := len(s)
		if k+1 < len(pos) {
			e = pos[k+1]
		}
		seg := strings.TrimSpace(s[p:e])
		seg = strings.TrimSpace(seg[len(strconv.Itoa(k+1))+1:])
		if seg != "" {
			items = append(items, seg)
		}
	}
	if len(items) == 0 {
		return []string{s}
	}
	return items
}
