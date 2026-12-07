package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"

	"akop/internal/llm"
	"akop/internal/project"
)

// Завдання, для яких можна окремо вибрати профіль моделі.
const (
	TaskReview    = "review"    // перевірка тексту поля
	TaskOutline   = "outline"   // план відповіді
	TaskDraft     = "draft"     // чернетка з файлів ОП
	TaskSyllabus  = "syllabus"  // аналіз РПНД (силабусів)
	TaskFactCheck = "factcheck" // звірка факту з документом
	TaskChat      = "chat"      // чат із моделлю по полю
)

// HybridTasks — усі завдання в порядку показу в інтерфейсі.
var HybridTasks = []string{TaskReview, TaskOutline, TaskDraft, TaskSyllabus, TaskFactCheck, TaskChat}

// Hybrid — налаштування гібридного режиму: який профіль обробляє яке завдання і чи вмикати резерв.
//
// Routing[task]: "" (профіль, активний у «Налаштуваннях»), "local" або "cloud".
// Закріплення за "local" — суворе: текст такого завдання не піде в хмару ні за яких обставин, і резерв теж.
type Hybrid struct {
	Routing  map[string]string `json:"routing,omitempty"`
	Fallback bool              `json:"fallback,omitempty"` // при збої основного профілю спробувати інший
}

// aiCall — готовий до виклику профіль: клієнт і модель саме цього профілю.
type aiCall struct {
	Profile  string
	Model    string
	C        *llm.Client
	Fellback bool // це резервний виклик: основний профіль недоступний або відмовив
}

func (a aiCall) label() string {
	if a.Profile == ProfileCloud {
		return "хмара OpenAI"
	}
	return "локально"
}

// logLabel — «хмара OpenAI, резерв» для журналу.
func (a aiCall) logLabel() string {
	if a.Fellback {
		return a.label() + ", резерв"
	}
	return a.label()
}

// Via — звідки прийшла відповідь (для позначки в інтерфейсі).
type Via struct {
	Profile  string `json:"profile"`
	Model    string `json:"model"`
	Fallback bool   `json:"fallback"`
}

func (a aiCall) via() Via { return Via{Profile: a.Profile, Model: a.Model, Fallback: a.Fellback} }

// profileCall — виклик указаного профілю, якщо він готовий (для хмари потрібні ключ, згода й модель).
func profileCall(set Settings, lc, cc *llm.Client, profile string) (aiCall, bool) {
	if profile == ProfileCloud {
		if !set.cloudReady() || set.CloudModel == "" {
			return aiCall{}, false
		}
		return aiCall{Profile: ProfileCloud, Model: set.CloudModel, C: cc}, true
	}
	if set.Model == "" {
		return aiCall{}, false
	}
	return aiCall{Profile: ProfileLocal, Model: set.Model, C: lc}, true
}

// calls — упорядкований список викликів для завдання: основний профіль, а за ввімкненого резерву — інший.
func (s *Server) calls(task string) ([]aiCall, error) {
	s.mu.Lock()
	set, lc, cc := s.set, s.llm, s.cloud
	s.mu.Unlock()
	first, pinned := set.Active, ""
	if r := set.Hybrid.Routing[task]; r == ProfileLocal || r == ProfileCloud {
		first, pinned = r, r
	}
	other := ProfileCloud
	if first == ProfileCloud {
		other = ProfileLocal
	}
	var out []aiCall
	if a, ok := profileCall(set, lc, cc, first); ok {
		out = append(out, a)
	}
	if set.Hybrid.Fallback && !(other == ProfileCloud && pinned == ProfileLocal) {
		if a, ok := profileCall(set, lc, cc, other); ok {
			a.Fellback = true
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		set.Active = first
		return nil, noModel(set)
	}
	return out, nil
}

// tryCalls виконує fn по черзі для кожного виклику, доки один не вдасться. Скасований контекст резерв не запускає.
func tryCalls(ctx context.Context, calls []aiCall, fn func(aiCall) error) (aiCall, error) {
	var last error
	for _, a := range calls {
		err := fn(a)
		if err == nil {
			return a, nil
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	if len(calls) > 1 && last != nil {
		last = fmt.Errorf("%w (резервний профіль теж не впорався або недоступний)", last)
	}
	return calls[len(calls)-1], last
}

// ---------- налаштування ----------

// putHybrid — PUT /api/settings/hybrid {routing:{task:"local|cloud|"}, fallback}.
func (s *Server) putHybrid(w http.ResponseWriter, r *http.Request) {
	var in Hybrid
	if !readJSON(w, r, &in) {
		return
	}
	known := map[string]bool{}
	for _, t := range HybridTasks {
		known[t] = true
	}
	clean := map[string]string{}
	for task, p := range in.Routing {
		if !known[task] {
			fail(w, fmt.Errorf("%w: невідоме завдання %q", project.ErrInvalid, task))
			return
		}
		switch p {
		case "":
		case ProfileLocal, ProfileCloud:
			clean[task] = p
		default:
			fail(w, fmt.Errorf("%w: невідомий профіль %q", project.ErrInvalid, p))
			return
		}
	}
	_, set := s.profileClient(ProfileLocal)
	for _, p := range clean {
		if p == ProfileCloud && !set.cloudReady() {
			fail(w, fmt.Errorf("%w: щоб закріпити завдання за хмарою, введіть ключ OpenAI і підтвердіть згоду на передачу текстів", project.ErrInvalid))
			return
		}
	}
	if len(clean) == 0 {
		clean = nil
	}
	set.Hybrid = Hybrid{Routing: clean, Fallback: in.Fallback}
	if err := s.saveSettings(set); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, set.view())
}

// ---------- друга думка ----------

type side struct {
	Profile string      `json:"profile"`
	Model   string      `json:"model"`
	Review  *llm.Review `json:"review,omitempty"`
	Error   string      `json:"error,omitempty"`
}

// Compare — що збіглося й що розійшлося між двома відповідями (за вердиктом і кодами суттєвих недоліків).
type Compare struct {
	VerdictsDiffer bool     `json:"verdictsDiffer"`
	CommonRisks    []string `json:"commonRisks"`
	OnlyLocal      []string `json:"onlyLocal"`
	OnlyCloud      []string `json:"onlyCloud"`
}

func compareReviews(l, c *llm.Review) Compare {
	out := Compare{CommonRisks: []string{}, OnlyLocal: []string{}, OnlyCloud: []string{}}
	if l == nil || c == nil {
		return out
	}
	out.VerdictsDiffer = l.Verdict != c.Verdict
	lc, cc := map[string]bool{}, map[string]bool{}
	for _, k := range l.Risks {
		lc[k.Code] = true
	}
	for _, k := range c.Risks {
		cc[k.Code] = true
	}
	for k := range lc {
		if cc[k] {
			out.CommonRisks = append(out.CommonRisks, k)
		} else {
			out.OnlyLocal = append(out.OnlyLocal, k)
		}
	}
	for k := range cc {
		if !lc[k] {
			out.OnlyCloud = append(out.OnlyCloud, k)
		}
	}
	sort.Strings(out.CommonRisks)
	sort.Strings(out.OnlyLocal)
	sort.Strings(out.OnlyCloud)
	return out
}

// aiReview2 — POST /api/ai/review2 {code,text?}: той самий текст одночасно перевіряють локальна й хмарна модель.
// Потрібні обидва профілі; текст іде в хмару, тому діє та сама згода, що й для хмарного профілю.
func (s *Server) aiReview2(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Code string  `json:"code"`
		Text *string `json:"text"`
	}
	if !readJSON(w, r, &b) {
		return
	}
	n, ok := s.node(b.Code)
	if !ok {
		fail(w, project.ErrUnknownField)
		return
	}
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	text := p.Text(b.Code)
	if b.Text != nil {
		text = *b.Text
	}
	s.mu.Lock()
	set, lc, cc := s.set, s.llm, s.cloud
	s.mu.Unlock()
	loc, okL := profileCall(set, lc, cc, ProfileLocal)
	cl, okC := profileCall(set, lc, cc, ProfileCloud)
	switch {
	case !okL:
		fail(w, fmt.Errorf("%w: для другої думки потрібна локальна модель — виберіть її в «Налаштуваннях»", project.ErrInvalid))
		return
	case !okC:
		fail(w, fmt.Errorf("%w: для другої думки потрібна хмарна модель (ключ, згода на передачу текстів і вибір моделі в «Налаштуваннях»)", project.ErrInvalid))
		return
	}
	if r2 := set.Hybrid.Routing[TaskReview]; r2 == ProfileLocal {
		fail(w, fmt.Errorf("%w: перевірку тексту закріплено лише за локальною моделлю — зніміть закріплення, щоб надсилати текст у хмару", project.ErrInvalid))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	var sides [2]side
	var wg sync.WaitGroup
	for i, a := range []aiCall{loc, cl} {
		sides[i] = side{Profile: a.Profile, Model: a.Model}
		wg.Add(1)
		go func(i int, a aiCall) {
			defer wg.Done()
			rv, err := a.C.ReviewAnswer(ctx, a.Model, n, text)
			if err != nil {
				sides[i].Error = err.Error()
				return
			}
			sides[i].Review = rv
		}(i, a)
	}
	wg.Wait()
	if sides[0].Review == nil && sides[1].Review == nil {
		writeErr(w, http.StatusBadGateway, errors.New("жодна модель не дала відповіді: "+sides[0].Error+" / "+sides[1].Error))
		return
	}
	_ = s.St.Update(func(p *project.Project, now time.Time) error {
		p.Log(now, "AI-друга думка щодо %s (локально: %s; хмара OpenAI: %s)", n.Code, verdictOf(sides[0]), verdictOf(sides[1]))
		return nil
	})
	writeJSON(w, 200, map[string]any{"local": sides[0], "cloud": sides[1], "compare": compareReviews(sides[0].Review, sides[1].Review)})
}

func verdictOf(s side) string {
	if s.Review == nil {
		return "помилка"
	}
	return s.Review.Verdict
}
