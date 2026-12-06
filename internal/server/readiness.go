package server

import (
	"net/http"

	"akop/internal/readiness"
)

// getReadiness — GET /api/readiness: зведена перевірка готовності до подання.
func (s *Server) getReadiness(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, readiness.Check(p, s.St.FW, s.St.Now()))
}
