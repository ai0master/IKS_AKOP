package server

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"akop/internal/calendar"
	"akop/internal/project"
)

// Notice — сповіщення в застосунку (без пошти: застосунок локальний, листи не надсилаються).
type Notice struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Severity string `json:"severity"` // info | warn | urgent
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Tab      string `json:"tab,omitempty"`
	Ref      string `json:"ref,omitempty"`
	Read     bool   `json:"read"`
}

func nid(parts ...string) string {
	h := sha1.Sum([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:8])
}

func clipStr(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// notices обчислює сповіщення для користувача з його ролі та стану справи; нічого не зберігає.
func (s *Server) notices(p *project.Project, me who, now time.Time) []Notice {
	if me.Role == project.RoleExpert {
		return nil
	}
	var out []Notice
	add := func(n Notice) { out = append(out, n) }
	fw := s.St.FW
	manager := me.Role == project.RoleGuarantor || me.Role == project.RoleQuality || me.Role == project.RoleAdmin

	// дати: прострочені й найближчі 7 днів
	for _, ev := range calendar.Collect(p, now) {
		if ev.Days > 7 {
			continue
		}
		sev := "info"
		switch {
		case ev.Late:
			sev = "urgent"
		case ev.Days <= 3:
			sev = "warn"
		}
		when := fmt.Sprintf("за %d дн.", ev.Days)
		switch {
		case ev.Late:
			when = fmt.Sprintf("прострочено на %d дн.", -ev.Days)
		case ev.Days == 0:
			when = "сьогодні"
		}
		add(Notice{ID: nid("cal", ev.UID, ev.Date), Kind: "deadline", Severity: sev, Title: ev.Title, Detail: ev.Date + " — " + when, Tab: ev.Tab, Ref: ev.Ref})
	}
	// зміна стану справи
	if p.Case.StateAt != "" && p.Case.State != project.StateDraft {
		add(Notice{ID: nid("state", p.Case.State, p.Case.StateAt), Kind: "state", Severity: "info", Title: "Справа у стані «" + project.StateTitle(p.Case.State) + "»", Detail: p.Case.StateAt[:10], Tab: "overview"})
	}

	switch me.Role {
	case project.RoleExecutor:
		for _, n := range fw.Fields(p.Program.Level) {
			a := p.Find(n.Code)
			if a == nil || !project.SameName(a.Assignee, me.Name) {
				continue
			}
			st := p.FieldState(n.Code)
			if oc := p.OpenComments(n.Code); len(oc) > 0 {
				add(Notice{ID: nid("fix", n.Code, oc[len(oc)-1].ID), Kind: "comment", Severity: "warn", Title: fmt.Sprintf("Поле %s: є зауваження аудиту (%d)", n.Code, len(oc)), Detail: clipStr(oc[len(oc)-1].Text, 160), Tab: "fill", Ref: n.Code})
				continue
			}
			if st == project.FSNotStarted || st == project.FSInProgress {
				add(Notice{ID: nid("assign", n.Code, a.AssigneeAt), Kind: "task", Severity: "info", Title: fmt.Sprintf("Вам призначено поле %s", n.Code), Detail: n.Title, Tab: "fill", Ref: n.Code})
			}
		}
	case project.RoleAuditor:
		queue := 0
		var sig []string
		if p.Case.State == project.StateInternalAudit {
			for _, n := range fw.Fields(p.Program.Level) {
				if a := p.Find(n.Code); a != nil && a.Ready && !p.IsVerified(n.Code) && len(p.OpenComments(n.Code)) == 0 {
					queue++
					sig = append(sig, n.Code)
				}
			}
		}
		if queue > 0 {
			add(Notice{ID: nid("queue", strings.Join(sig, ",")), Kind: "audit", Severity: "warn", Title: fmt.Sprintf("На перевірці аудитора: %d полів", queue), Tab: "audit"})
		}
		for _, c := range p.Case.Comments {
			if c.Status == project.CommentResolved && c.Kind != project.CommentPlain {
				add(Notice{ID: nid("resolved", c.ID, c.UpdatedAt), Kind: "comment", Severity: "info", Title: fmt.Sprintf("Поле %s: зауваження позначено виправленим", c.Code), Detail: clipStr(c.Resolution, 160), Tab: "audit", Ref: c.Code})
			}
		}
	case project.RoleHead, project.RoleQuality, project.RoleGuarantor, project.RoleAdmin:
		if p.Case.State == project.StateApprovalPending {
			for _, st := range p.Case.Approval.Steps {
				if st.Status == project.StepPending && st.Role == me.Role {
					add(Notice{ID: nid("approval", fmt.Sprint(p.Case.Approval.Round), fmt.Sprint(st.N)), Kind: "approval", Severity: "urgent", Title: "Очікує вашого рішення: " + st.Title, Tab: "approval"})
				}
			}
		}
	}

	if manager {
		// поля, подані виконавцями гаранту
		for _, n := range fw.Fields(p.Program.Level) {
			a := p.Find(n.Code)
			if a != nil && a.SubmittedHash != "" && a.SubmittedHash == a.Hash && !a.Ready {
				add(Notice{ID: nid("submitted", n.Code, a.SubmittedHash), Kind: "submitted", Severity: "info", Title: fmt.Sprintf("Поле %s подано вам на перевірку", n.Code), Detail: strings.TrimSpace(a.SubmittedBy), Tab: "fill", Ref: n.Code})
			}
		}
		// докази з бібліотеки, для яких вийшла нова версія
		libs := map[string]int{}
		for _, d := range s.Lib.List() {
			libs[d.ID] = d.Version
			if d.ValidUntil != "" {
				if t, err := time.Parse(dayLayoutServer, d.ValidUntil); err == nil {
					days := int(t.Sub(startOfDay(now)).Hours() / 24)
					if days <= 30 {
						sev := "warn"
						if days < 0 {
							sev = "urgent"
						}
						add(Notice{ID: nid("libexp", d.ID, d.ValidUntil), Kind: "library", Severity: sev, Title: "Бібліотека: документ «" + clipStr(d.Title, 80) + "» " + map[bool]string{true: "втратив чинність", false: "скоро втратить чинність"}[days < 0], Detail: d.ValidUntil, Tab: "library"})
					}
				}
			}
		}
		for _, e := range p.Case.Evidence {
			if v, ok := libs[e.LibraryID]; ok && e.LibraryID != "" && e.LibVersion < v {
				add(Notice{ID: nid("stale", e.ID, fmt.Sprint(v)), Kind: "library", Severity: "warn", Title: "Доказ «" + clipStr(e.Title, 80) + "»: у бібліотеці є новіша версія", Detail: "Оновіть доказ на вкладці «Докази»", Tab: "evidence", Ref: e.ID})
			}
			if e.Kind == "URL" && e.CheckAt != "" && (e.CheckError != "" || e.CheckCode >= 400) && e.Purpose == "" {
				add(Notice{ID: nid("link", e.ID, e.CheckAt), Kind: "link", Severity: "warn", Title: "Посилання не відкривається: " + clipStr(e.Title, 80), Detail: strings.TrimSpace(fmt.Sprintf("HTTP %d %s", e.CheckCode, e.CheckError)), Tab: "evidence", Ref: e.ID})
			}
		}
		// відкриті запити ЕГ зі строком
		for _, r := range p.Case.Requests {
			if r.Deleted || r.Status != project.ReqOpen {
				continue
			}
			t, err := time.Parse(dayLayoutServer, r.Due)
			if r.Due == "" || err != nil {
				add(Notice{ID: nid("req", r.ID), Kind: "request", Severity: "info", Title: "Відкритий запит ЕГ від " + r.Date, Detail: clipStr(r.Text, 140), Tab: "remarks", Ref: r.ID})
				continue
			}
			days := int(t.Sub(startOfDay(now)).Hours() / 24)
			if days <= 7 {
				sev := "warn"
				if days < 0 {
					sev = "urgent"
				}
				add(Notice{ID: nid("req", r.ID, r.Due), Kind: "request", Severity: sev, Title: "Запит ЕГ: строк відповіді " + r.Due, Detail: clipStr(r.Text, 140), Tab: "remarks", Ref: r.ID})
			}
		}
	}
	rank := map[string]int{"urgent": 0, "warn": 1, "info": 2}
	sort.SliceStable(out, func(i, j int) bool { return rank[out[i].Severity] < rank[out[j].Severity] })
	return out
}

const dayLayoutServer = "2006-01-02"

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// ---------- прочитані ----------

func (s *Server) readKey(me who) string {
	return me.Role + "|" + strings.ToLower(strings.TrimSpace(me.Name))
}

func (s *Server) readSet(key string) map[string]bool {
	out := map[string]bool{}
	b, err := os.ReadFile(filepath.Join(s.St.Dir(), "notifications.json"))
	if err != nil {
		return out
	}
	var all map[string][]string
	if json.Unmarshal(b, &all) != nil {
		return out
	}
	for _, id := range all[key] {
		out[id] = true
	}
	return out
}

func (s *Server) saveRead(key string, ids map[string]bool) error {
	path := filepath.Join(s.St.Dir(), "notifications.json")
	all := map[string][]string{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &all)
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	sort.Strings(list)
	if len(list) > 1000 {
		list = list[len(list)-1000:]
	}
	all[key] = list
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// listNotifications — GET /api/notifications.
func (s *Server) listNotifications(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		writeJSON(w, 200, map[string]any{"items": []Notice{}, "unread": 0})
		return
	}
	me := s.who()
	s.nmu.Lock()
	defer s.nmu.Unlock()
	read := s.readSet(s.readKey(me))
	items := s.notices(p, me, s.St.Now())
	unread := 0
	for i := range items {
		items[i].Read = read[items[i].ID]
		if !items[i].Read {
			unread++
		}
	}
	if items == nil {
		items = []Notice{}
	}
	writeJSON(w, 200, map[string]any{"items": items, "unread": unread})
}

// readNotifications — POST /api/notifications/read {ids:[…]} або {all:true}.
func (s *Server) readNotifications(w http.ResponseWriter, r *http.Request) {
	var b struct {
		IDs []string `json:"ids"`
		All bool     `json:"all"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	me := s.who()
	s.nmu.Lock()
	key := s.readKey(me)
	set := s.readSet(key)
	cur := map[string]bool{}
	for _, n := range s.notices(p, me, s.St.Now()) {
		cur[n.ID] = true
	}
	if b.All {
		for id := range cur {
			set[id] = true
		}
	}
	for _, id := range b.IDs {
		set[id] = true
	}
	// забуваємо прочитані, яких уже немає серед актуальних (щоб файл не ріс)
	for id := range set {
		if !cur[id] {
			delete(set, id)
		}
	}
	err = s.saveRead(key, set)
	s.nmu.Unlock()
	if err != nil {
		fail(w, err)
		return
	}
	s.listNotifications(w, r)
}
