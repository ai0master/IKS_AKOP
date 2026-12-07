// Package server — локальний HTTP-інтерфейс застосунку (JSON API + вбудований UI).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"akop/internal/akopfile"
	"akop/internal/chat"
	"akop/internal/framework"
	"akop/internal/library"
	"akop/internal/llm"
	"akop/internal/policy"
	"akop/internal/project"
	"akop/internal/sources"
	"akop/internal/store"
)

// Провайдери моделей.
const (
	ProviderOpenAI = "openai" // Jan та інші OpenAI-сумісні сервери
	ProviderOllama = "ollama"
)

// Settings — налаштування користувача (файл settings.json).
type Settings struct {
	Provider  string `json:"provider"`
	BaseURL   string `json:"baseUrl"`
	APIKey    string `json:"apiKey,omitempty"`
	Model     string `json:"model"`
	OllamaURL string `json:"ollamaUrl,omitempty"` // застарілий ключ старих версій
	Role      string `json:"role,omitempty"`      // обрана роль (без пароля: це режим роботи, не захист)
	UserName  string `json:"userName,omitempty"`  // ім'я для журналу, зауважень і призначень
	Lang      string `json:"lang,omitempty"`      // мова інтерфейсу: "uk" (типово) або "en"

	// Другий профіль — хмарний OpenAI. Перший (Provider/BaseURL/APIKey/Model) — локальний.
	Active       string `json:"active,omitempty"` // "local" (типово) або "cloud"
	CloudURL     string `json:"cloudUrl,omitempty"`
	CloudKey     string `json:"cloudKey,omitempty"`
	CloudModel   string `json:"cloudModel,omitempty"`
	CloudConsent bool   `json:"cloudConsent,omitempty"` // користувач погодився передавати тексти в OpenAI

	Hybrid Hybrid `json:"hybrid"` // гібридний режим: розподіл завдань між профілями й резерв
}

// Профілі моделей.
const (
	ProfileLocal = "local"
	ProfileCloud = "cloud"
)

// SettingsView — налаштування для інтерфейсу (ключ API не віддається).
type SettingsView struct {
	Provider  string `json:"provider"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	APIKeySet bool   `json:"apiKeySet"`

	Active          string `json:"active"`
	CloudURL        string `json:"cloudUrl"`
	CloudModel      string `json:"cloudModel"`
	CloudKeySet     bool   `json:"cloudKeySet"`
	CloudConsent    bool   `json:"cloudConsent"`
	CloudConfigured bool   `json:"cloudConfigured"` // є ключ і згода: хмарою можна користуватись

	Routing  map[string]string `json:"routing"`  // завдання → "local"|"cloud" (порожньо: за активним профілем)
	Fallback bool              `json:"fallback"` // резерв: при збої основного профілю спробувати інший
	Tasks    []string          `json:"tasks"`    // завдання, які можна розподіляти
}

func (s Settings) routingCopy() map[string]string {
	out := map[string]string{}
	for k, v := range s.Hybrid.Routing {
		out[k] = v
	}
	return out
}

func (s Settings) cloudReady() bool { return s.CloudKey != "" && s.CloudConsent }

func (s Settings) view() SettingsView {
	return SettingsView{Provider: s.Provider, BaseURL: s.BaseURL, Model: s.Model, APIKeySet: s.APIKey != "",
		Active: s.Active, CloudURL: s.CloudURL, CloudModel: s.CloudModel, CloudKeySet: s.CloudKey != "",
		CloudConsent: s.CloudConsent, CloudConfigured: s.cloudReady(),
		Routing: s.routingCopy(), Fallback: s.Hybrid.Fallback, Tasks: HybridTasks}
}

// noModel — чому AI зараз недоступний (для активного профілю).
func noModel(s Settings) error {
	if s.Active == ProfileCloud {
		switch {
		case s.CloudKey == "":
			return errors.New("хмарний OpenAI не налаштовано: введіть ключ API в «Налаштуваннях»")
		case !s.CloudConsent:
			return errors.New("хмарний OpenAI вимкнено: у «Налаштуваннях» потрібна згода на передачу текстів в OpenAI")
		}
		return errors.New("модель OpenAI не вибрано: відкрийте «Налаштування» і виберіть модель")
	}
	return errors.New("модель не вибрано: відкрийте «Налаштування» і виберіть модель")
}

// profileLabel — для журналу: де саме оброблено текст.
func profileLabel(s Settings) string {
	if s.Active == ProfileCloud {
		return "хмара OpenAI"
	}
	return "локально"
}

// normalize підставляє типові значення й мігрує старий формат (лише Ollama).
func (s *Settings) normalize() {
	if s.Provider == "" {
		if s.OllamaURL != "" {
			s.Provider, s.BaseURL = ProviderOllama, s.OllamaURL
		} else {
			s.Provider = ProviderOpenAI
		}
	}
	s.OllamaURL = ""
	if s.Active != ProfileCloud {
		s.Active = ProfileLocal
	}
	if s.CloudURL == "" {
		s.CloudURL = llm.DefaultCloudURL
	}
	if s.BaseURL == "" {
		if s.Provider == ProviderOllama {
			s.BaseURL = llm.DefaultOllamaURL
		} else {
			s.BaseURL = llm.DefaultOpenAIURL
		}
	}
}

func buildCloudClient(s Settings) *llm.Client {
	return llm.New(llm.NewOpenAICloud(s.CloudURL, s.CloudKey))
}

func buildClient(s Settings) *llm.Client {
	if s.Provider == ProviderOllama {
		return llm.New(llm.NewOllama(s.BaseURL))
	}
	return llm.New(llm.NewOpenAI(s.BaseURL, s.APIKey))
}

func init() {
	// на Windows типи беруться з реєстру й іноді хибні (.js як text/plain) — з nosniff це ламає скрипти й воркер pdf.js
	for ext, typ := range map[string]string{".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8", ".css": "text/css; charset=utf-8", ".svg": "image/svg+xml", ".wasm": "application/wasm"} {
		_ = mime.AddExtensionType(ext, typ)
	}
}

// Server — HTTP-обробники.
type Server struct {
	St    *store.Store
	Src   *sources.Store // файли ОП (nil, якщо папку не вдалося відкрити)
	Chats *chat.Store    // розмови з моделлю по полях (поза проєктом; у .akop не потрапляють)
	Lib   *library.Store // бібліотека інституційних документів

	checkURL func(ctx context.Context, url string) (int, error) // для тестів; за замовчуванням — реальна перевірка
	UI       fs.FS
	Build    string
	mu       sync.Mutex
	nmu      sync.Mutex // файл прочитаних сповіщень
	set      Settings
	llm      *llm.Client // локальний профіль
	cloud    *llm.Client // хмарний профіль
	path     string

	routes []string // зареєстровані маршрути (для перевірки таблиці прав)
}

// New створює сервер; налаштування читаються з settings.json у папці даних.
func New(st *store.Store, ui fs.FS, build string) *Server {
	s := &Server{St: st, UI: ui, Build: build, path: filepath.Join(st.Dir(), "settings.json"),
		set: Settings{}}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.set)
	}
	s.set.normalize()
	if src, err := sources.Open(filepath.Join(st.Dir(), "sources")); err == nil {
		s.Src = src
	}
	if cs, err := chat.Open(filepath.Join(st.Dir(), "chats")); err == nil {
		s.Chats = cs
	}
	s.Lib, _ = library.Open(st.Dir())
	if s.Lib == nil {
		s.Lib, _ = library.Open(os.TempDir())
	}
	s.llm, s.cloud = buildClient(s.set), buildCloudClient(s.set)
	return s
}

// Handler повертає кореневий обробник із захистом від чужих сторінок у браузері.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.reg(mux, "GET /api/about", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		lang := s.set.Lang
		s.mu.Unlock()
		if lang != "en" {
			lang = "uk"
		}
		writeJSON(w, 200, map[string]string{"build": s.Build, "dataDir": s.St.Dir(), "lang": lang})
	})
	s.reg(mux, "PUT /api/lang", s.putLang)
	s.reg(mux, "GET /api/me", s.getMe)
	s.reg(mux, "PUT /api/me", s.putMe)
	s.reg(mux, "GET /api/audit", s.getAudit)
	s.reg(mux, "PUT /api/answers/{code}/assignee", s.setAssignee)
	s.reg(mux, "POST /api/answers/{code}/verify", s.verifyAnswer)
	s.reg(mux, "POST /api/case/publication", s.recordPublication)
	s.reg(mux, "POST /api/case/decision", s.recordDecision)
	s.reg(mux, "POST /api/approval/decide", s.decideApproval)
	s.reg(mux, "GET /api/comments", s.listComments)
	s.reg(mux, "POST /api/comments", s.addComment)
	s.reg(mux, "PUT /api/comments/{id}", s.updateComment)
	s.reg(mux, "GET /api/framework", s.getFramework)
	s.reg(mux, "GET /api/project", s.getProject)
	s.reg(mux, "POST /api/project", s.createProject)
	s.reg(mux, "PUT /api/answers/{code}", s.putAnswer)
	s.reg(mux, "POST /api/answers/{code}/ready", s.setReady)
	s.reg(mux, "POST /api/answers/{code}/mark", s.setMark)
	s.reg(mux, "POST /api/case/state", s.setState)
	s.reg(mux, "POST /api/case/submission", s.recordSubmission)
	s.reg(mux, "GET /api/transfer", s.getTransfer)
	s.reg(mux, "POST /api/syllabus/analyze", s.analyzeSyllabus)
	s.reg(mux, "POST /api/syllabus/comments", s.syllabusComments)
	s.reg(mux, "DELETE /api/syllabus/{key}", s.deleteSyllabus)
	s.reg(mux, "GET /api/notifications", s.listNotifications)
	s.reg(mux, "POST /api/notifications/read", s.readNotifications)
	s.reg(mux, "GET /api/package/{name}", s.packHandler)
	s.reg(mux, "PUT /api/passport", s.putPassport)
	s.reg(mux, "POST /api/auditors", s.setAuditor)
	s.reg(mux, "PUT /api/scores/{section}", s.putScore)
	s.reg(mux, "POST /api/requests", s.addRequest)
	s.reg(mux, "PUT /api/requests/{id}", s.updateRequest)
	s.reg(mux, "DELETE /api/requests/{id}", s.deleteRequest)
	s.reg(mux, "POST /api/answers/{code}/submit", s.submitAnswer)
	s.reg(mux, "GET /api/answers/{code}/history", s.answerHistory)
	s.reg(mux, "GET /api/answers/{code}/diff", s.answerDiff)
	s.reg(mux, "POST /api/answers/{code}/restore", s.restoreAnswer)
	s.reg(mux, "GET /api/readiness", s.getReadiness)
	s.reg(mux, "GET /api/matrix", s.getMatrix)
	s.reg(mux, "POST /api/matrix/parse", s.parseMatrix)
	s.reg(mux, "POST /api/matrix/import", s.importMatrix)
	s.reg(mux, "POST /api/matrix/scan", s.scanMatrix)
	s.reg(mux, "PUT /api/matrix/components/{code}", s.updateComponent)
	s.reg(mux, "DELETE /api/matrix", s.deleteMatrix)
	s.reg(mux, "GET /api/calendar", s.getCalendar)
	s.reg(mux, "GET /api/calendar.ics", s.getCalendarICS)
	s.reg(mux, "POST /api/deadlines", s.addDeadline)
	s.reg(mux, "PUT /api/deadlines/{id}", s.updateDeadline)
	s.reg(mux, "DELETE /api/deadlines/{id}", s.deleteDeadline)
	s.reg(mux, "GET /api/snapshots", s.listSnapshots)
	s.reg(mux, "POST /api/snapshots", s.createSnapshot)
	s.reg(mux, "DELETE /api/snapshots/{id}", s.deleteSnapshot)
	s.reg(mux, "GET /api/snapshots/{id}/diff", s.diffSnapshot)
	s.reg(mux, "POST /api/snapshots/{id}/restore", s.restoreFromSnapshot)
	s.reg(mux, "POST /api/evidence/file", s.addEvidenceFile)
	s.reg(mux, "POST /api/evidence/url", s.addEvidenceURL)
	s.reg(mux, "POST /api/evidence/{id}/link", s.linkEvidence)
	s.reg(mux, "DELETE /api/evidence/{id}", s.deleteEvidence)
	s.reg(mux, "GET /api/evidence/{id}/file", s.downloadEvidence)
	s.reg(mux, "POST /api/evidence/{id}/version", s.evidenceVersion)
	s.reg(mux, "POST /api/evidence/{id}/sync", s.syncEvidence)
	s.reg(mux, "POST /api/links/check", s.checkLinks)
	s.reg(mux, "GET /api/library", s.listLibrary)
	s.reg(mux, "POST /api/library/file", s.addLibraryFile)
	s.reg(mux, "POST /api/library/url", s.addLibraryURL)
	s.reg(mux, "PUT /api/library/{id}", s.updateLibrary)
	s.reg(mux, "POST /api/library/{id}/version", s.libraryVersion)
	s.reg(mux, "DELETE /api/library/{id}", s.deleteLibrary)
	s.reg(mux, "GET /api/library/{id}/file", s.downloadLibrary)
	s.reg(mux, "POST /api/library/{id}/attach", s.attachLibrary)
	s.reg(mux, "GET /api/export", s.export)
	s.reg(mux, "POST /api/import", s.importFile)
	s.reg(mux, "POST /api/import/apply", s.importApply)
	s.reg(mux, "POST /api/import/replace", s.importReplace)
	s.reg(mux, "GET /api/settings", s.getSettings)
	s.reg(mux, "PUT /api/settings", s.putSettings)
	s.reg(mux, "POST /api/data/open", s.openDataDir)
	s.reg(mux, "PUT /api/settings/cloud", s.putCloud)
	s.reg(mux, "PUT /api/settings/active", s.putActive)
	s.reg(mux, "GET /api/ai/status", s.aiStatus)
	s.reg(mux, "POST /api/ai/probe", s.aiProbe)
	s.reg(mux, "POST /api/ai/matrix", s.aiMatrix)
	s.reg(mux, "POST /api/ai/review", s.aiReview)
	s.reg(mux, "POST /api/ai/review2", s.aiReview2)
	s.reg(mux, "POST /api/ai/chat", s.aiChat)
	s.reg(mux, "GET /api/chat/{code}", s.getChat)
	s.reg(mux, "DELETE /api/chat/{code}", s.clearChat)
	s.reg(mux, "PUT /api/settings/hybrid", s.putHybrid)
	s.reg(mux, "POST /api/ai/outline", s.aiOutline)
	s.reg(mux, "POST /api/ai/draft", s.aiDraft)
	s.reg(mux, "POST /api/ai/factcheck", s.aiFactCheck)
	s.reg(mux, "GET /api/guide/{code}", s.getGuide)
	s.reg(mux, "GET /api/prompt/{code}", s.getPrompt)
	s.reg(mux, "POST /api/facts", s.addFact)
	s.reg(mux, "PUT /api/facts/{id}", s.updateFact)
	s.reg(mux, "DELETE /api/facts/{id}", s.deleteFact)
	s.reg(mux, "PUT /api/evidence/{id}/text", s.putEvidenceText)
	s.reg(mux, "POST /api/expert/import", s.importExpert)
	s.reg(mux, "POST /api/remarks", s.addRemark)
	s.reg(mux, "PUT /api/remarks/{id}", s.updateRemark)
	s.reg(mux, "DELETE /api/remarks/{id}", s.deleteRemark)
	s.reg(mux, "GET /api/remarks/report", s.remarksReport)
	s.reg(mux, "GET /api/sources", s.listSources)
	s.reg(mux, "POST /api/sources/file", s.addSourceFile)
	s.reg(mux, "POST /api/sources/text", s.addSourceText)
	s.reg(mux, "DELETE /api/sources/{id}", s.deleteSource)
	mux.Handle("/", s.static())
	return s.guard(mux)
}

// guard: лише локальний Host (проти DNS rebinding) і власний заголовок для змін (проти CSRF).
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if host != "127.0.0.1" && host != "localhost" && host != "[::1]" && host != "::1" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Header.Get("X-Akop") != "1" {
			writeErr(w, http.StatusForbidden, errors.New("відсутній службовий заголовок запиту"))
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; worker-src 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) static() http.Handler {
	files := http.FileServer(http.FS(s.UI))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(s.UI, p); err != nil {
			r.URL.Path = "/" // SPA
		}
		files.ServeHTTP(w, r)
	})
}

// ---------- допоміжні ----------

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNoProject):
		writeErr(w, http.StatusConflict, err)
	case errors.Is(err, project.ErrUnknownField):
		writeErr(w, http.StatusNotFound, err)
	case errors.Is(err, project.ErrInvalid), errors.Is(err, project.ErrOverLimit), errors.Is(err, project.ErrEmpty),
		errors.Is(err, project.ErrTransition), errors.Is(err, project.ErrNotTransfer), errors.Is(err, project.ErrNoSubmission),
		errors.Is(err, project.ErrBlocked), errors.Is(err, project.ErrLocked):
		writeErr(w, http.StatusUnprocessableEntity, err)
	default:
		writeErr(w, http.StatusBadRequest, err)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("некоректний запит: %w", err))
		return false
	}
	return true
}

func (s *Server) node(code string) (framework.Node, bool) {
	n, ok := s.St.FW.Node(code)
	if !ok || n.Kind != framework.KindField {
		return framework.Node{}, false
	}
	return *n, true
}

// ---------- довідник і проєкт ----------

func (s *Server) getFramework(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, s.St.FW)
}

type answerView struct {
	Code      string         `json:"code"`
	Text      string         `json:"text"`
	Version   int            `json:"version"`
	UpdatedAt string         `json:"updatedAt"`
	Status    project.Status `json:"status"`
	Assignee  string         `json:"assignee,omitempty"`
	Verified  bool           `json:"verified,omitempty"`
	Open      int            `json:"open,omitempty"`   // відкритих зауважень
	CanEdit   bool           `json:"canEdit"`          // поточна роль може змінювати текст і докази
	Hidden    bool           `json:"hidden,omitempty"` // текст приховано для цієї ролі

	State       string `json:"state"`                 // стан пункту: NOT_STARTED … VERIFIED
	SubmittedAt string `json:"submittedAt,omitempty"` // коли подано гаранту (якщо текст не змінювався відтоді)
	SubmittedBy string `json:"submittedBy,omitempty"`
	Versions    int    `json:"versions,omitempty"` // кількість збережених версій тексту
}

type transferCount struct {
	Done  int `json:"done"`
	Total int `json:"total"`
}

type projectView struct {
	HasProject bool                  `json:"hasProject"`
	Project    *project.Project      `json:"project,omitempty"`
	Answers    map[string]answerView `json:"answers,omitempty"`
	Sections   []project.Stats       `json:"sections,omitempty"`
	Totals     *project.Stats        `json:"totals,omitempty"`
	Transfer   *transferCount        `json:"transfer,omitempty"`
	KeyDates   map[string]string     `json:"keyDates,omitempty"`
}

func (s *Server) view(p *project.Project) projectView {
	me := s.who()
	v := projectView{HasProject: true, Project: p, Answers: map[string]answerView{}}
	hidden := map[string]bool{}
	for _, n := range s.St.FW.Fields(p.Program.Level) {
		a := p.Find(n.Code)
		av := answerView{Code: n.Code, Status: p.StatusOf(n)}
		if a != nil {
			av.Text, av.Version, av.UpdatedAt = a.Text, a.Version, a.UpdatedAt
		}
		av.Assignee, av.Verified, av.Open = p.Assignee(n.Code), p.IsVerified(n.Code), len(p.OpenComments(n.Code))
		av.CanEdit = s.canEditField(p, me, n.Code)
		av.State = p.FieldState(n.Code)
		if a != nil {
			av.Versions = len(a.History)
			if a.SubmittedHash != "" && a.SubmittedHash == a.Hash {
				av.SubmittedAt, av.SubmittedBy = a.SubmittedAt, a.SubmittedBy
			}
		}
		switch me.Role {
		case project.RoleExecutor: // виконавець бачить лише свої поля
			hidden[n.Code] = !project.SameName(av.Assignee, me.Name)
		case project.RoleExpert: // експерт — лише верифіковані
			hidden[n.Code] = !av.Verified
		}
		if hidden[n.Code] {
			av.Text, av.Hidden = "", true
		}
		v.Answers[n.Code] = av
	}
	v.KeyDates = p.KeyDates()
	secs, all := p.SectionStats(s.St.FW)
	v.Sections, v.Totals = secs, &all
	d, t, _ := p.AllTransferred(s.St.FW)
	v.Transfer = &transferCount{Done: d, Total: t}
	cp := *p
	changed := false
	if len(p.Case.Log) > 60 {
		cp.Case.Log = p.Case.Log[len(p.Case.Log)-60:]
		changed = true
	}
	if me.Role == project.RoleExecutor || me.Role == project.RoleExpert {
		// тексти прихованих полів не мають потрапляти й у «сирий» проєкт
		cp.Case.Answers = make([]project.Answer, len(p.Case.Answers))
		for i, a := range p.Case.Answers {
			if hidden[a.Code] {
				a.Text, a.History = "", nil
			}
			cp.Case.Answers[i] = a
		}
		cp.Case.Comments = nil
		for _, c := range p.Case.Comments {
			if me.Role == project.RoleExecutor && !hidden[c.Code] {
				cp.Case.Comments = append(cp.Case.Comments, c)
			}
		}
		changed = true
	}
	if changed {
		v.Project = &cp
	}
	return v
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if errors.Is(err, store.ErrNoProject) {
		writeJSON(w, 200, projectView{HasProject: false})
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, s.view(p))
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var pr project.Program
	if !readJSON(w, r, &pr) {
		return
	}
	if err := s.St.Create(pr); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) putAnswer(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Text string `json:"text"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	if _, ok := s.requireEdit(w, r, code); !ok {
		return
	}
	if len([]rune(b.Text)) > 20000 {
		fail(w, fmt.Errorf("%w: текст задовгий", project.ErrInvalid))
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.SetText(s.St.FW, code, b.Text, now) }); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

func (s *Server) answer(w http.ResponseWriter, code string) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	v := s.view(p)
	writeJSON(w, 200, map[string]any{"answer": v.Answers[code], "sections": v.Sections, "totals": v.Totals, "transfer": v.Transfer})
}

func (s *Server) setReady(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ready bool `json:"ready"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	if _, ok := s.requireEdit(w, r, code); !ok {
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.SetReady(s.St.FW, code, b.Ready, now) }); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

func (s *Server) setMark(w http.ResponseWriter, r *http.Request) {
	var b struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	code := r.PathValue("code")
	if cur, err := s.St.Get(); err == nil && !cur.MarksEditable() {
		fail(w, fmt.Errorf("%w: позначки «перенесено» ставляться у стані «Готово до подання» до фіксації подання", project.ErrLocked))
		return
	}
	if err := s.St.Update(func(p *project.Project, now time.Time) error { return p.SetMark(s.St.FW, code, b.On, now) }); err != nil {
		fail(w, err)
		return
	}
	s.answer(w, code)
}

// ---------- пакет перенесення ----------

type transferRow struct {
	Type      string `json:"type"` // section, group, field
	Code      string `json:"code"`
	Title     string `json:"title"`
	FieldType string `json:"fieldType,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Length    int    `json:"length,omitempty"`
	Text      string `json:"text,omitempty"`
	Empty     bool   `json:"empty,omitempty"`
	Over      bool   `json:"over,omitempty"`
	Ready     bool   `json:"ready,omitempty"`
	Done      bool   `json:"transferred,omitempty"`
	Count     string `json:"count,omitempty"`
}

func (s *Server) getTransfer(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	phd := strings.EqualFold(p.Program.Level, "PhD")
	var rows []transferRow
	for _, n := range s.St.FW.Nodes {
		if n.PhDOnly && !phd {
			continue
		}
		switch n.Kind {
		case framework.KindSection, framework.KindGroup:
			rows = append(rows, transferRow{Type: map[framework.Kind]string{framework.KindSection: "section", framework.KindGroup: "group"}[n.Kind], Code: n.Code, Title: n.Title})
		case framework.KindField:
			st := p.StatusOf(n)
			rows = append(rows, transferRow{Type: "field", Code: n.Code, Title: n.Title, FieldType: n.FieldType, Limit: st.Limit, Length: st.Length,
				Text: p.Text(n.Code), Empty: st.Empty, Over: st.Over, Ready: st.Ready, Done: st.Transfer})
		}
	}
	// підсумки по розділах
	secs, _ := p.SectionStats(s.St.FW)
	cnt := map[string]project.Stats{}
	for _, st := range secs {
		cnt[st.Section] = st
	}
	for i := range rows {
		if rows[i].Type == "section" {
			st := cnt[rows[i].Code]
			rows[i].Count = fmt.Sprintf("перенесено %d з %d", st.Transferred, st.Total)
		}
	}
	d, t, ok := p.AllTransferred(s.St.FW)
	writeJSON(w, 200, map[string]any{"rows": rows, "done": d, "total": t, "complete": ok, "submission": p.Case.Submission, "state": p.Case.State})
}

// ---------- докази ----------

func (s *Server) addEvidenceFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, store.MaxEvidenceSize+(1<<20))
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("не вдалося прочитати файл: %w", err))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("файл не передано"))
		return
	}
	defer f.Close()
	if purpose := r.FormValue("purpose"); purpose != "" {
		s.addPurposeFile(w, r, f, hdr, purpose)
		return
	}
	if !s.requireEvidenceTarget(w, r, r.FormValue("code")) {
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
	ev := project.Evidence{ID: newEvID(), Kind: "FILE", File: rel, SHA256: sum, Title: title, ApprovedAt: r.FormValue("approvedAt"), ValidUntil: r.FormValue("validUntil")}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Evidence = append(p.Case.Evidence, ev)
		if c := r.FormValue("code"); c != "" {
			if _, ok := s.node(c); !ok {
				return project.ErrUnknownField
			}
			p.Case.Links = append(p.Case.Links, project.Link{Answer: c, Evidence: ev.ID})
		}
		p.Log(now, "Додано доказ «%s»", title)
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) addEvidenceURL(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title, URL, Code, ApprovedAt, ValidUntil string
	}
	if !readJSON(w, r, &b) {
		return
	}
	if !s.requireEvidenceTarget(w, r, b.Code) {
		return
	}
	u, err := url.Parse(strings.TrimSpace(b.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail(w, fmt.Errorf("%w: потрібне повне посилання http(s)://…", project.ErrInvalid))
		return
	}
	if strings.TrimSpace(b.Title) == "" {
		b.Title = u.Host
	}
	ev := project.Evidence{ID: newEvID(), Kind: "URL", URL: u.String(), Title: strings.TrimSpace(b.Title), ApprovedAt: b.ApprovedAt, ValidUntil: b.ValidUntil}
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		p.Case.Evidence = append(p.Case.Evidence, ev)
		if b.Code != "" {
			if _, ok := s.node(b.Code); !ok {
				return project.ErrUnknownField
			}
			p.Case.Links = append(p.Case.Links, project.Link{Answer: b.Code, Evidence: ev.ID})
		}
		p.Log(now, "Додано посилання-доказ «%s»", ev.Title)
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

var evSeq uint64
var evMu sync.Mutex

func newEvID() string {
	evMu.Lock()
	defer evMu.Unlock()
	evSeq++
	return fmt.Sprintf("e%d-%d", time.Now().UnixNano()/1e6, evSeq)
}

func (s *Server) linkEvidence(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string `json:"code"`
		On   bool   `json:"on"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	id := r.PathValue("id")
	if _, ok := s.node(b.Code); !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	if _, ok := s.requireEdit(w, r, b.Code); !ok {
		return
	}
	err := s.St.Update(func(p *project.Project, now time.Time) error {
		found := false
		for _, e := range p.Case.Evidence {
			found = found || e.ID == id
		}
		if !found {
			return fmt.Errorf("%w: доказ не знайдено", project.ErrInvalid)
		}
		out := p.Case.Links[:0]
		for _, l := range p.Case.Links {
			if !(l.Answer == b.Code && l.Evidence == id) {
				out = append(out, l)
			}
		}
		p.Case.Links = out
		if !b.On {
			var fs []project.Fact
			for _, f := range p.Case.Facts {
				if !(f.Answer == b.Code && f.Evidence == id) {
					fs = append(fs, f)
				}
			}
			p.Case.Facts = fs
		}
		if b.On {
			p.Case.Links = append(p.Case.Links, project.Link{Answer: b.Code, Evidence: id})
		}
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) deleteEvidence(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	cur, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	if e := cur.FindEvidence(id); e != nil && e.Purpose != "" {
		s.deletePurposeFile(w, r, cur, e)
		return
	}
	if _, ok := s.requireEvidenceWrite(w, r, id); !ok {
		return
	}
	err = s.St.Update(func(p *project.Project, now time.Time) error {
		if err := p.EvidenceDeletable(id); err != nil {
			return err
		}
		var ev []project.Evidence
		for _, e := range p.Case.Evidence {
			if e.ID != id {
				ev = append(ev, e)
			}
		}
		p.Case.Evidence = ev
		var ln []project.Link
		for _, l := range p.Case.Links {
			if l.Evidence != id {
				ln = append(ln, l)
			}
		}
		p.Case.Links = ln
		var fs []project.Fact
		for _, f := range p.Case.Facts {
			if f.Evidence != id {
				fs = append(fs, f)
			}
		}
		p.Case.Facts = fs
		p.Log(now, "Видалено доказ %s (файл лишається на диску до очищення)", id)
		return nil
	})
	if err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

// deletePurposeFile видаляє файл підтвердження подання або відповіді на запит ЕГ.
func (s *Server) deletePurposeFile(w http.ResponseWriter, r *http.Request, cur *project.Project, e *project.Evidence) {
	if me := s.who(); me.Role != project.RoleAdmin && me.Role != project.RoleQuality && me.Role != project.RoleGuarantor {
		s.deny(w, r, "файли подання й запитів експертної групи видаляє гарант або координатор")
		return
	}
	if e.Purpose == project.PurposeEGResponse && !cur.RequestsEditable() {
		fail(w, fmt.Errorf("%w: запити ЕГ ведуться під час зовнішньої експертизи", project.ErrLocked))
		return
	}
	id := e.ID
	if err := s.St.Update(func(p *project.Project, now time.Time) error {
		var ev []project.Evidence
		for _, x := range p.Case.Evidence {
			if x.ID != id {
				ev = append(ev, x)
			}
		}
		p.Case.Evidence = ev
		p.Log(now, "Видалено файл %s", id)
		return nil
	}); err != nil {
		fail(w, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) downloadEvidence(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	for _, e := range p.Case.Evidence {
		if e.ID == r.PathValue("id") && e.Kind == "FILE" {
			rel := e.File
			if v := r.URL.Query().Get("v"); v != "" && v != fmt.Sprint(max(e.Version, 1)) {
				rel = ""
				for _, ov := range e.Versions {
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
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(e.Title))
			w.Header().Set("Content-Type", "application/octet-stream")
			http.ServeFile(w, r, path)
			return
		}
	}
	writeErr(w, http.StatusNotFound, errors.New("доказ не знайдено"))
}

// ---------- файл проєкту ----------

func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	b, name, err := s.St.Export()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	_, _ = w.Write(b)
}

func (s *Server) importFile(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1100<<20)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("не вдалося прочитати файл: %w", err))
		return
	}
	info, err := s.St.PrepareImport(data)
	if err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	writeJSON(w, 200, info)
}

func (s *Server) importApply(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Token       string                         `json:"token"`
		Resolutions map[string]akopfile.Resolution `json:"resolutions"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.ApplyImport(b.Token, b.Resolutions); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.getProject(w, r)
}

func (s *Server) importReplace(w http.ResponseWriter, r *http.Request) {
	if me := s.who(); s.St.Has() && !policy.Allowed(me.Role, "POST /api/import/apply") {
		s.deny(w, r, "замінити відкритий проєкт може гарант або координатор")
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	if err := s.St.ReplaceWithImport(b.Token); err != nil {
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.getProject(w, r)
}

// ---------- налаштування й AI ----------

// client повертає клієнт активного профілю й налаштування, де Model — модель саме цього профілю
// (порожня, якщо профіль не готовий: для хмари потрібні ключ і згода).
func (s *Server) client() (*llm.Client, Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.set.Active == ProfileCloud {
		set := s.set
		set.Model = set.CloudModel
		if !set.cloudReady() {
			set.Model = ""
		}
		return s.cloud, set
	}
	return s.llm, s.set
}

// profileClient — клієнт указаного профілю (для перевірки стану обох у «Налаштуваннях»).
func (s *Server) profileClient(profile string) (*llm.Client, Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if profile == ProfileCloud {
		return s.cloud, s.set
	}
	return s.llm, s.set
}

func (s *Server) saveSettings(set Settings) error {
	set.normalize()
	b, _ := json.MarshalIndent(set, "", "  ")
	if err := os.WriteFile(s.path, b, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	s.set, s.llm, s.cloud = set, buildClient(set), buildCloudClient(set)
	s.mu.Unlock()
	return nil
}

// putCloud — налаштування хмарного профілю (OpenAI): адреса, ключ, модель, згода.
func (s *Server) putCloud(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BaseURL     string `json:"baseUrl"`
		APIKey      string `json:"apiKey"`
		ClearAPIKey bool   `json:"clearApiKey"`
		Model       string `json:"model"`
		Consent     bool   `json:"consent"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	raw := strings.TrimSpace(in.BaseURL)
	if raw == "" {
		raw = llm.DefaultCloudURL
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		fail(w, fmt.Errorf("%w: адреса хмарного API має починатися з https://", project.ErrInvalid))
		return
	}
	_, set := s.profileClient(ProfileCloud)
	set.CloudURL = strings.TrimRight(raw, "/")
	set.CloudModel = strings.TrimSpace(in.Model)
	set.CloudConsent = in.Consent
	switch {
	case in.ClearAPIKey:
		set.CloudKey = ""
	case strings.TrimSpace(in.APIKey) != "":
		set.CloudKey = strings.TrimSpace(in.APIKey)
	}
	if set.CloudKey == "" || !set.CloudConsent { // без ключа чи згоди хмара не може бути активною
		set.Active = ProfileLocal
	}
	if err := s.saveSettings(set); err != nil {
		fail(w, err)
		return
	}
	_, cur := s.profileClient(ProfileLocal)
	writeJSON(w, 200, cur.view())
}

// putActive — вибір активного профілю: local або cloud.
func (s *Server) putActive(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Active string `json:"active"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Active != ProfileLocal && in.Active != ProfileCloud {
		fail(w, fmt.Errorf("%w: невідомий профіль", project.ErrInvalid))
		return
	}
	_, set := s.profileClient(ProfileLocal)
	if in.Active == ProfileCloud && !set.cloudReady() {
		fail(w, fmt.Errorf("%w: щоб увімкнути хмару, введіть ключ OpenAI і підтвердіть згоду на передачу текстів", project.ErrInvalid))
		return
	}
	set.Active = in.Active
	if err := s.saveSettings(set); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, set.view())
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	_, set := s.profileClient(ProfileLocal)
	writeJSON(w, 200, set.view())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Provider    string `json:"provider"`
		BaseURL     string `json:"baseUrl"`
		APIKey      string `json:"apiKey"`
		ClearAPIKey bool   `json:"clearApiKey"`
		Model       string `json:"model"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Provider != ProviderOpenAI && in.Provider != ProviderOllama {
		fail(w, fmt.Errorf("%w: невідомий тип сервера", project.ErrInvalid))
		return
	}
	u, err := url.Parse(strings.TrimSpace(in.BaseURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail(w, fmt.Errorf("%w: адреса має бути http(s)://хост:порт", project.ErrInvalid))
		return
	}
	_, cur := s.profileClient(ProfileLocal)
	set := Settings{Provider: in.Provider, BaseURL: strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"), Model: strings.TrimSpace(in.Model), APIKey: cur.APIKey, Role: cur.Role, UserName: cur.UserName, Lang: cur.Lang,
		Active: cur.Active, CloudURL: cur.CloudURL, CloudKey: cur.CloudKey, CloudModel: cur.CloudModel, CloudConsent: cur.CloudConsent, Hybrid: cur.Hybrid}
	switch {
	case in.ClearAPIKey:
		set.APIKey = ""
	case strings.TrimSpace(in.APIKey) != "":
		set.APIKey = strings.TrimSpace(in.APIKey)
	}
	if err := s.saveSettings(set); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, set.view())
}

// aiStatus — стан сервера моделей: активного профілю або вказаного ?profile=local|cloud.
func (s *Server) aiStatus(w http.ResponseWriter, r *http.Request) {
	_, raw := s.profileClient(ProfileLocal)
	profile := r.URL.Query().Get("profile")
	if profile != ProfileLocal && profile != ProfileCloud {
		profile = raw.Active
	}
	c, _ := s.profileClient(profile)
	provider, model := raw.Provider, raw.Model
	var st llm.Status
	if profile == ProfileCloud {
		provider, model = "cloud", raw.CloudModel
		if raw.CloudKey == "" {
			st = llm.Status{Provider: "openai", Error: "Ключ API OpenAI не введено.", Models: []string{}}
		} else {
			st = c.Status(r.Context())
		}
	} else {
		st = c.Status(r.Context())
	}
	writeJSON(w, 200, map[string]any{"status": st, "provider": provider, "model": model, "modelInstalled": hasModel(st.Models, model),
		"profile": profile, "active": raw.Active, "cloudConfigured": raw.cloudReady()})
}

func hasModel(models []string, want string) bool {
	if want == "" {
		return false
	}
	for _, m := range models {
		if m == want || strings.TrimSuffix(m, ":latest") == want {
			return true
		}
	}
	return false
}

func (s *Server) aiRequest(w http.ResponseWriter, r *http.Request, task string) (framework.Node, string, []aiCall, bool) {
	n, text, calls, _, ok := s.aiRequestFrom(w, r, task)
	return n, text, calls, ok
}

// aiRequestFrom — те саме, а також повертає необов'язкове поле запиту "from" (звідки брати матеріал для чернетки).
func (s *Server) aiRequestFrom(w http.ResponseWriter, r *http.Request, task string) (framework.Node, string, []aiCall, string, bool) {
	var b struct {
		Code string  `json:"code"`
		Text *string `json:"text"`
		From string  `json:"from"`
	}
	if !readJSON(w, r, &b) {
		return framework.Node{}, "", nil, "", false
	}
	n, ok := s.node(b.Code)
	if !ok {
		fail(w, project.ErrUnknownField)
		return framework.Node{}, "", nil, "", false
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return framework.Node{}, "", nil, "", false
	}
	text := p.Text(b.Code)
	if b.Text != nil {
		text = *b.Text
	}
	calls, err := s.calls(task)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return framework.Node{}, "", nil, "", false
	}
	return n, text, calls, b.From, true
}

func (s *Server) aiReview(w http.ResponseWriter, r *http.Request) {
	n, text, calls, ok := s.aiRequest(w, r, TaskReview)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	var rv *llm.Review
	used, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
		rv, e = a.C.ReviewAnswer(ctx, a.Model, n, text)
		return e
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	_ = s.St.Update(func(p *project.Project, now time.Time) error {
		p.Log(now, "AI-перевірка тексту %s (%s, %s): %s", n.Code, used.Model, used.logLabel(), rv.Verdict)
		return nil
	})
	writeJSON(w, 200, struct {
		*llm.Review
		Via Via `json:"via"`
	}{rv, used.via()})
}

func (s *Server) aiOutline(w http.ResponseWriter, r *http.Request) {
	n, _, calls, ok := s.aiRequest(w, r, TaskOutline)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	var o *llm.Outline
	used, err := tryCalls(ctx, calls, func(a aiCall) (e error) {
		o, e = a.C.SuggestOutline(ctx, a.Model, n)
		return e
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, 200, struct {
		*llm.Outline
		Via Via `json:"via"`
	}{o, used.via()})
}

// aiProbe — діагностика: два короткі запити до вибраної моделі.
func (s *Server) aiProbe(w http.ResponseWriter, r *http.Request) {
	c, set := s.client()
	if set.Model == "" {
		writeErr(w, http.StatusUnprocessableEntity, noModel(set))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	plain, repeat, structured := c.Diagnose(ctx, set.Model)
	mode := ""
	if m, ok := c.B.(llm.Moder); ok {
		mode = m.Mode()
	}
	writeJSON(w, 200, map[string]any{"model": set.Model, "plain": plain, "repeat": repeat, "structured": structured, "mode": mode})
}

// aiMatrix — розширена діагностика: серія мінімальних запитів, що відрізняються одним чинником.
func (s *Server) aiMatrix(w http.ResponseWriter, r *http.Request) {
	c, set := s.client()
	if set.Active == ProfileCloud {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("розширена діагностика доступна лише для локального сервера"))
		return
	}
	m, ok := c.B.(llm.Matrixer)
	if !ok {
		writeErr(w, http.StatusUnprocessableEntity, errors.New("розширена діагностика доступна лише для Jan / OpenAI-сумісного сервера"))
		return
	}
	if set.Model == "" {
		writeErr(w, http.StatusUnprocessableEntity, noModel(set))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Minute)
	defer cancel()
	writeJSON(w, 200, map[string]any{"model": set.Model, "results": m.Matrix(ctx, set.Model)})
}

// openDataDir відкриває папку даних у провіднику (лише Windows/macOS/Linux із графічним столом).
func (s *Server) openDataDir(w http.ResponseWriter, r *http.Request) {
	dir := s.St.Dir()
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer", dir)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		fail(w, fmt.Errorf("не вдалося відкрити папку: %w", err))
		return
	}
	go func() { _ = cmd.Wait() }()
	writeJSON(w, 200, map[string]string{"dir": dir})
}
