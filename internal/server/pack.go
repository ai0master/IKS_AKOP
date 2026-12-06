package server

import (
	"archive/zip"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"akop/internal/framework"
	"akop/internal/project"
	"akop/internal/report"
	"akop/internal/xlsx"
)

// packHandler — GET /api/package/{name}: matrix.xlsx, evidence.zip, draft.docx, remarks.xlsx.
func (s *Server) packHandler(w http.ResponseWriter, r *http.Request) {
	p, err := s.St.Get()
	if err != nil {
		fail(w, err)
		return
	}
	now := s.St.Now()
	base := safeName(p.Program.Name)
	if base == "" {
		base = "ОП"
	}
	switch name := r.PathValue("name"); name {
	case "matrix.xlsx":
		b, err := s.buildMatrixXLSX(p, now)
		s.sendBytes(w, err, b, "Матриця "+base+".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	case "remarks.xlsx":
		b, err := buildRemarksXLSX(p)
		s.sendBytes(w, err, b, "Зауваження "+base+".xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	case "draft.docx":
		b, err := s.buildDraftDOCX(p, now)
		s.sendBytes(w, err, b, "Чернетка ВС "+base+".docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
	case "evidence.zip":
		s.sendEvidenceZip(w, p, now, "Докази "+base+".zip")
	default:
		writeErr(w, http.StatusNotFound, fmt.Errorf("невідомий файл пакета: %s", name))
	}
}

func (s *Server) sendBytes(w http.ResponseWriter, err error, b []byte, name, ctype string) {
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", attachName(name))
	_, _ = w.Write(b)
}

// safeName залишає у назві файлу лише безпечні для Windows символи.
func safeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`\/:*?"<>|`, r) || r < 0x20 {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.Trim(s, ". ")
	if r := []rune(s); len(r) > 80 {
		s = strings.TrimSpace(string(r[:80]))
	}
	return s
}

// fieldEvidence повертає докази, прив'язані до поля (без файлів призначення «подання/запит»).
func fieldEvidence(p *project.Project, code string) []project.Evidence {
	var out []project.Evidence
	for _, l := range p.Case.Links {
		if l.Answer != code {
			continue
		}
		if e := p.FindEvidence(l.Evidence); e != nil && e.Purpose == "" {
			out = append(out, *e)
		}
	}
	return out
}

func evRef(e project.Evidence) string {
	if e.Kind == "URL" {
		return e.URL
	}
	return filepath.Base(e.File)
}

var stateNames = map[string]string{
	project.FSNotStarted: "Не розпочато", project.FSInProgress: "У роботі", project.FSSubmitted: "Подано гаранту",
	project.FSInAudit: "На аудиті", project.FSNeedsFix: "Потребує виправлення", project.FSVerified: "Верифіковано",
}

func yn(b bool) string {
	if b {
		return "так"
	}
	return ""
}

func (s *Server) buildMatrixXLSX(p *project.Project, now time.Time) ([]byte, error) {
	fw := s.St.FW
	fields := fw.Fields(p.Program.Level)
	// 1. Поля
	rows := [][]any{{"Код", "Критерій", "Назва поля", "Тип", "Ліміт", "Довжина", "Стан", "Готовий", "Перенесено в НАЗЯВО", "Верифіковано", "Виконавець", "Відкритих зауважень", "Доказів", "Текст"}}
	for _, n := range fields {
		st := p.StatusOf(n)
		a := p.Find(n.Code)
		sec := fw.Section(n.Code)
		secTitle := sec
		if sn, ok := fw.Node(sec); ok {
			secTitle = sn.Code + ". " + sn.Title
		}
		txt := ""
		if a != nil {
			txt = a.Text
		}
		rows = append(rows, []any{n.Code, secTitle, n.Title, n.FieldType, st.Limit, st.Length, stateNames[p.FieldState(n.Code)], yn(st.Ready), yn(st.Transfer),
			yn(p.IsVerified(n.Code)), p.Assignee(n.Code), len(p.OpenComments(n.Code)), len(fieldEvidence(p, n.Code)), txt})
	}
	b1 := xlsx.Sheet{Name: "Поля ВС", Widths: []float64{8, 30, 40, 9, 8, 9, 20, 8, 12, 12, 20, 11, 8, 80}, Rows: rows}
	// 2. Докази
	ev := [][]any{{"Критерій", "Код поля", "Назва поля", "Доказ", "Тип", "Файл / посилання", "Версія", "Затверджено", "Чинний до", "З бібліотеки", "Перевірка посилання", "SHA-256"}}
	linked := map[string]bool{}
	checkText := func(e project.Evidence) string {
		switch {
		case e.Kind != "URL" || e.CheckAt == "":
			return ""
		case e.CheckError != "":
			return "помилка: " + e.CheckError
		case e.CheckCode >= 400:
			return fmt.Sprintf("HTTP %d", e.CheckCode)
		}
		return fmt.Sprintf("OK (%d), %s", e.CheckCode, e.CheckAt[:10])
	}
	row := func(code, title string, e project.Evidence) []any {
		sec := ""
		if code != "" {
			sec = fw.Section(code)
		}
		ver := e.Version
		if ver == 0 && e.Kind == "FILE" {
			ver = 1
		}
		var verCell any
		if ver > 0 {
			verCell = ver
		}
		return []any{sec, code, title, e.Title, map[string]string{"FILE": "файл", "URL": "посилання"}[e.Kind], evRef(e), verCell, e.ApprovedAt, e.ValidUntil, yn(e.LibraryID != ""), checkText(e), e.SHA256}
	}
	for _, n := range fields {
		for _, e := range fieldEvidence(p, n.Code) {
			linked[e.ID] = true
			ev = append(ev, row(n.Code, n.Title, e))
		}
	}
	for _, e := range p.Case.Evidence {
		if !linked[e.ID] && e.Purpose == "" {
			ev = append(ev, row("", "(без прив'язки до поля)", e))
		}
	}
	b2 := xlsx.Sheet{Name: "Докази", Widths: []float64{9, 9, 36, 36, 10, 40, 8, 12, 12, 10, 28, 30}, Rows: ev}
	// 3. Оцінки аудиту
	sc := [][]any{{"Критерій", "Назва", "Рівень відповідності", "Ризик", "Експерт", "Дата", "Коментар"}}
	byS := map[string]project.Score{}
	for _, x := range p.Case.Scores {
		byS[x.Section] = x
	}
	riskName := map[string]string{project.RiskLow: "низький", project.RiskMedium: "потребує покращення", project.RiskCritical: "критичний"}
	for _, n := range fw.Nodes {
		if n.Kind != framework.KindSection {
			continue
		}
		x := byS[n.Code]
		date := ""
		if len(x.At) >= 10 {
			date = x.At[:10]
		}
		sc = append(sc, []any{n.Code, n.Title, x.Level, riskName[x.Risk], x.By, date, x.Note})
	}
	b3 := xlsx.Sheet{Name: "Оцінки аудиту", Widths: []float64{9, 50, 14, 20, 26, 12, 50}, Rows: sc}
	// 4. Запити ЕГ
	rq := requestRows(p)
	b4 := xlsx.Sheet{Name: "Запити ЕГ", Widths: []float64{12, 12, 50, 24, 12, 12, 50, 24}, Rows: rq}
	return xlsx.Book{Sheets: []xlsx.Sheet{b1, b2, b3, b4}}.Bytes()
}

func requestRows(p *project.Project) [][]any {
	rq := [][]any{{"Дата запиту", "Критерій / поле", "Запит", "Відповідальний", "Строк", "Статус", "Відповідь", "Файли відповіді"}}
	st := map[string]string{project.ReqOpen: "відкрито", project.ReqAnswered: "відповідь надано", project.ReqClosed: "закрито"}
	list := []project.ExpertRequest{}
	for _, r := range p.Case.Requests {
		if !r.Deleted {
			list = append(list, r)
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Date < list[j].Date })
	for _, r := range list {
		var files []string
		for _, e := range p.Case.Evidence {
			if e.Request == r.ID {
				files = append(files, e.Title)
			}
		}
		rq = append(rq, []any{r.Date, r.Code, r.Text, r.Responsible, r.Due, st[r.Status], r.Response, strings.Join(files, "; ")})
	}
	return rq
}

func buildRemarksXLSX(p *project.Project) ([]byte, error) {
	rows := [][]any{{"Рівень", "Критерій", "Зауваження / рекомендація", "Джерело", "Статус", "Відповідальний", "Термін", "Заплановані дії"}}
	for _, r := range p.Case.Remarks {
		crit := r.Sub
		if crit == "" {
			crit = fmt.Sprint(r.Criterion)
		}
		rows = append(rows, []any{r.Kind, crit, r.Text, r.Source, r.Status, r.Owner, r.Due, r.Action})
	}
	return xlsx.Book{Sheets: []xlsx.Sheet{{Name: "Зауваження", Widths: []float64{12, 10, 70, 18, 14, 22, 12, 60}, Rows: rows}}}.Bytes()
}

func (s *Server) buildDraftDOCX(p *project.Project, now time.Time) ([]byte, error) {
	fw := s.St.FW
	d := &report.Doc{}
	d.Title("Відомості про самооцінювання освітньої програми — чернетка")
	pp := p.Case.Passport
	d.Para("Освітня програма: "+p.Program.Name+" (ID ЄДЕБО "+p.Program.EdboID+"), рівень: "+p.Program.Level, true)
	var meta []string
	for _, kv := range [][2]string{{"Спеціальність", pp.Specialty}, {"Галузь знань", pp.Field}, {"Форма здобуття", pp.Form}, {"Мова навчання", pp.Language},
		{"Кафедра", pp.Department}, {"Факультет", pp.Faculty}, {"Гарант", pp.Guarantor}, {"Навчальний рік", pp.Year}} {
		if kv[1] != "" {
			meta = append(meta, kv[0]+": "+kv[1])
		}
	}
	if len(meta) > 0 {
		d.Para(strings.Join(meta, "\n"), false)
	}
	_, all := p.SectionStats(fw)
	d.Para(fmt.Sprintf("Станом на %s. Заповнено %d з %d полів, перенесено в НАЗЯВО %d.", now.Format("02.01.2006"), all.Filled, all.Total, all.Transferred), false)
	d.Para("Це чернетка для внутрішньої роботи: офіційні відомості вводяться в системі НАЗЯВО.", false)
	phd := strings.EqualFold(p.Program.Level, "PhD")
	for _, n := range fw.Nodes {
		if n.PhDOnly && !phd {
			continue
		}
		switch n.Kind {
		case framework.KindSection:
			d.Heading(1, n.Code+". "+n.Title)
		case framework.KindGroup:
			d.Heading(2, n.Code+" "+n.Title)
		case framework.KindField:
			d.Para(n.Code+" "+n.Title, true)
			txt := strings.TrimSpace(p.Text(n.Code))
			if txt == "" {
				txt = "— не заповнено —"
			}
			d.Para(txt, false)
			if ev := fieldEvidence(p, n.Code); len(ev) > 0 {
				var parts []string
				for _, e := range ev {
					x := e.Title
					if e.Kind == "URL" {
						x += " (" + e.URL + ")"
					}
					parts = append(parts, x)
				}
				d.Para("Докази: "+strings.Join(parts, "; "), false)
			}
		}
	}
	return d.Bytes()
}

func (s *Server) sendEvidenceZip(w http.ResponseWriter, p *project.Project, now time.Time, name string) {
	fw := s.St.FW
	used := map[string]bool{}
	unique := func(path string) string {
		ext := filepath.Ext(path)
		base := strings.TrimSuffix(path, ext)
		out := path
		for i := 2; used[strings.ToLower(out)]; i++ {
			out = fmt.Sprintf("%s (%d)%s", base, i, ext)
		}
		used[strings.ToLower(out)] = true
		return out
	}
	type item struct{ path, src string }
	var files []item
	var links []string
	add := func(folder string, e project.Evidence, prefix string) {
		if e.Kind == "URL" {
			links = append(links, fmt.Sprintf("%s\t%s\t%s", folder, e.Title, e.URL))
			return
		}
		src, err := s.St.EvidencePath(e.File)
		if err != nil {
			return
		}
		title := safeName(e.Title)
		if title == "" {
			title = "доказ"
		}
		files = append(files, item{unique(folder + "/" + prefix + title + filepath.Ext(e.File)), src})
	}
	linked := map[string]bool{}
	for _, n := range fw.Fields(p.Program.Level) {
		sec := fw.Section(n.Code)
		secTitle := sec
		if sn, ok := fw.Node(sec); ok {
			secTitle = sn.Code + ". " + sn.Title
		}
		for _, e := range fieldEvidence(p, n.Code) {
			linked[e.ID] = true
			add(safeName("Критерій "+secTitle)+"/"+n.Code, e, n.Code+" ")
		}
	}
	for _, e := range p.Case.Evidence {
		switch {
		case e.Purpose == project.PurposeSubmissionProof:
			add("Подання в НАЗЯВО", e, "")
		case e.Purpose == project.PurposeEGResponse:
			add("Запити експертної групи", e, "")
		case !linked[e.ID]:
			add("Без прив'язки до поля", e, "")
		}
	}
	matrix, err := s.buildMatrixXLSX(p, now)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", attachName(name))
	zw := zip.NewWriter(w)
	defer zw.Close()
	put := func(path string, data []byte) {
		if f, err := zw.Create(path); err == nil {
			_, _ = f.Write(data)
		}
	}
	put("Матриця доказів.xlsx", matrix)
	if len(links) > 0 {
		put("Посилання.txt", []byte("Папка\tНазва\tАдреса\n"+strings.Join(links, "\n")+"\n"))
	}
	for _, it := range files {
		in, err := os.Open(it.src)
		if err != nil {
			put(it.path+".ВІДСУТНІЙ.txt", []byte("Файл не знайдено на диску: "+filepath.Base(it.src)))
			continue
		}
		f, err := zw.Create(it.path)
		if err == nil {
			_, _ = io.Copy(f, in)
		}
		in.Close()
	}
}
