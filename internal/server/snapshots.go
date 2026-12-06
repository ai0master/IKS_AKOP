package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"akop/internal/diff"
	"akop/internal/project"
	"akop/internal/store"
)

func failSnap(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNoSnapshot) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	fail(w, err)
}

// listSnapshots — GET /api/snapshots.
func (s *Server) listSnapshots(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"snapshots": s.St.ListSnapshots()})
}

// createSnapshot — POST /api/snapshots {name}: знімок поточного стану.
func (s *Server) createSnapshot(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	sn, err := s.St.CreateSnapshot(b.Name, store.SnapManual)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"snapshot": sn, "snapshots": s.St.ListSnapshots()})
}

func (s *Server) deleteSnapshot(w http.ResponseWriter, r *http.Request) {
	if err := s.St.DeleteSnapshot(r.PathValue("id")); err != nil {
		failSnap(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"snapshots": s.St.ListSnapshots()})
}

// diffSnapshot — GET /api/snapshots/{id}/diff[?against=<id>]: що змінилося від знімка до поточного стану (або до іншого знімка).
func (s *Server) diffSnapshot(w http.ResponseWriter, r *http.Request) {
	old, osn, err := s.St.GetSnapshot(r.PathValue("id"))
	if err != nil {
		failSnap(w, err)
		return
	}
	var cur *project.Project
	var csn *store.Snapshot
	if id := strings.TrimSpace(r.URL.Query().Get("against")); id != "" && id != "current" {
		p, sn, err := s.St.GetSnapshot(id)
		if err != nil {
			failSnap(w, err)
			return
		}
		cur, csn = p, &sn
	} else if cur, err = s.St.Get(); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"from": osn, "to": csn, "diff": diff.Projects(old, cur, s.St.FW)})
}

// restoreFromSnapshot — POST /api/snapshots/{id}/restore {code}: повертає текст одного поля зі знімка.
// Поточний текст перед цим зберігається в знімку, тож дію можна скасувати.
func (s *Server) restoreFromSnapshot(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	old, sn, err := s.St.GetSnapshot(r.PathValue("id"))
	if err != nil {
		failSnap(w, err)
		return
	}
	if _, ok := s.node(b.Code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	if _, ok := s.requireEdit(w, r, b.Code); !ok {
		return
	}
	text := old.Text(b.Code)
	if cur, err := s.St.Get(); err == nil && cur.Text(b.Code) == text {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("текст у цьому знімку збігається з поточним"))
		return
	}
	_, _ = s.St.CreateSnapshot("Перед поверненням поля "+b.Code, store.SnapState)
	err = s.St.Update(func(p *project.Project, now time.Time) error {
		if err := p.SetText(s.St.FW, b.Code, text, now); err != nil {
			return err
		}
		p.Log(now, "Поле %s: повернено текст зі знімка «%s» (%s)", b.Code, sn.Name, sn.At)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}
