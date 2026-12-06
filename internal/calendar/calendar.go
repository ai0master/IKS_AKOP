// Package calendar збирає в один список усі дати, за якими стежить гарант: терміни усунення зауважень,
// закінчення чинності доказів і власні терміни; і вміє віддати їх файлом .ics для будь-якого календаря.
package calendar

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/project"
)

// Види подій.
const (
	KindRemark   = "remark"
	KindEvidence = "evidence"
	KindDeadline = "deadline"
)

// Event — одна дата в календарі.
type Event struct {
	UID    string `json:"uid"`
	Kind   string `json:"kind"`
	Date   string `json:"date"` // РРРР-ММ-ДД
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Ref    string `json:"ref"`            // id зауваження, доказу чи терміну
	Tab    string `json:"tab"`            // де відкрити
	Days   int    `json:"days"`           // днів до дати (від'ємне — прострочено)
	Late   bool   `json:"late"`           // дата минула, а справа не закрита
	Done   bool   `json:"done,omitempty"` // тільки для власних термінів, якщо їх просять показати з виконаними
}

func day(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	return t, err == nil
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

var srcName = map[string]string{project.RemarkEG: "ЕГ", project.RemarkGER: "ГЕР", project.RemarkOwn: "власне"}

// Collect повертає події за датою (спершу найближчі). Прострочені лишаються в списку, виконане — ні.
func Collect(p *project.Project, now time.Time) []Event {
	today := startOfDay(now)
	var out []Event
	add := func(e Event) {
		d, _ := day(e.Date)
		e.Date = d.Format("2006-01-02")
		e.Days = int(d.Sub(today).Hours() / 24)
		e.Late = e.Days < 0
		out = append(out, e)
	}
	for _, r := range p.Case.Remarks {
		if r.Status != project.StatusOpen && r.Status != project.StatusProgress {
			continue
		}
		if _, ok := day(r.Due); !ok {
			continue
		}
		title := fmt.Sprintf("Усунути зауваження (%s, критерій %d", srcName[r.Source], r.Criterion)
		if r.Sub != "" {
			title += ", " + r.Sub
		}
		title += ")"
		det := clip(r.Text, 300)
		if r.Owner != "" {
			det = "Відповідальний: " + r.Owner + ". " + det
		}
		add(Event{UID: "remark-" + r.ID, Kind: KindRemark, Date: r.Due, Title: title, Detail: det, Ref: r.ID, Tab: "remarks"})
	}
	used := map[string]bool{}
	for _, l := range p.Case.Links {
		used[l.Evidence] = true
	}
	for _, e := range p.Case.Evidence {
		if _, ok := day(e.ValidUntil); !ok {
			continue
		}
		det := "Документ перестає бути чинним."
		if !used[e.ID] {
			det += " (не прив'язаний до жодного поля)"
		}
		add(Event{UID: "evidence-" + e.ID, Kind: KindEvidence, Date: e.ValidUntil, Title: "Закінчується чинність: " + clip(e.Title, 120), Detail: det, Ref: e.ID, Tab: "evidence"})
	}
	for _, d := range p.Case.Deadlines {
		if d.Deleted || d.Done {
			continue
		}
		if _, ok := day(d.Date); !ok {
			continue
		}
		add(Event{UID: "deadline-" + d.ID, Kind: KindDeadline, Date: d.Date, Title: d.Title, Detail: d.Note, Ref: d.ID, Tab: "calendar"})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].UID < out[j].UID
	})
	if out == nil {
		out = []Event{}
	}
	return out
}

// ICS формує файл iCalendar (RFC 5545) із подіями на цілий день і нагадуванням за 7 днів.
func ICS(events []Event, name string, now time.Time) []byte {
	var sb strings.Builder
	line := func(s string) {
		for _, l := range fold(s) {
			sb.WriteString(l)
			sb.WriteString("\r\n")
		}
	}
	stamp := now.UTC().Format("20060102T150405Z")
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//ІКС АКОП//Терміни//UK")
	line("CALSCALE:GREGORIAN")
	line("METHOD:PUBLISH")
	line("X-WR-CALNAME:" + esc(name))
	for _, e := range events {
		d, ok := day(e.Date)
		if !ok {
			continue
		}
		line("BEGIN:VEVENT")
		line("UID:" + e.UID + "@akop.local")
		line("DTSTAMP:" + stamp)
		line("DTSTART;VALUE=DATE:" + d.Format("20060102"))
		line("DTEND;VALUE=DATE:" + d.AddDate(0, 0, 1).Format("20060102"))
		line("SUMMARY:" + esc(e.Title))
		if e.Detail != "" {
			line("DESCRIPTION:" + esc(e.Detail))
		}
		line("TRANSP:TRANSPARENT")
		line("BEGIN:VALARM")
		line("ACTION:DISPLAY")
		line("DESCRIPTION:" + esc(e.Title))
		line("TRIGGER:-P7D")
		line("END:VALARM")
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	return []byte(sb.String())
}

// esc екранує текстове значення за RFC 5545.
func esc(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, ";", `\;`)
	s = strings.ReplaceAll(s, ",", "\\,")
	s = strings.ReplaceAll(s, "\r\n", "\\n")
	s = strings.ReplaceAll(s, "\n", "\\n")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

// fold ділить рядок на частини до 75 октетів (кожна наступна починається з пробілу), не розрізаючи символів.
func fold(s string) []string {
	const max = 75
	if len(s) <= max {
		return []string{s}
	}
	var out []string
	cur := ""
	limit := max
	for _, r := range s {
		if len(cur)+utf8.RuneLen(r) > limit {
			out = append(out, cur)
			cur = " "
			limit = max
		}
		cur += string(r)
	}
	if cur != " " {
		out = append(out, cur)
	}
	return out
}
