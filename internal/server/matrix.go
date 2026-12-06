package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"akop/internal/matrix"
	"akop/internal/project"
	"akop/internal/sources"
)

const maxMatrixBody = 25 << 20

type matrixDoc struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type matrixView struct {
	Matrix project.Matrix `json:"matrix"`
	Report matrix.Report  `json:"report"`
	Docs   []matrixDoc    `json:"docs"` // файли з «Джерел ОП», які можна призначити як РПНД
}

func (s *Server) matrixView(p *project.Project) matrixView {
	m := p.Case.Matrix
	if m.Outcomes == nil {
		m.Outcomes = []string{}
	}
	if m.Components == nil {
		m.Components = []project.Component{}
	}
	docs := []matrixDoc{}
	if s.Src != nil {
		for _, d := range s.Src.List() {
			docs = append(docs, matrixDoc{d.ID, d.Name})
		}
	}
	return matrixView{Matrix: m, Report: matrix.Check(p.Case.Matrix, p.Program.Level), Docs: docs}
}

func (s *Server) getMatrix(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, s.matrixView(p))
}

// decodeCP1251 перекодовує вміст у UTF-8, якщо це не UTF-8 (CSV з українського Excel часто в Windows-1251).
func decodeCP1251(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	special := map[byte]rune{0xA5: 'Ґ', 0xB4: 'ґ', 0xAA: 'Є', 0xBA: 'є', 0xAF: 'Ї', 0xBF: 'ї', 0xB2: 'І', 0xB3: 'і', 0xA0: ' ', 0xAB: '«', 0xBB: '»', 0x96: '–', 0x97: '—', 0x92: '’', 0xB9: '№'}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c < 0x80:
			sb.WriteByte(c)
		case special[c] != 0:
			sb.WriteRune(special[c])
		case c >= 0xC0:
			sb.WriteRune(rune(0x410 + int(c-0xC0)))
		default:
			sb.WriteRune('?')
		}
	}
	return sb.String()
}

// tablesFromBody читає тіло запиту як .docx (за назвою файлу) або як текст таблиці (CSV, TSV, вставлене з Excel/Word).
func tablesFromBody(w http.ResponseWriter, r *http.Request) ([]matrix.Table, string, bool) {
	r.Body = http.MaxBytesReader(w, r.Body, maxMatrixBody)
	b, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, errors.New("файл завеликий"))
		return nil, "", false
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if utf8.RuneCountInString(name) > 200 {
		name = string([]rune(name)[:200])
	}
	if strings.HasSuffix(strings.ToLower(name), ".docx") {
		tabs, err := sources.ExtractDOCXTables(b)
		if err != nil {
			writeErr(w, http.StatusUnprocessableEntity, err)
			return nil, "", false
		}
		out := make([]matrix.Table, len(tabs))
		for i, t := range tabs {
			out[i] = matrix.Table(t)
		}
		return out, name, true
	}
	if strings.HasSuffix(strings.ToLower(name), ".doc") || strings.HasSuffix(strings.ToLower(name), ".xlsx") || strings.HasSuffix(strings.ToLower(name), ".pdf") {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("підтримуються .docx, .csv, .tsv, .txt і вставлений текст; .doc збережіть як .docx, а таблицю з Excel скопіюйте й вставте"))
		return nil, "", false
	}
	t, err := matrix.TextTable(decodeCP1251(b))
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return nil, "", false
	}
	return []matrix.Table{t}, name, true
}

// parseMatrix — POST /api/matrix/parse?name=…: які таблиці схожі на матрицю (без збереження).
func (s *Server) parseMatrix(w http.ResponseWriter, r *http.Request) {
	tabs, _, ok := tablesFromBody(w, r)
	if !ok {
		return
	}
	cands := matrix.Candidates(tabs)
	if cands == nil {
		cands = []matrix.Candidate{}
	}
	writeJSON(w, 200, map[string]any{"candidates": cands, "tables": len(tabs)})
}

// importMatrix — POST /api/matrix/import?name=…&pick=<індекс таблиці>: зберігає матрицю.
// Дані РПНД (прочитані ПРН, файли) для компонентів із тим самим кодом зберігаються.
func (s *Server) importMatrix(w http.ResponseWriter, r *http.Request) {
	tabs, name, ok := tablesFromBody(w, r)
	if !ok {
		return
	}
	cands := matrix.Candidates(tabs)
	if len(cands) == 0 {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("у файлі не знайдено таблицю-матрицю: потрібен заголовок з номерами ПРН (не менше трьох стовпців) і рядки компонентів"))
		return
	}
	pick := cands[0]
	if v := r.URL.Query().Get("pick"); v != "" {
		idx, err := strconv.Atoi(v)
		found := false
		for _, c := range cands {
			if err == nil && c.Index == idx {
				pick, found = c, true
			}
		}
		if !found {
			writeErr(w, http.StatusUnprocessableEntity, errors.New("таблицю з таким номером не знайдено"))
			return
		}
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		old := map[string]project.Component{}
		for _, c := range p.Case.Matrix.Components {
			old[c.Code] = c
		}
		m := pick.Matrix
		for i := range m.Components {
			c := &m.Components[i]
			if o, ok := old[c.Code]; ok {
				c.Declared, c.Scanned, c.DocID, c.DocName, c.RuLit, c.RuSample = o.Declared, o.Scanned, o.DocID, o.DocName, o.RuLit, o.RuSample
				c.Elective = c.Elective || o.Elective
				if c.Credits == 0 {
					c.Credits = o.Credits
				}
			}
		}
		m.UpdatedAt, m.Source = now.UTC().Format(time.RFC3339), name
		p.Case.Matrix = m
		p.Log(now, "Імпортовано матрицю ПРН: %d компонентів, %d ПРН (%s)", len(m.Components), len(m.Outcomes), name)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, _ := s.St.Get()
	writeJSON(w, 200, map[string]any{"view": s.matrixView(p), "warnings": pick.Warnings})
}

// scanMatrix — POST /api/matrix/scan: зіставляє файли «Джерел ОП» з компонентами й читає з них ПРН та літературу.
func (s *Server) scanMatrix(w http.ResponseWriter, r *http.Request) {
	if s.Src == nil {
		writeErr(w, http.StatusConflict, errors.New("сховище джерел недоступне"))
		return
	}
	var docs []matrix.Doc
	for _, d := range s.Src.List() {
		t, err := s.Src.Text(d.ID)
		if err != nil {
			continue
		}
		docs = append(docs, matrix.Doc{ID: d.ID, Name: d.Name, Text: t})
	}
	var unmatched, multi []string
	var scanned int
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		m := p.Case.Matrix
		if len(m.Components) == 0 {
			return fmt.Errorf("%w: спершу імпортуйте матрицю", project.ErrInvalid)
		}
		m.Components = append([]project.Component(nil), m.Components...)
		unmatched, multi = matrix.Link(&m, docs)
		scanned = matrix.Scan(&m, docs)
		m.UpdatedAt = now.UTC().Format(time.RFC3339)
		p.Case.Matrix = m
		p.Log(now, "Прочитано РПНД для матриці ПРН: %d із %d компонентів", scanned, len(m.Components))
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, _ := s.St.Get()
	writeJSON(w, 200, map[string]any{"view": s.matrixView(p), "scanned": scanned, "unmatched": nz(unmatched), "multi": nz(multi)})
}

func nz(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// updateComponent — PUT /api/matrix/components/{code}: ручні правки (вибірковий, кредити, файл РПНД, список ПРН з РПНД).
func (s *Server) updateComponent(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Elective *bool    `json:"elective"`
		Credits  *float64 `json:"credits"`
		DocID    *string  `json:"docId"`
		Declared *string  `json:"declared"` // «1, 3, 5»; порожньо — РПНД не називає ПРН
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	var declared []string
	if b.Declared != nil {
		var err error
		if declared, err = matrix.ParseList(*b.Declared); err != nil {
			fail(w, fmt.Errorf("%w: %v", project.ErrInvalid, err))
			return
		}
	}
	if b.Credits != nil && (*b.Credits < 0 || *b.Credits > 240) {
		fail(w, fmt.Errorf("%w: кредити мають бути від 0 до 240", project.ErrInvalid))
		return
	}
	if b.DocID != nil && *b.DocID != "" {
		found := false
		if s.Src != nil {
			for _, d := range s.Src.List() {
				found = found || d.ID == *b.DocID
			}
		}
		if !found {
			fail(w, fmt.Errorf("%w: такого файлу немає в «Джерелах ОП»", project.ErrInvalid))
			return
		}
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		cs := append([]project.Component(nil), p.Case.Matrix.Components...)
		for i := range cs {
			if cs[i].Code != code {
				continue
			}
			c := &cs[i]
			if b.Elective != nil {
				c.Elective = *b.Elective
			}
			if b.Credits != nil {
				c.Credits = *b.Credits
			}
			if b.DocID != nil {
				c.DocID, c.DocName = *b.DocID, ""
				c.Scanned, c.Declared, c.RuLit, c.RuSample = false, nil, 0, ""
				if *b.DocID != "" && s.Src != nil {
					for _, d := range s.Src.List() {
						if d.ID == *b.DocID {
							c.DocName = d.Name
						}
					}
				}
			}
			if b.Declared != nil {
				c.Declared, c.Scanned = declared, true
			}
			p.Case.Matrix.Components = cs
			p.Case.Matrix.UpdatedAt = now.UTC().Format(time.RFC3339)
			return nil
		}
		return fmt.Errorf("%w: компонент %s не знайдено", project.ErrInvalid, code)
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, _ := s.St.Get()
	writeJSON(w, 200, s.matrixView(p))
}

// deleteMatrix — DELETE /api/matrix: прибирає матрицю з проєкту.
func (s *Server) deleteMatrix(w http.ResponseWriter, r *http.Request) {
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Matrix = project.Matrix{UpdatedAt: now.UTC().Format(time.RFC3339)}
		p.Log(now, "Матрицю ПРН видалено з проєкту")
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	p, _ := s.St.Get()
	writeJSON(w, 200, s.matrixView(p))
}
