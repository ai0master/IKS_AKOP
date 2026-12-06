package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/llm"
	"akop/internal/project"
	"akop/internal/sources"
)

const (
	maxSourceFile = 50 << 20 // розмір завантажуваного файлу
	maxSourceText = 24 << 20 // розмір тексту, витягнутого в браузері (PDF)
	draftBudget   = 5000     // символів уривків, що передаються моделі
	draftMaxHits  = 6
)

func (s *Server) srcStore(w http.ResponseWriter) *sources.Store {
	if s.Src == nil {
		writeErr(w, http.StatusInternalServerError, errors.New("сховище файлів ОП недоступне (перевірте права на папку даних)"))
	}
	return s.Src
}

func failSrc(w http.ResponseWriter, err error) {
	if errors.Is(err, sources.ErrInvalid) {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeErr(w, http.StatusInternalServerError, err)
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	st := s.srcStore(w)
	if st == nil {
		return
	}
	docs := st.List()
	total := 0
	for _, d := range docs {
		total += d.Chars
	}
	writeJSON(w, 200, map[string]any{"docs": docs, "totalChars": total, "maxDocs": sources.MaxDocs})
}

// addSourceFile приймає .docx, .txt, .md. PDF розбирає браузер (див. addSourceText).
func (s *Server) addSourceFile(w http.ResponseWriter, r *http.Request) {
	st := s.srcStore(w)
	if st == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSourceFile+(1<<20))
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("не вдалося прочитати файл: %w", err))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл не передано"))
		return
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	name := filepath.Base(hdr.Filename)
	var text, kind string
	switch ext := strings.ToLower(filepath.Ext(name)); ext {
	case ".docx":
		kind = "docx"
		text, err = sources.ExtractDOCX(data)
	case ".txt", ".md":
		kind = "txt"
		if !utf8.Valid(data) {
			err = fmt.Errorf("%w: текстовий файл має бути в кодуванні UTF-8", sources.ErrInvalid)
		}
		text = string(data)
	case ".doc":
		err = fmt.Errorf("%w: старий формат .doc не підтримується — збережіть файл як .docx", sources.ErrInvalid)
	default:
		err = fmt.Errorf("%w: підтримуються файли .docx, .pdf, .txt, .md", sources.ErrInvalid)
	}
	if err != nil {
		failSrc(w, err)
		return
	}
	d, isNew, err := st.Add(name, kind, text)
	if err != nil {
		failSrc(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d, "added": isNew})
}

// addSourceText приймає текст, уже витягнутий у браузері (PDF).
func (s *Server) addSourceText(w http.ResponseWriter, r *http.Request) {
	st := s.srcStore(w)
	if st == nil {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxSourceText)
	var b struct {
		Name string `json:"name"`
		Kind string `json:"kind"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("некоректний запит: %w", err))
		return
	}
	if b.Kind != "pdf" {
		b.Kind = "txt"
	}
	d, isNew, err := st.Add(filepath.Base(b.Name), b.Kind, b.Text)
	if err != nil {
		failSrc(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d, "added": isNew})
}

func (s *Server) deleteSource(w http.ResponseWriter, r *http.Request) {
	st := s.srcStore(w)
	if st == nil {
		return
	}
	if err := st.Delete(r.PathValue("id")); err != nil {
		failSrc(w, err)
		return
	}
	s.listSources(w, r)
}

// DraftSource — з якого уривка взято чернетку.
type DraftSource struct {
	N       int    `json:"n"`
	Doc     string `json:"doc"`
	Heading string `json:"heading"`
	Page    int    `json:"page,omitempty"`
	Snippet string `json:"snippet"`
}

func snippet(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

// Звідки брати матеріал для чернетки.
const (
	fromSources  = "sources"  // файли ОП («Джерела ОП»)
	fromEvidence = "evidence" // докази, прикріплені до цього поля
)

// draftEvidence — прочитані докази поля: уривки, докази, яким потрібен текст PDF, і ті, що не читаються.
type draftEvidence struct {
	chunks  []sources.Chunk
	total   int      // символів тексту
	linked  int      // файлів-доказів ВС, прикріплених до поля
	need    []string // id доказів-PDF без збереженого тексту
	skipped []string // назви доказів, які автоматично не читаються (посилання, інші формати)
}

func (s *Server) readFieldEvidence(code string) (draftEvidence, error) {
	var fe draftEvidence
	p, err := s.St.Get()
	if err != nil {
		return fe, err
	}
	seen := map[string]bool{}
	for _, l := range p.Case.Links {
		if l.Answer != code || seen[l.Evidence] {
			continue
		}
		seen[l.Evidence] = true
		ev := p.FindEvidence(l.Evidence)
		if ev == nil || ev.Purpose != "" {
			continue
		}
		if ev.Kind != "FILE" {
			fe.skipped = append(fe.skipped, ev.Title)
			continue
		}
		fe.linked++
		text, err := s.evidenceText(*ev)
		switch {
		case errors.Is(err, errNeedText):
			fe.need = append(fe.need, ev.ID)
		case errors.Is(err, project.ErrInvalid) || err != nil && strings.Contains(err.Error(), "автоматично не читається"):
			fe.skipped = append(fe.skipped, ev.Title)
		case err != nil:
			return fe, err
		default:
			cs := sources.SplitChunks(ev.ID, ev.Title, text)
			for _, c := range cs {
				fe.total += utf8.RuneCountInString(c.Text)
			}
			fe.chunks = append(fe.chunks, cs...)
		}
	}
	return fe, nil
}

// aiDraft складає чернетку поля з файлів ОП або з доказів поля ({"from":"sources"|"evidence"}): пошук уривків без моделі, далі один запит до моделі.
func (s *Server) aiDraft(w http.ResponseWriter, r *http.Request) {
	n, _, calls, from, ok := s.aiRequestFrom(w, r, TaskDraft)
	if !ok {
		return
	}
	if from == "" {
		from = fromSources
	}
	if from != fromSources && from != fromEvidence {
		writeErr(w, http.StatusUnprocessableEntity, errors.New(`невідоме джерело чернетки (очікується "sources" або "evidence")`))
		return
	}
	if n.FieldType == "NUMERIC" || n.FieldType == "URL" {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("для числових полів і посилань чернетка не складається"))
		return
	}
	var chunks []sources.Chunk
	var fe draftEvidence
	if from == fromEvidence {
		var err error
		if fe, err = s.readFieldEvidence(n.Code); err != nil {
			fail(w, err)
			return
		}
		switch {
		case len(fe.need) > 0:
			writeJSON(w, http.StatusConflict, map[string]any{"error": "потрібен текст PDF", "needText": true, "evidence": fe.need})
			return
		case fe.linked == 0 && len(fe.skipped) == 0:
			writeErr(w, http.StatusUnprocessableEntity, errors.New("до цього поля ще не додано доказів: додайте файл у блоці «Докази й факти»"))
			return
		case len(fe.chunks) == 0:
			writeErr(w, http.StatusUnprocessableEntity, errors.New("додані докази автоматично не читаються (посилання чи непідтримуваний формат: "+strings.Join(fe.skipped, "; ")+"). Для чернетки потрібні DOCX, TXT, CSV або PDF із текстовим шаром"))
			return
		}
		chunks = fe.chunks
	} else {
		st := s.srcStore(w)
		if st == nil {
			return
		}
		if len(st.List()) == 0 {
			writeErr(w, http.StatusUnprocessableEntity, errors.New("спершу завантажте файли ОП на вкладці «Джерела ОП»"))
			return
		}
		chunks = st.Chunks()
	}
	var path []string
	for p, ok := s.St.FW.Node(n.Parent); ok && p != nil; {
		path = append([]string{p.Code + " " + p.Title}, path...)
		if p.Parent == "" {
			break
		}
		p, ok = s.St.FW.Node(p.Parent)
	}
	query := n.Title + " " + n.Note + " " + strings.Join(path, " ")
	var hits []sources.Hit
	if from == fromEvidence && fe.total <= factWholeDoc { // докази поля — небагато документів: віддаємо повністю, ключові слова можуть не збігтися
		for _, c := range chunks {
			hits = append(hits, sources.Hit{Chunk: c})
		}
	} else {
		hits = sources.Search(chunks, query, draftBudget, draftMaxHits)
	}
	if len(hits) == 0 {
		writeJSON(w, 200, map[string]any{"found": false, "noMatch": true, "text": "", "missing": []string{}, "sources": []DraftSource{}, "from": from})
		return
	}
	ex := make([]llm.Excerpt, len(hits))
	for i, h := range hits {
		ex[i] = llm.Excerpt{Source: h.DocName, Heading: h.Heading, Page: h.Page, Text: h.Text}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	var d *llm.Draft
	via, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
		d, e = a.C.DraftFromSources(ctx, a.Model, n, path, ex)
		return e
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	used := d.Used
	if len(used) == 0 {
		for i := range ex {
			used = append(used, i+1)
		}
	}
	srcs := make([]DraftSource, 0, len(used))
	for _, u := range used {
		h := hits[u-1]
		srcs = append(srcs, DraftSource{N: u, Doc: h.DocName, Heading: h.Heading, Page: h.Page, Snippet: snippet(h.Text, 220)})
	}
	if d.Missing == nil {
		d.Missing = []string{}
	}
	_ = s.St.Update(func(p *project.Project, now time.Time) error {
		p.Log(now, "AI-чернетка %s для %s (%s, %s, уривків: %d)", map[string]string{fromSources: "з файлів ОП", fromEvidence: "з доказів поля"}[from], n.Code, via.Model, via.logLabel(), len(hits))
		return nil
	})
	writeJSON(w, 200, map[string]any{"found": d.Found, "noMatch": false, "text": d.Text, "missing": d.Missing, "clipped": d.Clipped, "sources": srcs, "via": via.via(), "from": from})
}

// decodeBody читає JSON із тіла запиту (ліміт розміру задає виклик через MaxBytesReader).
func decodeBody(r *http.Request, v any) error {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		return fmt.Errorf("некоректний запит: %w", err)
	}
	return nil
}
