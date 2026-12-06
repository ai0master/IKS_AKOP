package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"akop/internal/library"
	"akop/internal/project"
	"akop/internal/store"
)

func newLibID() string { return "lib" + strings.TrimPrefix(newEvID(), "e") }

func libDoc(d library.Doc) project.LibraryDoc {
	return project.LibraryDoc{ID: d.ID, Title: d.Title, Kind: d.Kind, File: d.File, URL: d.URL, SHA256: d.SHA256, ApprovedAt: d.ApprovedAt, ValidUntil: d.ValidUntil, Version: d.Version}
}

func (s *Server) libFail(w http.ResponseWriter, err error) {
	if errors.Is(err, library.ErrNotFound) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	fail(w, err)
}

// readUpload читає файл із форми з перевіркою формату.
func (s *Server) readUpload(w http.ResponseWriter, r *http.Request) (name string, data []byte, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxEvidenceSize+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("не вдалося прочитати файл: %w", err))
		return "", nil, false
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл не передано"))
		return "", nil, false
	}
	defer f.Close()
	if ext := strings.ToLower(filepath.Ext(hdr.Filename)); !evidenceExt[ext] {
		fail(w, fmt.Errorf("%w: формат %q не підтримується; дозволено: %s", project.ErrInvalid, ext, evidenceExtHint))
		return "", nil, false
	}
	data, err = io.ReadAll(f)
	if err != nil {
		fail(w, err)
		return "", nil, false
	}
	return hdr.Filename, data, true
}

func (s *Server) listLibrary(w http.ResponseWriter, r *http.Request) {
	docs := s.Lib.List()
	if docs == nil {
		docs = []library.Doc{}
	}
	writeJSON(w, 200, map[string]any{"docs": docs, "today": s.St.Now().Format("2006-01-02")})
}

// addLibraryFile — POST /api/library/file (multipart: file, title, category, note, approvedAt, validUntil).
func (s *Server) addLibraryFile(w http.ResponseWriter, r *http.Request) {
	name, data, ok := s.readUpload(w, r)
	if !ok {
		return
	}
	rel, sum, err := s.St.AddFile(name, data)
	if err != nil {
		fail(w, err)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = strings.TrimSuffix(name, filepath.Ext(name))
	}
	d, err := s.Lib.Add(library.Doc{ID: newLibID(), Title: title, Kind: "FILE", File: rel, SHA256: sum, Category: r.FormValue("category"), Note: r.FormValue("note"),
		ApprovedAt: r.FormValue("approvedAt"), ValidUntil: r.FormValue("validUntil"), AddedBy: s.who().label()}, s.St.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d})
}

func validURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%w: потрібне повне посилання http(s)://…", project.ErrInvalid)
	}
	return u.String(), nil
}

// addLibraryURL — POST /api/library/url.
func (s *Server) addLibraryURL(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title, URL, Category, Note, ApprovedAt, ValidUntil string
	}
	if !readJSON(w, r, &b) {
		return
	}
	u, err := validURL(b.URL)
	if err != nil {
		fail(w, err)
		return
	}
	if strings.TrimSpace(b.Title) == "" {
		pu, _ := url.Parse(u)
		b.Title = pu.Host
	}
	d, err := s.Lib.Add(library.Doc{ID: newLibID(), Title: b.Title, Kind: "URL", URL: u, Category: b.Category, Note: b.Note, ApprovedAt: b.ApprovedAt, ValidUntil: b.ValidUntil, AddedBy: s.who().label()}, s.St.Now())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d})
}

// updateLibrary — PUT /api/library/{id} (метадані; для документа-посилання змінена адреса дає нову версію).
func (s *Server) updateLibrary(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title, Category, Note, ApprovedAt, ValidUntil, URL string
	}
	if !readJSON(w, r, &b) {
		return
	}
	if b.URL != "" {
		u, err := validURL(b.URL)
		if err != nil {
			fail(w, err)
			return
		}
		b.URL = u
	}
	d, err := s.Lib.UpdateMeta(r.PathValue("id"), library.Meta{Title: b.Title, Category: b.Category, Note: b.Note, ApprovedAt: b.ApprovedAt, ValidUntil: b.ValidUntil, URL: b.URL}, s.St.Now())
	if err != nil {
		s.libFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d})
}

// libraryVersion — POST /api/library/{id}/version (multipart: file).
func (s *Server) libraryVersion(w http.ResponseWriter, r *http.Request) {
	name, data, ok := s.readUpload(w, r)
	if !ok {
		return
	}
	rel, sum, err := s.St.AddFile(name, data)
	if err != nil {
		fail(w, err)
		return
	}
	d, err := s.Lib.NewVersion(r.PathValue("id"), rel, sum, s.who().label(), s.St.Now())
	if err != nil {
		s.libFail(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"doc": d})
}

func (s *Server) deleteLibrary(w http.ResponseWriter, r *http.Request) {
	if err := s.Lib.Delete(r.PathValue("id")); err != nil {
		s.libFail(w, err)
		return
	}
	s.listLibrary(w, r)
}

// downloadLibrary — GET /api/library/{id}/file?v=N.
func (s *Server) downloadLibrary(w http.ResponseWriter, r *http.Request) {
	d, err := s.Lib.Get(r.PathValue("id"))
	if err != nil {
		s.libFail(w, err)
		return
	}
	if d.Kind != "FILE" {
		writeErr(w, http.StatusNotFound, errors.New("це документ-посилання"))
		return
	}
	rel := d.File
	if v := r.URL.Query().Get("v"); v != "" && v != fmt.Sprint(d.Version) {
		rel = ""
		for _, ov := range d.Versions {
			if fmt.Sprint(ov.N) == v {
				rel = ov.File
			}
		}
		if rel == "" {
			writeErr(w, http.StatusNotFound, errors.New("такої версії немає"))
			return
		}
	}
	path, err := s.St.EvidencePath(rel)
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Disposition", attachName(d.Title+filepath.Ext(rel)))
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
}

// attachLibrary — POST /api/library/{id}/attach {code}: підключає документ до поля як доказ (або оновлює підключений).
func (s *Server) attachLibrary(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string `json:"code"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if b.Code == "" {
		fail(w, fmt.Errorf("%w: оберіть поле, до якого підключити документ", project.ErrInvalid))
		return
	}
	if !s.requireEvidenceTarget(w, r, b.Code) {
		return
	}
	d, err := s.Lib.Get(r.PathValue("id"))
	if err != nil {
		s.libFail(w, err)
		return
	}
	me := s.who()
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		id, err := p.UpsertLibraryEvidence(newEvID(), libDoc(d), me.label(), now)
		if err != nil {
			return err
		}
		p.LinkEvidence(b.Code, id)
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// requireEvidenceWrite: доказ можна змінювати (стан справи + виконавець лише у своїх полях).
func (s *Server) requireEvidenceWrite(w http.ResponseWriter, r *http.Request, id string) (*project.Project, bool) {
	cur, ok := s.requireContentOpen(w)
	if !ok {
		return nil, false
	}
	if cur.FindEvidence(id) == nil {
		fail(w, fmt.Errorf("%w: доказ не знайдено", project.ErrInvalid))
		return nil, false
	}
	if me := s.who(); me.Role == project.RoleExecutor {
		n := 0
		for _, l := range cur.Case.Links {
			if l.Evidence != id {
				continue
			}
			n++
			if !s.canEditField(cur, me, l.Answer) {
				s.deny(w, r, "цей доказ прив'язано до полів, які вам не призначено")
				return nil, false
			}
		}
		if n == 0 {
			s.deny(w, r, "виконавець змінює лише докази, прив'язані до його полів")
			return nil, false
		}
	}
	return cur, true
}

// evidenceVersion — POST /api/evidence/{id}/version (multipart: file): нова версія файлу доказу.
func (s *Server) evidenceVersion(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cur, ok := s.requireEvidenceWrite(w, r, id)
	if !ok {
		return
	}
	if e := cur.FindEvidence(id); e.Kind != "FILE" || e.LibraryID != "" {
		fail(w, fmt.Errorf("%w: цей доказ — посилання або документ бібліотеки; нову версію додають у бібліотеці", project.ErrInvalid))
		return
	}
	name, data, ok := s.readUpload(w, r)
	if !ok {
		return
	}
	rel, sum, err := s.St.AddFile(name, data)
	if err != nil {
		fail(w, err)
		return
	}
	me := s.who()
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		return p.ReplaceEvidenceFile(id, rel, sum, me.label(), now)
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// syncEvidence — POST /api/evidence/{id}/sync: оновлює доказ до поточної версії документа бібліотеки.
func (s *Server) syncEvidence(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cur, ok := s.requireEvidenceWrite(w, r, id)
	if !ok {
		return
	}
	e := cur.FindEvidence(id)
	if e.LibraryID == "" {
		fail(w, fmt.Errorf("%w: доказ не з бібліотеки", project.ErrInvalid))
		return
	}
	d, err := s.Lib.Get(e.LibraryID)
	if err != nil {
		fail(w, fmt.Errorf("%w: документ більше не існує в бібліотеці", project.ErrInvalid))
		return
	}
	me := s.who()
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		_, err := p.UpsertLibraryEvidence("", libDoc(d), me.label(), now)
		return err
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// ---------- перевірка посилань ----------

// blockLocal забороняє з'єднання з петлею, link-local (метадані хмар) та невизначеними адресами.
func blockLocal(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip != nil && (ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast()) {
		return errors.New("адреса локального вузла заборонена")
	}
	return nil
}

var linkClient = &http.Client{
	Timeout: 10 * time.Second,
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 6 * time.Second, Control: blockLocal}).DialContext,
		TLSHandshakeTimeout: 6 * time.Second,
		DisableKeepAlives:   true,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("забагато перенаправлень")
		}
		return nil
	},
}

// defaultCheckURL повертає HTTP-статус посилання (HEAD, а якщо сервер не підтримує — GET).
func defaultCheckURL(ctx context.Context, raw string) (int, error) {
	code := 0
	for _, m := range []string{http.MethodHead, http.MethodGet} {
		req, err := http.NewRequestWithContext(ctx, m, raw, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("User-Agent", "AKOP-linkcheck/1.0")
		resp, err := linkClient.Do(req)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		code = resp.StatusCode
		if m == http.MethodHead && (code == 403 || code == 404 || code == 405 || code == 501) {
			continue
		}
		break
	}
	return code, nil
}

type linkResult struct {
	ID     string `json:"id"`
	Source string `json:"source"` // evidence | library
	Title  string `json:"title"`
	URL    string `json:"url"`
	Code   int    `json:"code"`
	Error  string `json:"error,omitempty"`
	OK     bool   `json:"ok"`
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "сервер не відповів вчасно"
	}
	m := err.Error()
	if r := []rune(m); len(r) > 160 {
		m = string(r[:160])
	}
	return m
}

// checkLinks — POST /api/links/check: перевіряє доступність URL-доказів і документів-посилань бібліотеки.
func (s *Server) checkLinks(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	var items []linkResult
	for _, e := range p.Case.Evidence {
		if e.Kind == "URL" && e.Purpose == "" {
			items = append(items, linkResult{ID: e.ID, Source: "evidence", Title: e.Title, URL: e.URL})
		}
	}
	for _, d := range s.Lib.List() {
		if d.Kind == "URL" {
			items = append(items, linkResult{ID: d.ID, Source: "library", Title: d.Title, URL: d.URL})
		}
	}
	chk := s.checkURL
	if chk == nil {
		chk = defaultCheckURL
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i := range items {
		wg.Add(1)
		go func(it *linkResult) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
			defer cancel()
			code, err := chk(ctx, it.URL)
			it.Code, it.Error = code, shortErr(err)
			it.OK = err == nil && code > 0 && code < 400
		}(&items[i])
	}
	wg.Wait()
	now := s.St.Now()
	byEv := map[string]linkResult{}
	for _, it := range items {
		if it.Source == "library" {
			s.Lib.SetCheck(it.ID, it.Code, it.Error, now)
		} else {
			byEv[it.ID] = it
		}
	}
	if len(byEv) > 0 {
		if err := s.St.Update(func(p *project.Project, t time.Time) error {
			for i := range p.Case.Evidence {
				if it, ok := byEv[p.Case.Evidence[i].ID]; ok {
					p.Case.Evidence[i].CheckCode, p.Case.Evidence[i].CheckError, p.Case.Evidence[i].CheckAt = it.Code, it.Error, t.UTC().Format(time.RFC3339)
				}
			}
			return nil
		}); err != nil {
			fail(w, err)
			return
		}
	}
	bad := 0
	for _, it := range items {
		if !it.OK {
			bad++
		}
	}
	writeJSON(w, 200, map[string]any{"items": items, "checked": len(items), "broken": bad})
}

// addPurposeFile — файл підтвердження подання (SUBMISSION_PROOF) або відповіді на запит ЕГ (EG_RESPONSE).
func (s *Server) addPurposeFile(w http.ResponseWriter, r *http.Request, f io.Reader, hdr *multipart.FileHeader, purpose string) {
	me := s.who()
	if me.Role != project.RoleAdmin && me.Role != project.RoleQuality && me.Role != project.RoleGuarantor {
		s.deny(w, r, "ці файли додає гарант або координатор")
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	req := r.FormValue("request")
	switch purpose {
	case project.PurposeEGResponse:
		if !p.RequestsEditable() {
			fail(w, fmt.Errorf("%w: відповіді на запити ЕГ додаються під час зовнішньої експертизи", project.ErrLocked))
			return
		}
		if p.FindRequest(req) == nil {
			fail(w, fmt.Errorf("%w: запит не знайдено", project.ErrInvalid))
			return
		}
	case project.PurposeSubmissionProof:
		if st := p.Case.State; st != project.StateReady && st != project.StateExternalReview && st != project.StatePost {
			fail(w, fmt.Errorf("%w: підтвердження подання додається після фіксації подання", project.ErrLocked))
			return
		}
		req = ""
	default:
		fail(w, fmt.Errorf("%w: невідоме призначення файлу", project.ErrInvalid))
		return
	}
	if ext := strings.ToLower(filepath.Ext(hdr.Filename)); !evidenceExt[ext] {
		fail(w, fmt.Errorf("%w: формат %q не підтримується; дозволено: %s", project.ErrInvalid, ext, evidenceExtHint))
		return
	}
	data, err := io.ReadAll(f)
	if err != nil {
		fail(w, err)
		return
	}
	rel, sum, err := s.St.AddFile(hdr.Filename, data)
	if err != nil {
		fail(w, err)
		return
	}
	title := strings.TrimSpace(r.FormValue("title"))
	if title == "" {
		title = hdr.Filename
	}
	ev := project.Evidence{ID: newEvID(), Kind: "FILE", File: rel, SHA256: sum, Title: title, Purpose: purpose, Request: req}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Evidence = append(p.Case.Evidence, ev)
		p.Log(now, "Додано файл «%s»", title)
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}
