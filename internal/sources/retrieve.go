package sources

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Chunk — уривок тексту одного файлу.
type Chunk struct {
	DocID   string `json:"docId"`
	DocName string `json:"docName"`
	Heading string `json:"heading"`
	Text    string `json:"text"`
	Pos     int    `json:"pos"`  // порядковий номер у файлі
	Page    int    `json:"page"` // сторінка PDF (0 — невідомо)
}

var pageRe = regexp.MustCompile(`^\[с\. (\d+)\]$`)

const (
	chunkTarget = 700
	chunkMax    = 1100
)

// SplitChunks ділить текст на уривки за абзацами, зберігаючи найближчий заголовок.
func SplitChunks(docID, docName, text string) []Chunk {
	var out []Chunk
	var heading string
	var buf strings.Builder
	pos, page := 0, 0
	pageAt := 0 // сторінка, на якій уривок почався
	flush := func() {
		t := strings.TrimSpace(buf.String())
		buf.Reset()
		if utf8.RuneCountInString(t) < 20 {
			pageAt = page
			return
		}
		out = append(out, Chunk{DocID: docID, DocName: docName, Heading: heading, Text: t, Pos: pos, Page: pageAt})
		pos++
		pageAt = page // наступний уривок почнеться на поточній сторінці
	}
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if m := pageRe.FindStringSubmatch(line); m != nil { // службовий рядок «[с. N]» від читача PDF
			flush()
			page, _ = strconv.Atoi(m[1])
			pageAt = page
			continue
		}
		if strings.HasPrefix(line, "# ") {
			flush()
			heading = strings.TrimPrefix(line, "# ")
			buf.WriteString(heading)
			buf.WriteByte('\n')
			continue
		}
		for _, part := range splitLong(line, chunkMax) {
			if utf8.RuneCountInString(buf.String())+utf8.RuneCountInString(part) > chunkTarget && buf.Len() > 0 {
				flush()
			}
			buf.WriteString(part)
			buf.WriteByte('\n')
		}
	}
	flush()
	return out
}

func splitLong(s string, max int) []string {
	r := []rune(s)
	if len(r) <= max {
		return []string{s}
	}
	var parts []string
	for len(r) > max {
		cut := max
		for i := max; i > max/2; i-- { // шукаємо кінець речення
			if r[i-1] == '.' || r[i-1] == ';' || r[i-1] == '!' || r[i-1] == '?' {
				cut = i
				break
			}
		}
		parts = append(parts, strings.TrimSpace(string(r[:cut])))
		r = r[cut:]
	}
	if len(r) > 0 {
		parts = append(parts, strings.TrimSpace(string(r)))
	}
	return parts
}

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`та але або що які яка який яке для від при про під над між після перед через його її їх цей ця це ці той там тут як так вже ще також лише тільки має мають можуть може буде були було бути є на по за до із зі із у в з і й а не ні чи це`) {
		stop[w] = true
	}
}

// tokens повертає основи слів (перші 6 літер) — грубий, але стійкий до відмінків стемінг.
func tokens(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		n := utf8.RuneCountInString(w)
		if stop[w] || (n < 3 && !(n == 2 && strings.ContainsAny(w, "0123456789"))) { // числа з двох цифр важливі
			continue
		}
		r := []rune(w)
		if len(r) > 6 {
			r = r[:6]
		}
		out = append(out, string(r))
	}
	return out
}

// Hit — підібраний уривок із оцінкою.
type Hit struct {
	Chunk
	Score float64 `json:"score"`
	idx   int
}

// Search підбирає найрелевантніші уривки (BM25) із сумарним обсягом до budget символів.
// Повертає уривки в порядку їх розташування у файлах. Якщо збігів немає — порожній список.
func Search(chunks []Chunk, query string, budget, maxHits int) []Hit {
	q := tokens(query)
	if len(q) == 0 || len(chunks) == 0 {
		return nil
	}
	seen := map[string]bool{}
	var uq []string
	for _, t := range q {
		if !seen[t] {
			seen[t] = true
			uq = append(uq, t)
		}
	}
	n := float64(len(chunks))
	docTok := make([]map[string]int, len(chunks))
	lens := make([]float64, len(chunks))
	df := map[string]int{}
	var total float64
	for i, c := range chunks {
		m := map[string]int{}
		ts := tokens(c.Heading + " " + c.Text)
		for _, t := range ts {
			m[t]++
		}
		docTok[i] = m
		lens[i] = float64(len(ts))
		total += lens[i]
		for _, t := range uq {
			if m[t] > 0 {
				df[t]++
			}
		}
	}
	avg := total / n
	if avg == 0 {
		avg = 1
	}
	const k1, b = 1.5, 0.75
	var hits []Hit
	for i, c := range chunks {
		var sc float64
		matched := 0
		for _, t := range uq {
			f := float64(docTok[i][t])
			if f == 0 {
				continue
			}
			matched++
			idf := math.Log(1 + (n-float64(df[t])+0.5)/(float64(df[t])+0.5))
			sc += idf * (f * (k1 + 1)) / (f + k1*(1-b+b*lens[i]/avg))
		}
		if matched == 0 {
			continue
		}
		sc *= 1 + 0.15*float64(matched-1) // бонус за кілька різних збігів
		hits = append(hits, Hit{Chunk: c, Score: sc, idx: i})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Score > hits[j].Score })
	var picked []Hit
	used := 0
	for _, h := range hits {
		l := utf8.RuneCountInString(h.Text)
		if len(picked) >= maxHits || (used+l > budget && len(picked) > 0) {
			continue
		}
		picked = append(picked, h)
		used += l
	}
	sort.SliceStable(picked, func(i, j int) bool {
		return picked[i].idx < picked[j].idx
	})
	return picked
}
