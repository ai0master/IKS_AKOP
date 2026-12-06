package server

import (
	"fmt"
	"net/http"

	"akop/internal/guide"
	"akop/internal/llm"
	"akop/internal/project"
)

// getGuide повертає орієнтири НАЗЯВО для поля форми: що перевіряють експерти, докази, суттєві недоліки.
func (s *Server) getGuide(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	if _, ok := s.node(code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	e := guide.For(code)
	if e == nil {
		writeJSON(w, 200, map[string]any{"field": code, "subs": []any{}})
		return
	}
	writeJSON(w, 200, e)
}

// getPrompt збирає готовий запит для копіювання в будь-який зовнішній чат (ChatGPT, Grok тощо).
// kind: review (перевірка поточного тексту), outline (план), compose (текст із ваших фактів).
func (s *Server) getPrompt(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	n, ok := s.node(code)
	if !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	var system, user string
	switch kind := r.URL.Query().Get("kind"); kind {
	case "review":
		p, err := s.St.Get()
		if err != nil {
			fail(w, err)
			return
		}
		if !s.fieldVisible(p, s.who(), code) {
			s.deny(w, r, "текст цього поля вам недоступний")
			return
		}
		text := p.Text(code)
		if text == "" {
			fail(w, fmt.Errorf("%w: текст порожній — спершу напишіть чернетку", project.ErrInvalid))
			return
		}
		system, user = llm.ReviewPrompt(n, text)
		system += "\n\nФормат відповіді: короткий список «Вердикт», «Недоліки», «Чого бракує», «Поради», «Ризики суттєвих недоліків (коди)»."
	case "outline":
		system, user = llm.OutlinePrompt(n)
	case "compose":
		system, user = llm.ComposePrompt(n)
	default:
		fail(w, project.ErrInvalid)
		return
	}
	writeJSON(w, 200, map[string]string{"system": system, "user": user, "text": system + "\n\n---\n\n" + user})
}
