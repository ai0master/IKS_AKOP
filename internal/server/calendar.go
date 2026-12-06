package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"akop/internal/calendar"
	"akop/internal/project"
)

var (
	dlMu  sync.Mutex
	dlSeq int
)

func newDeadlineID() string {
	dlMu.Lock()
	defer dlMu.Unlock()
	dlSeq++
	return fmt.Sprintf("d-%d-%d", time.Now().UnixNano()/1e6, dlSeq)
}

// getCalendar — GET /api/calendar: усі дати (терміни зауважень, чинність доказів, власні терміни) + виконані власні.
func (s *Server) getCalendar(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	now := s.St.Now()
	var done []project.Deadline
	for _, d := range p.Case.Deadlines {
		if d.Done && !d.Deleted {
			done = append(done, d)
		}
	}
	writeJSON(w, 200, map[string]any{"today": now.Format("2006-01-02"), "events": calendar.Collect(p, now), "done": done})
}

// getCalendarICS — GET /api/calendar.ics: файл для імпорту в Outlook, Google Calendar тощо.
func (s *Server) getCalendarICS(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	now := s.St.Now()
	b := calendar.ICS(calendar.Collect(p, now), "АКОП: "+p.Program.Name, now)
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="akop-terminy.ics"`)
	_, _ = w.Write(b)
}

func checkDeadline(date, title, note string) error {
	if !reDate.MatchString(date) {
		return fmt.Errorf("%w: дата має бути у форматі РРРР-ММ-ДД", project.ErrInvalid)
	}
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return fmt.Errorf("%w: такої дати немає", project.ErrInvalid)
	}
	if strings.TrimSpace(title) == "" {
		return fmt.Errorf("%w: потрібна назва терміну", project.ErrInvalid)
	}
	if err := tooLong(title, project.MaxDeadlineTitle, "назва"); err != nil {
		return err
	}
	return tooLong(note, project.MaxDeadlineNote, "примітка")
}

// addDeadline — POST /api/deadlines {title,date,note}.
func (s *Server) addDeadline(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title string `json:"title"`
		Date  string `json:"date"`
		Note  string `json:"note"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	b.Title, b.Note = strings.TrimSpace(b.Title), strings.TrimSpace(b.Note)
	if err := checkDeadline(b.Date, b.Title, b.Note); err != nil {
		fail(w, err)
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Deadlines = append(p.Case.Deadlines, project.Deadline{ID: newDeadlineID(), Date: b.Date, Title: b.Title, Note: b.Note, UpdatedAt: now.UTC().Format(time.RFC3339)})
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getCalendar(w, r)
}

// updateDeadline — PUT /api/deadlines/{id}: змінює назву, дату, примітку чи ознаку «виконано».
func (s *Server) updateDeadline(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title *string `json:"title"`
		Date  *string `json:"date"`
		Note  *string `json:"note"`
		Done  *bool   `json:"done"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		for i := range p.Case.Deadlines {
			d := &p.Case.Deadlines[i]
			if d.ID != id || d.Deleted {
				continue
			}
			if b.Title != nil {
				d.Title = strings.TrimSpace(*b.Title)
			}
			if b.Date != nil {
				d.Date = *b.Date
			}
			if b.Note != nil {
				d.Note = strings.TrimSpace(*b.Note)
			}
			if b.Done != nil {
				d.Done = *b.Done
			}
			if err := checkDeadline(d.Date, d.Title, d.Note); err != nil {
				return err
			}
			d.UpdatedAt = now.UTC().Format(time.RFC3339)
			return nil
		}
		return errors.New("термін не знайдено")
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getCalendar(w, r)
}

// deleteDeadline — DELETE /api/deadlines/{id}: позначає видаленим (щоб видалення дійшло на інший ПК при злитті).
func (s *Server) deleteDeadline(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		for i := range p.Case.Deadlines {
			if d := &p.Case.Deadlines[i]; d.ID == id && !d.Deleted {
				d.Deleted, d.UpdatedAt = true, now.UTC().Format(time.RFC3339)
				return nil
			}
		}
		return errors.New("термін не знайдено")
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getCalendar(w, r)
}
