// Package diff порівнює тексти (по словах) і два стани справи (поля, докази, факти, зауваження).
package diff

import (
	"regexp"
	"strings"
)

// Операції сегмента.
const (
	Eq  = "="
	Add = "+"
	Del = "-"
)

// Seg — відрізок тексту з операцією.
type Seg struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

var reTok = regexp.MustCompile(`\s+|[^\s]+`)

// maxCells — найбільший розмір таблиці LCS; для більших відмінностей показуємо заміну цілком.
const maxCells = 4_000_000

// Words порівнює тексти по словах і пробілах. Сусідні однакові операції зливаються.
func Words(a, b string) []Seg {
	if a == b {
		if a == "" {
			return nil
		}
		return []Seg{{Eq, a}}
	}
	x, y := reTok.FindAllString(a, -1), reTok.FindAllString(b, -1)
	// спільні початок і кінець
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	var segs []Seg
	push := func(op string, toks []string) {
		if len(toks) == 0 {
			return
		}
		t := strings.Join(toks, "")
		if n := len(segs); n > 0 && segs[n-1].Op == op {
			segs[n-1].Text += t
			return
		}
		segs = append(segs, Seg{op, t})
	}
	push(Eq, x[:pre])
	switch {
	case len(mx) == 0:
		push(Add, my)
	case len(my) == 0:
		push(Del, mx)
	case len(mx)*len(my) > maxCells:
		push(Del, mx)
		push(Add, my)
	default:
		lcs(mx, my, push)
	}
	push(Eq, x[len(x)-suf:])
	return segs
}

func lcs(x, y []string, push func(op string, toks []string)) {
	n, m := len(x), len(y)
	w := m + 1
	t := make([]uint16, (n+1)*w) // довжини до 65535 слів
	if n > 65000 || m > 65000 {
		push(Del, x)
		push(Add, y)
		return
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case x[i] == y[j]:
				t[i*w+j] = t[(i+1)*w+j+1] + 1
			case t[(i+1)*w+j] >= t[i*w+j+1]:
				t[i*w+j] = t[(i+1)*w+j]
			default:
				t[i*w+j] = t[i*w+j+1]
			}
		}
	}
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case x[i] == y[j]:
			push(Eq, x[i:i+1])
			i++
			j++
		case t[(i+1)*w+j] >= t[i*w+j+1]:
			push(Del, x[i:i+1])
			i++
		default:
			push(Add, y[j:j+1])
			j++
		}
	}
	push(Del, x[i:])
	push(Add, y[j:])
}

// Stat рахує, скільки слів додано й видалено.
func Stat(segs []Seg) (added, removed int) {
	for _, s := range segs {
		n := len(strings.Fields(s.Text))
		switch s.Op {
		case Add:
			added += n
		case Del:
			removed += n
		}
	}
	return
}
