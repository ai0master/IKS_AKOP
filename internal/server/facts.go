package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"akop/internal/llm"
	"akop/internal/project"
	"akop/internal/sources"
)

// Дозволені формати файлів-доказів.
var evidenceExt = map[string]bool{
	".pdf": true, ".jpg": true, ".jpeg": true, ".png": true,
	".docx": true, ".doc": true, ".odt": true, ".txt": true,
	".xlsx": true, ".xls": true, ".ods": true, ".csv": true, ".pptx": true,
}

const evidenceExtHint = "PDF, JPG/PNG, DOCX/DOC/ODT, XLSX/XLS/ODS/CSV, PPTX, TXT"

const (
	factWholeDoc = 8000 // символів: до цього обсягу документ передається моделі повністю
	factBudget   = 6000
	factMaxHits  = 6
)

var (
	factMu  sync.Mutex
	factSeq int
)

func newFactID() string {
	factMu.Lock()
	defer factMu.Unlock()
	factSeq++
	return fmt.Sprintf("f%d-%d", time.Now().UnixNano()/1e6, factSeq)
}

func checkFactText(claim, locator string) error {
	if strings.TrimSpace(claim) == "" {
		return fmt.Errorf("%w: опишіть твердження, яке підтверджує доказ", project.ErrInvalid)
	}
	if utf8.RuneCountInString(claim) > project.MaxClaim {
		return fmt.Errorf("%w: твердження довше за %d символів", project.ErrInvalid, project.MaxClaim)
	}
	if utf8.RuneCountInString(locator) > project.MaxLocator {
		return fmt.Errorf("%w: місце в документі довше за %d символів", project.ErrInvalid, project.MaxLocator)
	}
	return nil
}

// addFact — POST /api/facts: нова картка факту; доказ автоматично прив'язується до поля.
func (s *Server) addFact(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code     string `json:"code"`
		Evidence string `json:"evidence"`
		Claim    string `json:"claim"`
		Locator  string `json:"locator"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if _, ok := s.node(b.Code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	if _, ok := s.requireEdit(w, r, b.Code); !ok {
		return
	}
	b.Claim, b.Locator = strings.TrimSpace(b.Claim), strings.TrimSpace(b.Locator)
	if err := checkFactText(b.Claim, b.Locator); err != nil {
		fail(w, err)
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		has := false
		for _, e := range p.Case.Evidence {
			has = has || e.ID == b.Evidence
		}
		if !has {
			return fmt.Errorf("%w: доказ не знайдено", project.ErrInvalid)
		}
		linked := false
		for _, l := range p.Case.Links {
			linked = linked || (l.Answer == b.Code && l.Evidence == b.Evidence)
		}
		if !linked {
			p.Case.Links = append(p.Case.Links, project.Link{Answer: b.Code, Evidence: b.Evidence})
		}
		p.Case.Facts = append(p.Case.Facts, project.Fact{ID: newFactID(), Answer: b.Code, Evidence: b.Evidence, Claim: b.Claim, Locator: b.Locator})
		p.Log(now, "Додано факт до поля %s", b.Code)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// updateFact — PUT /api/facts/{id}. Зміна твердження скидає результати перевірки.
func (s *Server) updateFact(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Claim    *string `json:"claim"`
		Locator  *string `json:"locator"`
		Verified *bool   `json:"verified"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	if !s.requireFactEdit(w, r, id) {
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		for i := range p.Case.Facts {
			f := &p.Case.Facts[i]
			if f.ID != id {
				continue
			}
			claim, loc := f.Claim, f.Locator
			if b.Claim != nil {
				claim = strings.TrimSpace(*b.Claim)
			}
			if b.Locator != nil {
				loc = strings.TrimSpace(*b.Locator)
			}
			if err := checkFactText(claim, loc); err != nil {
				return err
			}
			if claim != f.Claim {
				f.Verified, f.Verdict, f.Quote, f.Note, f.CheckedAt, f.CheckedBy = false, "", "", "", "", ""
			}
			f.Claim, f.Locator = claim, loc
			if b.Verified != nil {
				f.Verified = *b.Verified
				p.Log(now, "Факт %s (%s): позначка «перевірено» = %v", f.ID, f.Answer, f.Verified)
			}
			return nil
		}
		return fmt.Errorf("%w: факт не знайдено", project.ErrInvalid)
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) deleteFact(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !s.requireFactEdit(w, r, id) {
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		var out []project.Fact
		for _, f := range p.Case.Facts {
			if f.ID != id {
				out = append(out, f)
			}
		}
		if len(out) == len(p.Case.Facts) {
			return fmt.Errorf("%w: факт не знайдено", project.ErrInvalid)
		}
		p.Case.Facts = out
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) evidenceByID(id string) (project.Evidence, bool) {
	p, err := s.St.Get()
	if err != nil {
		return project.Evidence{}, false
	}
	for _, e := range p.Case.Evidence {
		if e.ID == id {
			return e, true
		}
	}
	return project.Evidence{}, false
}

// putEvidenceText — PUT /api/evidence/{id}/text: текст PDF, витягнутий у браузері.
func (s *Server) putEvidenceText(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSourceText)
	var b struct {
		Text string `json:"text"`
	}
	if err := decodeBody(r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, ok := s.requireContentOpen(w); !ok {
		return
	}
	ev, ok := s.evidenceByID(r.PathValue("id"))
	if !ok || ev.Kind != "FILE" {
		fail(w, fmt.Errorf("%w: файл-доказ не знайдено", project.ErrInvalid))
		return
	}
	text := sources.Normalize(b.Text)
	if text == "" {
		fail(w, fmt.Errorf("%w: у файлі немає тексту (схоже на скан) — перевірте вручну", project.ErrInvalid))
		return
	}
	if err := s.St.PutEvidenceText(ev.SHA256, text); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "chars": utf8.RuneCountInString(text)})
}

// evidenceText знаходить текст доказу: з кешу або з самого файлу (DOCX, TXT). Для PDF потрібен текст із браузера.
func (s *Server) evidenceText(ev project.Evidence) (string, error) {
	if t, ok := s.St.EvidenceText(ev.SHA256); ok {
		return t, nil
	}
	path, err := s.St.EvidencePath(ev.File)
	if err != nil {
		return "", err
	}
	switch ext := strings.ToLower(filepath.Ext(ev.File)); ext {
	case ".docx":
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		t, err := sources.ExtractDOCX(data)
		if err != nil {
			return "", err
		}
		t = sources.Normalize(t)
		_ = s.St.PutEvidenceText(ev.SHA256, t)
		return t, nil
	case ".txt", ".csv":
		data, err := os.ReadFile(path)
		if err != nil {
			return "", err
		}
		return sources.Normalize(string(data)), nil
	case ".pdf":
		return "", errNeedText
	default:
		return "", fmt.Errorf("%w: цей формат (%s) автоматично не читається — перевірте документ вручну", project.ErrInvalid, ext)
	}
}

var errNeedText = errors.New("потрібен текст PDF")

// aiFactCheck — POST /api/ai/factcheck {id}: чи підтверджує документ твердження.
func (s *Server) aiFactCheck(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID string `json:"id"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	var fact *project.Fact
	for i := range p.Case.Facts {
		if p.Case.Facts[i].ID == b.ID {
			fact = &p.Case.Facts[i]
		}
	}
	if fact == nil {
		fail(w, fmt.Errorf("%w: факт не знайдено", project.ErrInvalid))
		return
	}
	ev, ok := s.evidenceByID(fact.Evidence)
	if !ok {
		fail(w, fmt.Errorf("%w: доказ не знайдено", project.ErrInvalid))
		return
	}
	if ev.Kind != "FILE" {
		fail(w, fmt.Errorf("%w: доказ — посилання; відкрийте сторінку й перевірте вручну (автоматично читаються лише файли)", project.ErrInvalid))
		return
	}
	calls, err := s.calls(TaskFactCheck)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	text, err := s.evidenceText(ev)
	if errors.Is(err, errNeedText) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "потрібен текст PDF", "needText": true, "evidence": ev.ID})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	chunks := sources.SplitChunks(ev.ID, ev.Title, text)
	total := 0
	for _, c := range chunks {
		total += utf8.RuneCountInString(c.Text)
	}
	var ex []llm.Excerpt
	if total <= factWholeDoc { // короткий документ віддаємо моделі повністю: ключові слова можуть не збігтися з перефразуванням
		for _, c := range chunks {
			ex = append(ex, llm.Excerpt{Source: ev.Title, Heading: c.Heading, Page: c.Page, Text: c.Text})
		}
	} else {
		for _, h := range sources.Search(chunks, fact.Claim, factBudget, factMaxHits) {
			ex = append(ex, llm.Excerpt{Source: ev.Title, Heading: h.Heading, Page: h.Page, Text: h.Text})
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	var fc *llm.FactCheck
	used, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
		fc, e = a.C.CheckFact(ctx, a.Model, fact.Claim, ex)
		return e
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	err = s.St.Update(func(p *project.Project, now time.Time) error {
		for i := range p.Case.Facts {
			f := &p.Case.Facts[i]
			if f.ID != b.ID {
				continue
			}
			if f.Claim != fact.Claim {
				return nil // твердження змінили, поки модель працювала — результат застарів
			}
			f.Verdict, f.Quote, f.Note, f.CheckedAt, f.CheckedBy = fc.Verdict, fc.Quote, fc.Note, now.UTC().Format(time.RFC3339), used.Model
			if f.Locator == "" && fc.Page > 0 {
				f.Locator = fmt.Sprintf("с. %d", fc.Page)
			}
			p.Log(now, "AI-перевірка факту %s (%s, %s, %s): %s", f.ID, f.Answer, used.Model, used.logLabel(), fc.Verdict)
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// requireFactEdit: картку факту змінює той, хто може змінювати її поле.
func (s *Server) requireFactEdit(w http.ResponseWriter, r *http.Request, id string) bool {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return false
	}
	for _, ft := range p.Case.Facts {
		if ft.ID == id {
			_, ok := s.requireEdit(w, r, ft.Answer)
			return ok
		}
	}
	fail(w, fmt.Errorf("%w: факт не знайдено", project.ErrInvalid))
	return false
}
